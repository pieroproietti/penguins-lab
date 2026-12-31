package install

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/completion"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/proxy"
	"github.com/pieroproietti/penguins-lab/internal/setup"
	"github.com/pieroproietti/penguins-lab/internal/tlscert"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

const (
	DefaultInstallPrefix  = "/usr/local/bin"
	FallbackInstallPrefix = "/usr/bin"
	BinaryName            = "lab"
	DaemonBinaryName      = "labdaemon"
	ProxyBinaryName       = "labproxy"
	SystemdUnitDir        = "/usr/lib/systemd/system"
	DefaultStaticDir      = config.DefaultSystemStaticDir
	DefaultStateDir       = config.DefaultSystemDataDir
	DefaultProxmoxISODir  = config.DefaultProxmoxISODir
)

// ErrAborted indicates that the user declined interactive confirmation (e.g. --purge without --yes).
var ErrAborted = errors.New("operation canceled")

// RealUser represents the actual non-root user behind an elevated session (e.g. SUDO_USER).
type RealUser struct {
	Username string
	HomeDir  string
	UID      int
	GID      int
}

// PayloadSummary summarizes the payload embedded inside lab-setup-<arch>.
type PayloadSummary struct {
	LabSize            int64
	ArchFiles          int
	HasEmbeddedRuntime bool
}

// InstallOptions configures the FHS installation executed by `lab-setup-<arch>`.
type InstallOptions struct {
	PayloadFS       fs.FS
	TargetPrefix    string
	PrefixExplicit  bool
	FallbackPrefix  string
	RootDir         string
	AppVersion      string
	GOOS            string
	GOARCH          string
	HostGOARCH      string
	AssumeYes       bool
	NoPrerequisites bool
	Stdin           io.Reader

	Geteuid        func() int
	Getenv         func(string) string
	LookupUser     func(string) (*user.User, error)
	LookupUID      func(string) (*user.User, error)
	LookupGroup    func(string) (*user.Group, error)
	Chown          func(string, int, int) error
	RunInteractive func(in io.Reader, out, errOut io.Writer, bin string, args ...string) error
}

// UninstallOptions configures FHS uninstallation shared between `lab uninstall` and `lab-setup-<arch> uninstall`.
type UninstallOptions struct {
	TargetPrefix   string
	PrefixExplicit bool
	FallbackPrefix string
	RootDir        string
	Purge          bool
	AssumeYes      bool
	Getenv         func(string) string
	LookupUser     func(string) (*user.User, error)
}

// ResolvePrefixFlag validates --prefix and --usr-bin together, returning the normalized path
// and a boolean indicating whether the prefix was explicitly chosen by the user.
func ResolvePrefixFlag(rawPrefix string, prefixExplicit bool, usrBin bool, fallbackPrefix string) (string, bool, error) {
	targetPrefix := strings.TrimSpace(rawPrefix)
	if usrBin {
		if prefixExplicit && filepath.Clean(targetPrefix) != filepath.Clean(fallbackPrefix) {
			return "", false, errors.New("cannot use --prefix and --usr-bin together with conflicting values")
		}
		targetPrefix = fallbackPrefix
		prefixExplicit = true
	}
	if targetPrefix == "" {
		return "", false, errors.New("--prefix cannot be empty")
	}
	return filepath.Clean(targetPrefix), prefixExplicit, nil
}

// ValidatePayload checks that the embedded payload contains `payload/lab` and `payload/archs/<arch>/arch.yaml`.
func ValidatePayload(payloadFS fs.FS) (PayloadSummary, error) {
	if payloadFS == nil {
		return PayloadSummary{}, errors.New("embedded payload not initialized")
	}

	labInfo, err := fs.Stat(payloadFS, "payload/"+BinaryName)
	if err != nil {
		return PayloadSummary{}, fmt.Errorf("incomplete payload: missing embedded binary %q (build with 'make setup' or 'make setup-all')", BinaryName)
	}
	if labInfo.IsDir() || labInfo.Size() == 0 {
		return PayloadSummary{}, fmt.Errorf("invalid payload: embedded binary %q is empty", BinaryName)
	}

	var archFiles int
	_ = fs.WalkDir(payloadFS, "payload/archs", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if path.Base(p) == "arch.yaml" {
			archFiles++
		}
		return nil
	})
	if archFiles == 0 {
		return PayloadSummary{}, errors.New("incomplete payload: no embedded 'archs/<arch>/arch.yaml' profiles (build with 'make setup' or 'make setup-all')")
	}

	var hasRuntime bool
	_ = fs.WalkDir(payloadFS, "payload/runtime", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if path.Base(p) != ".gitkeep" {
			hasRuntime = true
		}
		return nil
	})

	return PayloadSummary{
		LabSize:            labInfo.Size(),
		ArchFiles:          archFiles,
		HasEmbeddedRuntime: hasRuntime,
	}, nil
}

// ResolveRealUser detects the real non-root user when running under sudo/doas/pkexec.
func ResolveRealUser(
	euid int,
	getenv func(string) string,
	lookupUser func(string) (*user.User, error),
	lookupUID func(string) (*user.User, error),
) (RealUser, bool) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if lookupUser == nil {
		lookupUser = user.Lookup
	}
	if lookupUID == nil {
		lookupUID = user.LookupId
	}

	parseUser := func(u *user.User) (RealUser, bool) {
		if u == nil || u.Username == "" || u.Username == "root" || u.Uid == "0" {
			return RealUser{}, false
		}
		uid, uErr := strconv.Atoi(u.Uid)
		gid, gErr := strconv.Atoi(u.Gid)
		if uErr != nil || gErr != nil || uid <= 0 || gid < 0 {
			return RealUser{}, false
		}
		return RealUser{
			Username: u.Username,
			HomeDir:  u.HomeDir,
			UID:      uid,
			GID:      gid,
		}, true
	}

	if euid == 0 {
		for _, key := range []string{"SUDO_USER", "DOAS_USER"} {
			name := strings.TrimSpace(getenv(key))
			if name == "" || name == "root" {
				continue
			}
			if u, err := lookupUser(name); err == nil {
				if ru, ok := parseUser(u); ok {
					return ru, true
				}
			}
		}
		if pkUID := strings.TrimSpace(getenv("PKEXEC_UID")); pkUID != "" && pkUID != "0" {
			if u, err := lookupUID(pkUID); err == nil {
				if ru, ok := parseUser(u); ok {
					return ru, true
				}
			}
		}
		return RealUser{}, false
	}

	if u, err := lookupUID(strconv.Itoa(euid)); err == nil {
		if ru, ok := parseUser(u); ok {
			return ru, true
		}
	}
	return RealUser{}, false
}

// Install installs `lab`, `labdaemon`, `labproxy`, systemd units, completions, and static assets into `/usr/lib/penguins-lab/`,
// prepares `/var/lib/penguins-lab/{qemu-server,vms,run,ssl}` with proper ownership,
// and verifies `/var/lib/vz/template/iso/` (or creates the fallback `/var/lib/penguins-lab/iso`).
func Install(opts InstallOptions, out, errOut io.Writer) error {
	summary, err := ValidatePayload(opts.PayloadFS)
	if err != nil {
		return err
	}

	rootDir := normalizeRootDir(opts.RootDir)
	geteuid := opts.Geteuid
	if geteuid == nil {
		geteuid = os.Geteuid
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	chownFn := opts.Chown
	if chownFn == nil {
		chownFn = os.Chown
	}
	lookupGroup := opts.LookupGroup
	if lookupGroup == nil {
		lookupGroup = user.LookupGroup
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	hostArch := opts.HostGOARCH
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	appVer := strings.TrimSpace(opts.AppVersion)
	if appVer == "" {
		appVer = "devel"
	}

	resolvedPrefix, usedFallback, err := prepareTargetDir(opts.TargetPrefix, opts.PrefixExplicit, opts.FallbackPrefix)
	if err != nil {
		return err
	}
	if usedFallback {
		fmt.Fprintf(out, "==> Directory %s is not writable: falling back automatically to %s\n", opts.TargetPrefix, resolvedPrefix)
	}

	fmt.Fprintf(out, "==> Installing penguins-lab %s (%s/%s) into %s...\n", appVer, goos, goarch, resolvedPrefix)

	destBin := filepath.Join(resolvedPrefix, BinaryName)
	if err := installBinaryAtomic(opts.PayloadFS, "payload/"+BinaryName, destBin); err != nil {
		return fmt.Errorf("failed to install %s: %w", destBin, err)
	}
	fmt.Fprintf(out, "  [OK] %s (%.2f MiB)\n", destBin, float64(summary.LabSize)/(1024*1024))

	for _, companion := range []string{DaemonBinaryName, ProxyBinaryName} {
		if info, stErr := fs.Stat(opts.PayloadFS, "payload/"+companion); stErr == nil && !info.IsDir() && info.Size() > 0 {
			compDest := filepath.Join(resolvedPrefix, companion)
			if err := installBinaryAtomic(opts.PayloadFS, "payload/"+companion, compDest); err != nil {
				return fmt.Errorf("failed to install %s: %w", compDest, err)
			}
			fmt.Fprintf(out, "  [OK] %s (%.2f MiB)\n", compDest, float64(info.Size())/(1024*1024))
		}
	}

	if err := cleanupDuplicateStandardPrefix(resolvedPrefix, opts.TargetPrefix, opts.FallbackPrefix, opts.PrefixExplicit, out); err != nil {
		return err
	}

	if err := installSystemdUnits(rootDir, resolvedPrefix, opts.TargetPrefix, out); err != nil {
		return err
	}

	if _, err := completion.InstallSystemCompletions(completion.InstallOptions{
		Target:  completion.TargetLab,
		RootDir: rootDir,
		Geteuid: geteuid,
	}, out); err != nil {
		return fmt.Errorf("failed to install completions for %s: %w", BinaryName, err)
	}
	if hasInstalledSetupBinary(resolvedPrefix, opts.FallbackPrefix, goarch) {
		if _, err := completion.InstallSystemCompletions(completion.InstallOptions{
			Target:  completion.TargetLabSetup,
			RootDir: rootDir,
			Geteuid: geteuid,
		}, out); err != nil {
			return fmt.Errorf("failed to install completions for lab-setup: %w", err)
		}
	}

	staticDir := rootJoined(rootDir, DefaultStaticDir)
	archsDest := filepath.Join(staticDir, "archs")
	if err := copyEmbeddedTree(opts.PayloadFS, "payload/archs", archsDest, false); err != nil {
		return fmt.Errorf("failed to install arch profiles into %s: %w", archsDest, err)
	}
	fmt.Fprintf(out, "  [OK] %s (%d architectures)\n", archsDest, summary.ArchFiles)

	if summary.HasEmbeddedRuntime {
		runtimeDest := filepath.Join(staticDir, "runtime")
		if err := copyEmbeddedTree(opts.PayloadFS, "payload/runtime", runtimeDest, true); err != nil {
			return fmt.Errorf("failed to install embedded runtime into %s: %w", runtimeDest, err)
		}
		fmt.Fprintf(out, "  [OK] %s (embedded QEMU/UEFI runtime)\n", runtimeDest)
	}

	realUser, hasRealUser := ResolveRealUser(geteuid(), getenv, opts.LookupUser, opts.LookupUID)
	stateMode := os.FileMode(0o755)
	chownUID, chownGID := -1, -1
	ownerLabel := "root:root"

	if hasRealUser {
		stateMode = 0o775
		chownUID = realUser.UID
		chownGID = realUser.GID
		ownerLabel = fmt.Sprintf("%s (%d:%d)", realUser.Username, realUser.UID, realUser.GID)
	} else if grp, grpErr := lookupGroup("kvm"); grpErr == nil && grp != nil {
		if gid, convErr := strconv.Atoi(grp.Gid); convErr == nil && gid >= 0 {
			stateMode = os.ModeSetgid | 0o775
			chownUID = 0
			chownGID = gid
			ownerLabel = fmt.Sprintf("root:kvm (0:%d)", gid)
		}
	}

	runMode := os.FileMode(0o700)
	if !hasRealUser && chownGID >= 0 {
		runMode = os.ModeSetgid | 0o750
	}

	stateDir := rootJoined(rootDir, DefaultStateDir)
	for _, item := range []struct {
		dir  string
		mode os.FileMode
	}{
		{stateDir, stateMode},
		{filepath.Join(stateDir, "qemu-server"), stateMode},
		{filepath.Join(stateDir, "vms"), stateMode},
		{filepath.Join(stateDir, "run"), runMode},
	} {
		if err := ensureStateDir(item.dir, item.mode, chownUID, chownGID, chownFn); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "  [OK] %s/{qemu-server,vms,run} (permissions configured for %s)\n", stateDir, ownerLabel)

	sslDir := filepath.Join(stateDir, "ssl")
	sslUID, sslGID := -1, -1
	sslOwnerLabel := "0750"
	if geteuid() == 0 {
		sslUID, sslGID = 0, 0
		sslOwnerLabel = "0750, root:root"
		if grp, grpErr := lookupGroup("www-data"); grpErr == nil && grp != nil {
			if gid, convErr := strconv.Atoi(grp.Gid); convErr == nil && gid >= 0 {
				sslGID = gid
				sslOwnerLabel = fmt.Sprintf("0750, root:www-data (0:%d)", gid)
			}
		}
	}
	if err := ensureStateDir(sslDir, 0o750, sslUID, sslGID, chownFn); err != nil {
		return err
	}
	if rootDir == "/" && geteuid() == 0 {
		if _, _, tlsErr := tlscert.EnsureTLSConfig(config.NewPaths(stateDir), "", "www-data"); tlsErr != nil {
			return fmt.Errorf("initialize TLS certificates in %s: %w", sslDir, tlsErr)
		}
	}
	fmt.Fprintf(out, "  [OK] %s (%s)\n", sslDir, sslOwnerLabel)

	pveISODir := rootJoined(rootDir, DefaultProxmoxISODir)
	if isReadableDir(pveISODir) {
		fmt.Fprintf(out, "  [OK] Detected ISO directory: %s\n", pveISODir)
	} else {
		fallbackISO := filepath.Join(stateDir, "iso")
		if err := ensureStateDir(fallbackISO, stateMode, chownUID, chownGID, chownFn); err != nil {
			return err
		}
		fmt.Fprintf(out, "  [OK] %s not found: created fallback ISO directory %s\n", pveISODir, fallbackISO)
	}

	prereqWarn := false
	switch {
	case opts.NoPrerequisites:
		fmt.Fprintln(out, "==> Host prerequisite check skipped (--no-prerequisites).")
	case rootDir != "/":
		fmt.Fprintf(out, "==> Host prerequisite check skipped (--root %s).\n", rootDir)
	case goarch != hostArch:
		fmt.Fprintf(out, "==> Host prerequisite check skipped (target architecture %s on %s host).\n", goarch, hostArch)
	case opts.RunInteractive != nil:
		setupArgs := []string{"setup"}
		if opts.AssumeYes {
			setupArgs = append(setupArgs, "-y")
		}
		fmt.Fprintf(out, "==> Checking host prerequisites (%s %s)...\n", destBin, strings.Join(setupArgs, " "))
		if runErr := opts.RunInteractive(opts.Stdin, out, errOut, destBin, setupArgs...); runErr != nil {
			prereqWarn = true
			fmt.Fprintf(errOut, "  [WARN] Host prerequisite check/installation did not complete: %v\n", runErr)
			fmt.Fprintf(errOut, "         You can run 'sudo %s setup' later to check host packages.\n", destBin)
		}
	}

	if rootDir == "/" && !isDirInPath(resolvedPrefix, getenv("PATH")) && opts.FallbackPrefix != "" && filepath.Clean(resolvedPrefix) != filepath.Clean(opts.FallbackPrefix) {
		fmt.Fprintf(out, "Note: %s is not in the current PATH (e.g. sudo secure_path). Use --usr-bin or add %s to PATH if needed.\n",
			resolvedPrefix, resolvedPrefix)
	}

	if prereqWarn {
		fmt.Fprintln(out, "==> Installation completed (with host prerequisite warning).")
	} else {
		fmt.Fprintln(out, "==> Installation completed successfully!")
	}
	if rootDir == "/" {
		fmt.Fprintln(out, "    Start services: sudo systemctl enable --now labdaemon.service labproxy.service")
		fmt.Fprintln(out, "    Without systemd: sudo lab web start")
		fmt.Fprintln(out, "    Web UI: https://127.0.0.1:7006 (sign in with Linux @pam or @lab user)")
	}
	return nil
}

// Uninstall uninstalls `penguins-lab` (identical logic for `lab uninstall` and `lab-setup-<arch> uninstall`).
// Without --purge it preserves `/var/lib/penguins-lab/` and `/var/lib/vz/template/iso/`.
// With --purge it also removes `/var/lib/penguins-lab/` and `~/.local/share/penguins-lab/`,
// prompting for confirmation (unless --yes is set) and never touching `/var/lib/vz/template/iso/`.
func Uninstall(opts UninstallOptions, in io.Reader, out io.Writer) error {
	rootDir := normalizeRootDir(opts.RootDir)
	targetPrefix := filepath.Clean(opts.TargetPrefix)
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	staticDir := rootJoined(rootDir, DefaultStaticDir)
	stateDir := rootJoined(rootDir, DefaultStateDir)
	pveISODir := rootJoined(rootDir, DefaultProxmoxISODir)
	userDataDirs := candidateUserDataDirs(rootDir, getenv, opts.LookupUser)

	if opts.Purge && !opts.AssumeYes {
		fmt.Fprintf(out, "WARNING: --purge will permanently delete all VMs, .qcow2 disks, and data in %s and ~/.local/share/penguins-lab (preserving %s).\n",
			stateDir, pveISODir)
		fmt.Fprint(out, "Continue with complete removal? [y/N] ")
		if !setup.Confirm(in) {
			fmt.Fprintln(out, "==> Operation canceled.")
			return ErrAborted
		}
	}

	if opts.Purge {
		fmt.Fprintf(out, "==> Purging penguins-lab from %s...\n", targetPrefix)
	} else {
		fmt.Fprintf(out, "==> Uninstalling penguins-lab from %s...\n", targetPrefix)
	}

	// 1. Stop any running Web UI daemons (and, when --purge is set, any active VMs before removing archs/).
	allDataDirs := append([]string{stateDir}, userDataDirs...)
	for _, d := range allDataDirs {
		p := config.Paths{
			LabDir:        d,
			ArchsDir:      filepath.Join(staticDir, "archs"),
			ISODir:        pveISODir,
			RuntimeDir:    filepath.Join(staticDir, "runtime"),
			QemuServerDir: filepath.Join(d, "qemu-server"),
			VMsDir:        filepath.Join(d, "vms"),
			RunDir:        filepath.Join(d, "run"),
		}
		_ = proxy.StopStack(p, 3*time.Second, out)
		if opts.Purge {
			stopActiveVMsForPurge(p, out)
		}
	}

	// 2. Remove `lab`, `labdaemon`, and `labproxy` binaries from target prefix (and standard fallback if --prefix was not explicit),
	//    plus systemd unit files `labdaemon.service` and `labproxy.service`.
	if rootDir == "/" {
		stopSystemdUnitsBestEffort()
	}

	for _, bin := range []string{BinaryName, DaemonBinaryName, ProxyBinaryName} {
		binPath := filepath.Join(targetPrefix, bin)
		removed, err := RemoveFileIfExists(binPath)
		if err != nil {
			return fmt.Errorf("failed to remove %s: %w", binPath, err)
		}
		if removed {
			fmt.Fprintf(out, "  [REMOVED] %s\n", binPath)
		} else if bin == BinaryName {
			fmt.Fprintf(out, "  [ABSENT] %s\n", binPath)
		}

		if !opts.PrefixExplicit && opts.FallbackPrefix != "" && targetPrefix != filepath.Clean(opts.FallbackPrefix) {
			altBin := filepath.Join(filepath.Clean(opts.FallbackPrefix), bin)
			altRemoved, altErr := RemoveFileIfExists(altBin)
			if altErr != nil {
				return fmt.Errorf("failed to remove %s: %w", altBin, altErr)
			}
			if altRemoved {
				fmt.Fprintf(out, "  [REMOVED] %s\n", altBin)
			}
		}
	}

	if err := removeSystemdUnits(rootDir, out); err != nil {
		return err
	}

	// 2b. Remove system autocompletion files (bash, zsh, fish).
	if _, err := completion.RemoveSystemCompletions(rootDir, out); err != nil {
		return err
	}

	// 3. Remove static assets `/usr/lib/penguins-lab/`.
	staticRemoved, err := removePenguinsLabDir(staticDir, pveISODir)
	if err != nil {
		return fmt.Errorf("failed to remove %s: %w", staticDir, err)
	}
	if staticRemoved {
		fmt.Fprintf(out, "  [REMOVED] %s\n", staticDir)
	} else {
		fmt.Fprintf(out, "  [ABSENT] %s\n", staticDir)
	}

	// 4. Handle data directories (`/var/lib/penguins-lab/` and `~/.local/share/penguins-lab/`) with a strict guard on `/var/lib/vz/template/iso/`.
	if !opts.Purge {
		if pathExistsLstat(stateDir) {
			fmt.Fprintf(out, "  [KEPT] %s (pass --purge to also remove VMs, .qcow2 disks, and data)\n", stateDir)
		}
		for _, uDir := range userDataDirs {
			if pathExistsLstat(uDir) {
				fmt.Fprintf(out, "  [KEPT] %s (pass --purge to also remove user data)\n", uDir)
			}
		}
		if pathExistsLstat(pveISODir) {
			fmt.Fprintf(out, "  [KEPT] %s\n", pveISODir)
		}
		fmt.Fprintln(out, "==> Uninstallation completed.")
		return nil
	}

	statePurged, err := removePenguinsLabDir(stateDir, pveISODir)
	if err != nil {
		return fmt.Errorf("failed to purge %s: %w", stateDir, err)
	}
	if statePurged {
		fmt.Fprintf(out, "  [PURGED] %s\n", stateDir)
	} else {
		fmt.Fprintf(out, "  [ABSENT] %s\n", stateDir)
	}

	for _, uDir := range userDataDirs {
		uPurged, uErr := removePenguinsLabDir(uDir, pveISODir)
		if uErr != nil {
			return fmt.Errorf("failed to purge %s: %w", uDir, uErr)
		}
		if uPurged {
			fmt.Fprintf(out, "  [PURGED] %s\n", uDir)
		}
	}

	if pathExistsLstat(pveISODir) {
		fmt.Fprintf(out, "  [KEPT] %s (shared Proxmox VE ISOs)\n", pveISODir)
	}

	fmt.Fprintln(out, "==> Purge completed.")
	return nil
}

// RemoveFileIfExists removes a single file (or symlink) if it exists.
func RemoveFileIfExists(p string) (bool, error) {
	err := os.Remove(p)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func hasInstalledSetupBinary(resolvedPrefix, fallbackPrefix, goarch string) bool {
	names := []string{"lab-setup"}
	if goarch != "" {
		names = append(names, "lab-setup-"+goarch)
	}
	for _, dir := range []string{resolvedPrefix, fallbackPrefix} {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		for _, name := range names {
			st, err := os.Stat(filepath.Join(dir, name))
			if err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
				return true
			}
		}
	}
	return false
}

// SystemdDaemonUnit renders `labdaemon.service` (modeled after Proxmox VE's `pvedaemon.service`: runs as root on 127.0.0.1:7085 + labdaemon.sock).
func SystemdDaemonUnit(binPrefix string) string {
	daemonBin := filepath.Join(binPrefix, DaemonBinaryName)
	return fmt.Sprintf(`[Unit]
Description=Penguins Lab Privileged API Daemon (labdaemon)
ConditionPathExists=%s
After=network.target

[Service]
Type=simple
User=root
Group=root
ExecStart=%s --addr 127.0.0.1:7085 --socket /var/lib/penguins-lab/run/labdaemon.sock --proxy-group www-data
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
`, daemonBin, daemonBin)
}

// SystemdProxyUnit renders `labproxy.service` (modeled after Proxmox VE's `pveproxy.service`: runs as www-data on HTTPS 0.0.0.0:7006 after labdaemon.service).
func SystemdProxyUnit(binPrefix string) string {
	proxyBin := filepath.Join(binPrefix, ProxyBinaryName)
	return fmt.Sprintf(`[Unit]
Description=Penguins Lab HTTPS API Proxy & Web UI Server (labproxy)
ConditionPathExists=%s
Wants=labdaemon.service
After=network.target labdaemon.service

[Service]
Type=simple
User=www-data
Group=www-data
ExecStart=%s --bind 0.0.0.0:7006 --daemon-addr 127.0.0.1:7085
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
`, proxyBin, proxyBin)
}

func installSystemdUnits(rootDir, resolvedPrefix, targetPrefix string, out io.Writer) error {
	unitBinPrefix := DefaultInstallPrefix
	if rootDir == "/" {
		unitBinPrefix = resolvedPrefix
	} else if cleanRoot := filepath.Clean(rootDir); strings.HasPrefix(resolvedPrefix, cleanRoot+string(filepath.Separator)) {
		unitBinPrefix = "/" + strings.TrimPrefix(resolvedPrefix, cleanRoot+string(filepath.Separator))
	} else if strings.TrimSpace(targetPrefix) != "" && !strings.HasPrefix(targetPrefix, filepath.Clean(rootDir)) {
		unitBinPrefix = targetPrefix
	}

	unitDir := rootJoined(rootDir, SystemdUnitDir)
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return fmt.Errorf("failed to create systemd unit dir %s: %w", unitDir, err)
	}

	units := []struct {
		name    string
		content string
	}{
		{"labdaemon.service", SystemdDaemonUnit(unitBinPrefix)},
		{"labproxy.service", SystemdProxyUnit(unitBinPrefix)},
	}
	for _, u := range units {
		dst := filepath.Join(unitDir, u.name)
		if err := os.WriteFile(dst, []byte(u.content), 0o644); err != nil {
			return fmt.Errorf("failed to write %s: %w", dst, err)
		}
		fmt.Fprintf(out, "  [OK] %s\n", dst)
	}

	if rootDir == "/" {
		if systemctl, err := exec.LookPath("systemctl"); err == nil {
			_ = exec.Command(systemctl, "daemon-reload").Run()
		}
	}
	return nil
}

func removeSystemdUnits(rootDir string, out io.Writer) error {
	for _, dirRel := range []string{SystemdUnitDir, "/etc/systemd/system"} {
		unitDir := rootJoined(rootDir, dirRel)
		for _, name := range []string{"labproxy.service", "labdaemon.service"} {
			removed, err := RemoveFileIfExists(filepath.Join(unitDir, name))
			if err != nil {
				return fmt.Errorf("failed to remove %s: %w", filepath.Join(unitDir, name), err)
			}
			if removed {
				fmt.Fprintf(out, "  [REMOVED] %s\n", filepath.Join(unitDir, name))
			}
		}
	}
	if rootDir == "/" {
		if systemctl, err := exec.LookPath("systemctl"); err == nil {
			_ = exec.Command(systemctl, "daemon-reload").Run()
		}
	}
	return nil
}

func stopSystemdUnitsBestEffort() {
	if systemctl, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command(systemctl, "disable", "--now", "labproxy.service", "labdaemon.service").Run()
	}
}

func stopActiveVMsForPurge(paths config.Paths, out io.Writer) {
	if (!isReadableDir(paths.QemuServerDir) && !isReadableDir(paths.VMsDir)) || !isReadableDir(paths.ArchsDir) {
		return
	}
	instances, err := config.LoadAllVMs(paths)
	if err != nil {
		return
	}
	for _, inst := range instances {
		archCfg, archErr := config.LoadArch(paths, inst.Arch)
		if archErr != nil {
			continue
		}
		if _, _, running := vm.GetRunningState(paths, inst, archCfg); running {
			_ = vm.Stop(paths, inst, vm.StopOptions{Force: true, Timeout: 3 * time.Second}, out)
		}
	}
}

func removePenguinsLabDir(dir string, protectedISODir string) (bool, error) {
	cleanDir := filepath.Clean(dir)
	if filepath.Base(cleanDir) != "penguins-lab" {
		return false, fmt.Errorf("refusing to remove unexpected path %s", cleanDir)
	}
	if isProtectedISOPath(cleanDir, protectedISODir) {
		return false, fmt.Errorf("refusing to touch protected ISO directory %s", protectedISODir)
	}

	info, err := os.Lstat(cleanDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	// If it is a symlink, remove only the symlink itself without traversing it.
	if info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(cleanDir); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := os.RemoveAll(cleanDir); err != nil {
		return false, err
	}
	return true, nil
}

func isProtectedISOPath(candidate, protectedISO string) bool {
	if strings.TrimSpace(protectedISO) == "" {
		return false
	}
	cleanCand := filepath.Clean(candidate)
	cleanISO := filepath.Clean(protectedISO)
	if cleanCand == cleanISO {
		return true
	}
	return strings.HasPrefix(cleanISO, cleanCand+string(filepath.Separator))
}

func candidateUserDataDirs(rootDir string, getenv func(string) string, lookupUser func(string) (*user.User, error)) []string {
	if lookupUser == nil {
		lookupUser = user.Lookup
	}
	seen := make(map[string]bool)
	var dirs []string

	addHome := func(homeRelOrAbs string) {
		trimmed := strings.TrimSpace(homeRelOrAbs)
		if trimmed == "" || trimmed == "/" {
			return
		}
		dataPath := filepath.Clean(filepath.Join(rootDir, strings.TrimPrefix(trimmed, "/"), ".local", "share", "penguins-lab"))
		if filepath.Base(dataPath) != "penguins-lab" || seen[dataPath] {
			return
		}
		seen[dataPath] = true
		dirs = append(dirs, dataPath)
	}

	addHome("/root")

	if entries, err := os.ReadDir(filepath.Join(rootDir, "home")); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || name == "." || name == ".." {
				continue
			}
			addHome(filepath.Join("/home", name))
		}
	}

	if f, err := os.Open(filepath.Join(rootDir, "etc", "passwd")); err == nil {
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			fields := strings.Split(scanner.Text(), ":")
			if len(fields) < 7 {
				continue
			}
			uid, err := strconv.Atoi(fields[2])
			if err != nil || (uid != 0 && (uid < 1000 || uid >= 60000)) {
				continue
			}
			shell := fields[6]
			if strings.HasSuffix(shell, "nologin") || strings.HasSuffix(shell, "/false") {
				continue
			}
			addHome(fields[5])
		}
		_ = f.Close()
	}

	if rootDir == "/" && getenv != nil {
		for _, key := range []string{"SUDO_USER", "DOAS_USER"} {
			if uName := strings.TrimSpace(getenv(key)); uName != "" {
				if u, err := lookupUser(uName); err == nil && u.HomeDir != "" {
					addHome(u.HomeDir)
				}
			}
		}
		if homeEnv := strings.TrimSpace(getenv("HOME")); homeEnv != "" {
			addHome(homeEnv)
		}
	}

	return dirs
}

func ensureStateDir(dir string, mode os.FileMode, uid, gid int, chownFn func(string, int, int) error) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	if uid >= 0 && gid >= 0 && chownFn != nil {
		if err := chownFn(dir, uid, gid); err != nil {
			return fmt.Errorf("set owner on %s: %w", dir, err)
		}
	}
	if err := os.Chmod(dir, mode); err != nil {
		return fmt.Errorf("set permissions on %s: %w", dir, err)
	}
	return nil
}

func cleanupDuplicateStandardPrefix(resolvedPrefix, defaultPrefix, fallbackPrefix string, prefixExplicit bool, out io.Writer) error {
	cleanResolved := filepath.Clean(resolvedPrefix)
	cleanDefault := ""
	cleanFallback := ""
	if defaultPrefix != "" {
		cleanDefault = filepath.Clean(defaultPrefix)
	}
	if fallbackPrefix != "" {
		cleanFallback = filepath.Clean(fallbackPrefix)
	}
	if prefixExplicit && cleanResolved != cleanDefault && cleanResolved != cleanFallback {
		return nil
	}
	if cleanResolved != cleanDefault && cleanResolved != cleanFallback {
		return nil
	}

	for _, alt := range []string{cleanDefault, cleanFallback} {
		if alt == "" || alt == cleanResolved {
			continue
		}
		dupPath := filepath.Join(alt, BinaryName)
		removed, err := RemoveFileIfExists(dupPath)
		if err != nil {
			return fmt.Errorf("remove duplicate %s: %w", dupPath, err)
		}
		if removed {
			fmt.Fprintf(out, "  [CLEANUP] Removed duplicate %s\n", dupPath)
		}
	}
	return nil
}

func prepareTargetDir(targetPrefix string, prefixExplicit bool, fallback string) (string, bool, error) {
	if err := probeWritableDir(targetPrefix); err != nil {
		if !prefixExplicit && fallback != "" && filepath.Clean(targetPrefix) != filepath.Clean(fallback) {
			if fbErr := probeWritableDir(fallback); fbErr == nil {
				return filepath.Clean(fallback), true, nil
			}
		}
		return "", false, fmt.Errorf("destination directory %s is not usable: %w", targetPrefix, err)
	}
	return filepath.Clean(targetPrefix), false, nil
}

func probeWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".lab-setup-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

func installBinaryAtomic(payloadFS fs.FS, embeddedPath string, destPath string) (retErr error) {
	src, err := payloadFS.Open(embeddedPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dir := filepath.Dir(destPath)
	base := filepath.Base(destPath)

	tmpFile, err := os.CreateTemp(dir, fmt.Sprintf(".%s.tmp-*", base))
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if retErr != nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, src); err != nil {
		return err
	}
	if err := tmpFile.Chmod(0o755); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return err
	}

	return os.Rename(tmpPath, destPath)
}

func copyEmbeddedTree(srcFS fs.FS, srcRoot string, dstRoot string, runtimeTree bool) error {
	return fs.WalkDir(srcFS, srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(p, srcRoot)
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return os.MkdirAll(dstRoot, 0o755)
		}
		if path.Base(p) == ".gitkeep" {
			return nil
		}
		target := filepath.Join(dstRoot, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if runtimeTree && isRuntimeExecutableRel(rel) {
			mode = 0o755
		}
		return writeFSFileAtomic(srcFS, p, target, mode)
	})
}

func isRuntimeExecutableRel(relSlash string) bool {
	if strings.HasPrefix(relSlash, "bin/") ||
		strings.HasPrefix(relSlash, "usr/bin/") ||
		strings.HasPrefix(relSlash, "sbin/") ||
		strings.HasPrefix(relSlash, "usr/sbin/") ||
		strings.HasPrefix(relSlash, "usr/libexec/") {
		return true
	}
	base := path.Base(relSlash)
	return strings.HasSuffix(base, ".so") || strings.Contains(base, ".so.")
}

func writeFSFileAtomic(srcFS fs.FS, srcPath, destPath string, mode os.FileMode) (retErr error) {
	in, err := srcFS.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	dir := filepath.Dir(destPath)
	tmp, err := os.CreateTemp(dir, ".lab-asset-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if retErr != nil {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	closed = true
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, destPath)
}

func normalizeRootDir(rootDir string) string {
	trimmed := strings.TrimSpace(rootDir)
	if trimmed == "" {
		return "/"
	}
	return filepath.Clean(trimmed)
}

func rootJoined(rootDir, sysPath string) string {
	if rootDir == "" || rootDir == "/" {
		return filepath.Clean(sysPath)
	}
	return filepath.Join(rootDir, strings.TrimPrefix(sysPath, "/"))
}

func isReadableDir(dir string) bool {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return false
	}
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func pathExistsLstat(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func isDirInPath(dir string, pathEnv string) bool {
	cleanDir := filepath.Clean(dir)
	for _, entry := range filepath.SplitList(pathEnv) {
		if entry != "" && filepath.Clean(entry) == cleanDir {
			return true
		}
	}
	return false
}
