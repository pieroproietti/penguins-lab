package setup

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

// PackageRequirement describes a Debian package checked by `lab setup`.
type PackageRequirement struct {
	Name              string
	Scope             string
	Description       string
	Installed         bool
	InIsolatedRuntime bool
	HostClient        bool
}

// KVMStatus summarizes the status of /dev/kvm and 'kvm' group membership.
type KVMStatus struct {
	DevicePath  string
	Exists      bool
	ReadWrite   bool
	GroupExists bool
	TargetUser  string
	InKVMGroup  bool
}

// Report summarizes the non-destructive inspection of the Debian/Proxmox/KVM environment.
type Report struct {
	OSPrettyName       string
	IsDebianLike       bool
	IsProxmox          bool
	HostArch           string
	Archs              []string
	Packages           []PackageRequirement
	MissingPkgs        []string
	RuntimeMissingPkgs []string
	KVM                KVMStatus
}

// Options configures `lab setup` (alias `deps`) and provides injectable hooks for testing.
type Options struct {
	Archs     []string
	CheckOnly bool
	AssumeYes bool
	NoGUI     bool

	HostArch    string
	PkgChecker  func(pkg string) bool
	KVMPath     string
	OSRelease   string
	EUID        *int
	LookPath    func(file string) (string, error)
	RunCmd      func(name string, args []string, in io.Reader, out, errOut io.Writer) error
	RunCmdInDir func(dir, name string, args []string, in io.Reader, out, errOut io.Writer) error
	DepResolver func(pkgs []string, isSatisfied func(string) bool) ([]string, error)
}

type basePkg struct {
	Name        string
	Description string
	GUIOnly     bool
	HostClient  bool
}

var baseDebianPackages = []basePkg{
	{Name: "qemu-utils", Description: "qemu-img for creating and managing qcow2 disks"},
	{Name: "qemu-system-data", Description: "shared data, keymaps, and ROMs for QEMU"},
	{Name: "qemu-system-modules-spice", Description: "SPICE graphics modules and vdagent clipboard channel"},
	{Name: "openssh-client", Description: "ssh client for VM access", HostClient: true},
	{Name: "virt-viewer", Description: "remote-viewer graphical client for SPICE consoles", GUIOnly: true, HostClient: true},
}

// Recommended QEMU ROM packages in Debian (needed in the isolated runtime for virtio-net-pci and bochs-display).
var proxmoxRecommendedROMPackages = []string{
	"ipxe-qemu",
	"seabios",
}

// System/PVE packages that must never be extracted into the isolated runtime.
var neverExtractProxmoxPkgs = map[string]bool{
	"libc6":        true,
	"pve-qemu-kvm": true,
	"proxmox-ve":   true,
	"qemu-server":  true,
}

var archPkgDescriptions = map[string]string{
	"qemu-system-x86":      "QEMU x86_64 / amd64 emulator",
	"ovmf":                 "EDK2 UEFI firmware (OVMF) for amd64",
	"qemu-system-arm":      "QEMU AArch64 / arm64 emulator",
	"qemu-efi-aarch64":     "EDK2 UEFI firmware (AAVMF) for arm64",
	"qemu-system-misc":     "additional QEMU emulators (includes qemu-system-loongarch64)",
	"qemu-efi-loongarch64": "EDK2 UEFI firmware for loong64 (loongarch64)",
	"qemu-system-riscv":    "QEMU RISC-V 64-bit emulator",
	"qemu-efi-riscv64":     "EDK2 UEFI firmware for riscv64",
	"opensbi":              "OpenSBI boot firmware for riscv64",
}

// Inspect checks Debian packages (via dpkg-query and isolated runtime on Proxmox VE),
// Proxmox VE guard status, and /dev/kvm access.
func Inspect(paths config.Paths, opts Options) (Report, error) {
	pkgCheck := opts.PkgChecker
	if pkgCheck == nil {
		pkgCheck = IsDebInstalled
	}
	kvmPath := opts.KVMPath
	if kvmPath == "" {
		kvmPath = vm.DefaultKVMDevice
	}
	osRelease := opts.OSRelease
	if osRelease == "" {
		osRelease = "/etc/os-release"
	}
	hostArch := opts.HostArch
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	hostArch = config.NormalizeArch(hostArch)

	targetArchs, err := resolveTargetArchs(paths, opts.Archs, hostArch)
	if err != nil {
		return Report{}, err
	}

	pretty, isDeb := parseOSRelease(osRelease)
	isPVE := isProxmoxDetected(pkgCheck)

	seen := make(map[string]int)
	var reqs []PackageRequirement
	addReq := func(name, scope, desc string, hostClient bool) {
		if idx, ok := seen[name]; ok {
			if !strings.Contains(reqs[idx].Scope, scope) {
				reqs[idx].Scope += "," + scope
			}
			if !hostClient {
				reqs[idx].HostClient = false
			}
			return
		}
		seen[name] = len(reqs)
		sysInstalled := pkgCheck(name)
		inRuntime := !sysInstalled && isPVE && !hostClient && IsExtractedInRuntime(paths.RuntimeDir, name)
		reqs = append(reqs, PackageRequirement{
			Name:              name,
			Scope:             scope,
			Description:       desc,
			Installed:         sysInstalled || inRuntime,
			InIsolatedRuntime: inRuntime,
			HostClient:        hostClient,
		})
	}

	for _, b := range baseDebianPackages {
		if b.GUIOnly && opts.NoGUI {
			continue
		}
		addReq(b.Name, "base", b.Description, b.HostClient)
	}

	for _, a := range targetArchs {
		archCfg, err := config.LoadArch(paths, a)
		if err != nil {
			return Report{}, err
		}
		for _, pkg := range archCfg.DebPackages {
			desc := archPkgDescriptions[pkg]
			if desc == "" {
				desc = "architecture dependency for " + archCfg.Name
			}
			if strings.HasPrefix(pkg, "qemu-system-") {
				if config.NormalizeArch(archCfg.HostArch) == hostArch {
					desc += fmt.Sprintf(" (native KVM on %s)", hostArch)
				} else {
					desc += " (TCG emulation)"
				}
			}
			addReq(pkg, archCfg.Name, desc, false)
		}
	}

	var missing []string
	var runtimeMissing []string
	for _, r := range reqs {
		if !r.Installed {
			missing = append(missing, r.Name)
			if !r.HostClient {
				runtimeMissing = append(runtimeMissing, r.Name)
			}
		}
	}

	return Report{
		OSPrettyName:       pretty,
		IsDebianLike:       isDeb,
		IsProxmox:          isPVE,
		HostArch:           hostArch,
		Archs:              targetArchs,
		Packages:           reqs,
		MissingPkgs:        missing,
		RuntimeMissingPkgs: runtimeMissing,
		KVM:                inspectKVM(kvmPath),
	}, nil
}

// Run performs diagnostics and:
//   - on Proxmox VE hosts (PVE guard active): NEVER calls `apt-get install`, instead downloading missing
//     `.deb` archives into a temporary directory and extracting binaries, libraries, and firmware into the isolated runtime;
//   - on standard Debian hosts: proposes or runs `apt-get update && apt-get install -y` for missing packages.
func Run(paths config.Paths, opts Options, in io.Reader, out, errOut io.Writer) error {
	rep, err := Inspect(paths, opts)
	if err != nil {
		return err
	}

	euid := os.Geteuid()
	if opts.EUID != nil {
		euid = *opts.EUID
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	runCmd := opts.RunCmd
	if runCmd == nil {
		runCmd = defaultRunCmd
	}
	runInDir := opts.RunCmdInDir
	if runInDir == nil {
		if opts.RunCmd != nil {
			runInDir = wrapRunCmdInDir(opts.RunCmd)
		} else {
			runInDir = defaultRunCmdInDir
		}
	}

	printReport(rep, out)

	if !rep.IsDebianLike {
		fmt.Fprintln(out, "\n==> Non-Debian system detected: install the equivalent QEMU/UEFI packages manually.")
		return nil
	}

	if rep.IsProxmox {
		return runProxmoxIsolatedSetup(paths, rep, opts, euid, lookPath, runCmd, runInDir, in, out, errOut)
	}

	if len(rep.MissingPkgs) == 0 {
		fmt.Fprintln(out, "\n==> All required Debian packages are installed.")
		return nil
	}

	preview := formatAptPreview(rep.MissingPkgs, euid, lookPath)
	fmt.Fprintf(out, "\n==> Missing packages (%d): %s\n", len(rep.MissingPkgs), strings.Join(rep.MissingPkgs, " "))
	fmt.Fprintf(out, "    Command: %s\n", preview)

	if opts.CheckOnly {
		return nil
	}

	proceed := opts.AssumeYes
	if !proceed {
		fmt.Fprintf(out, "\nInstall the %d missing packages now via apt-get? [y/N] ", len(rep.MissingPkgs))
		proceed = Confirm(in)
	}
	if !proceed {
		fmt.Fprintln(out, "==> Installation canceled.")
		return nil
	}

	if err := runAptInstall(rep.MissingPkgs, euid, lookPath, runCmd, in, out, errOut); err != nil {
		return err
	}
	fmt.Fprintln(out, "==> Installation completed successfully.")
	return nil
}

// Confirm reads an interactive [y/N] confirmation from an io.Reader.
func Confirm(in io.Reader) bool {
	if in == nil {
		return false
	}
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}

// IsDebInstalled checks via dpkg-query whether a Debian package is installed on the host.
func IsDebInstalled(pkg string) bool {
	out, err := exec.Command("dpkg-query", "-W", "-f=${db:Status-Status}\n", pkg).Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "installed" {
			return true
		}
	}
	return false
}

// IsExtractedInRuntime checks whether a .deb package has already been extracted into the isolated runtime.
func IsExtractedInRuntime(runtimeDir, pkg string) bool {
	cleanPkg := cleanPkgToken(pkg)
	if cleanPkg == "" || strings.TrimSpace(runtimeDir) == "" {
		return false
	}
	marker := runtimePackageMarkerPath(runtimeDir, cleanPkg)
	if st, err := os.Stat(marker); err == nil && !st.IsDir() {
		return true
	}
	// Compatible fallback for pre-existing manual extractions (only when .packages does not exist yet).
	if _, err := os.Stat(filepath.Join(runtimeDir, ".packages")); os.IsNotExist(err) {
		if _, docErr := os.Lstat(filepath.Join(runtimeDir, "usr", "share", "doc", cleanPkg)); docErr == nil {
			return true
		}
	}
	return false
}

func isProxmoxDetected(pkgCheck func(string) bool) bool {
	return pkgCheck("pve-qemu-kvm") || pkgCheck("proxmox-ve") || pkgCheck("qemu-server")
}

func runtimePackageMarkerPath(runtimeDir, pkg string) string {
	return filepath.Join(runtimeDir, ".packages", pkg)
}

func markRuntimePackageExtracted(runtimeDir, pkg, debFile string) error {
	dir := filepath.Join(runtimeDir, ".packages")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	content := filepath.Base(debFile) + "\n"
	return os.WriteFile(filepath.Join(dir, pkg), []byte(content), 0o644)
}

func runProxmoxIsolatedSetup(
	paths config.Paths,
	rep Report,
	opts Options,
	euid int,
	lookPath func(string) (string, error),
	runCmd func(name string, args []string, in io.Reader, out, errOut io.Writer) error,
	runInDir func(dir, name string, args []string, in io.Reader, out, errOut io.Writer) error,
	in io.Reader,
	out, errOut io.Writer,
) error {
	fmt.Fprintln(out, "\n==> Proxmox VE host detected (pve-qemu-kvm / qemu-server): Proxmox VE guard active.")
	fmt.Fprintln(out, "    apt-get install is disabled to protect pve-qemu-kvm and host system packages.")
	fmt.Fprintf(out, "    Isolated runtime: %s\n", paths.RuntimeDir)

	pkgCheck := opts.PkgChecker
	if pkgCheck == nil {
		pkgCheck = IsDebInstalled
	}
	isMockCmd := opts.RunCmd != nil || opts.RunCmdInDir != nil

	isSatisfied := func(pkg string) bool {
		clean := cleanPkgToken(pkg)
		if clean == "" || neverExtractProxmoxPkgs[clean] {
			return true
		}
		return pkgCheck(clean) || IsExtractedInRuntime(paths.RuntimeDir, clean)
	}

	seeds := append([]string(nil), rep.RuntimeMissingPkgs...)

	// If markers exist but actual binaries/firmware for any requested architecture are missing
	// in the runtime (e.g. interrupted previous extraction), re-queue packages not installed system-wide.
	if len(seeds) == 0 && !isMockCmd {
		for _, a := range rep.Archs {
			archCfg, err := config.LoadArch(paths, a)
			if err != nil {
				continue
			}
			if _, ok := vm.ResolveRuntime(paths, archCfg); !ok {
				for _, b := range baseDebianPackages {
					if !b.HostClient && !pkgCheck(b.Name) && !slices.Contains(seeds, b.Name) {
						seeds = append(seeds, b.Name)
					}
				}
				for _, p := range archCfg.DebPackages {
					if !pkgCheck(p) && !slices.Contains(seeds, p) {
						seeds = append(seeds, p)
					}
				}
			}
		}
	}

	if len(seeds) == 0 {
		fmt.Fprintf(out, "\n==> All required QEMU/UEFI packages are already available for %s.\n",
			strings.Join(rep.Archs, ", "))
		return nil
	}

	var pkgsToExtract []string
	switch {
	case opts.DepResolver != nil:
		resolved, err := opts.DepResolver(seeds, isSatisfied)
		if err != nil {
			return fmt.Errorf(".deb dependency resolution failed: %w", err)
		}
		pkgsToExtract = deduplicatePackages(resolved)
	case !isMockCmd:
		if _, err := lookPath("apt-cache"); err == nil {
			resolved, depErr := resolveProxmoxDebClosure(seeds, isSatisfied)
			if depErr == nil && len(resolved) > 0 {
				pkgsToExtract = resolved
			}
		}
		if len(pkgsToExtract) == 0 {
			pkgsToExtract = deduplicatePackages(seeds)
		}
	default:
		pkgsToExtract = deduplicatePackages(seeds)
	}

	fmt.Fprintf(out, "\n==> .deb packages for the isolated runtime (%d): %s\n",
		len(pkgsToExtract), strings.Join(pkgsToExtract, " "))

	if opts.CheckOnly {
		fmt.Fprintf(out, "    --check mode: no downloads or changes performed in %s.\n", paths.RuntimeDir)
		return nil
	}

	if _, err := lookPath("apt-get"); err != nil {
		return fmt.Errorf("'apt-get' not found in PATH: %w", err)
	}
	if _, err := lookPath("dpkg-deb"); err != nil {
		return fmt.Errorf("'dpkg-deb' not found in PATH: %w", err)
	}

	if err := ensureWritableRuntimeDir(paths.RuntimeDir, euid, rep.Archs); err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "penguins-lab-debs-*")
	if err != nil {
		return fmt.Errorf("create temporary .deb directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	prepareAptTempDir(tmpDir, euid)

	aptUpdated := false
	for i, pkg := range pkgsToExtract {
		fmt.Fprintf(out, "==> [%d/%d] Downloading and extracting %s...\n", i+1, len(pkgsToExtract), pkg)

		before := listDebFiles(tmpDir)
		dlErr := runInDir(tmpDir, "apt-get", []string{"download", pkg}, in, out, errOut)
		if dlErr != nil && !aptUpdated && euid == 0 && !isMockCmd {
			fmt.Fprintln(out, "    Updating APT package lists (apt-get update) and retrying download...")
			aptUpdated = true
			if upErr := runCmd("apt-get", []string{"update"}, in, out, errOut); upErr == nil {
				dlErr = runInDir(tmpDir, "apt-get", []string{"download", pkg}, in, out, errOut)
			}
		}
		if dlErr != nil {
			return fmt.Errorf("apt-get download %s failed: %w", pkg, dlErr)
		}

		debPath, found := findDownloadedDeb(tmpDir, pkg, before)
		if !found {
			if !isMockCmd {
				return fmt.Errorf("no .deb file produced by 'apt-get download %s' in %s", pkg, tmpDir)
			}
			debPath = filepath.Join(tmpDir, pkg+".deb")
		}

		if err := runCmd("dpkg-deb", []string{"-x", debPath, paths.RuntimeDir}, in, out, errOut); err != nil {
			return fmt.Errorf("dpkg-deb -x %s failed: %w", filepath.Base(debPath), err)
		}

		if err := markRuntimePackageExtracted(paths.RuntimeDir, pkg, debPath); err != nil {
			return fmt.Errorf("record extracted package %s: %w", pkg, err)
		}
	}

	if err := normalizeRuntimeTree(paths.RuntimeDir); err != nil {
		return fmt.Errorf("normalize runtime permissions %s: %w", paths.RuntimeDir, err)
	}

	for _, a := range rep.Archs {
		archCfg, err := config.LoadArch(paths, a)
		if err != nil {
			return err
		}
		rt, ok := vm.ResolveRuntime(paths, archCfg)
		if !ok {
			if isMockCmd {
				continue
			}
			return fmt.Errorf("isolated runtime verification failed for '%s' in %s (missing %s binary or UEFI firmware)",
				archCfg.Name, paths.RuntimeDir, archCfg.QemuBin)
		}
		fmt.Fprintf(out, "  [OK] Runtime '%s' ready (%s): %s\n", archCfg.Name, rt.Source, rt.QemuBinPath)
	}

	fmt.Fprintf(out, "==> Isolated runtime updated successfully in %s.\n", paths.RuntimeDir)
	return nil
}

func ensureWritableRuntimeDir(runtimeDir string, euid int, archs []string) error {
	suggestedCmd := "sudo lab setup"
	if len(archs) > 0 {
		suggestedCmd += " " + strings.Join(archs, " ")
	}
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		if os.IsPermission(err) && euid != 0 {
			return fmt.Errorf("insufficient permissions to create %s (euid=%d): run '%s'", runtimeDir, euid, suggestedCmd)
		}
		return fmt.Errorf("create runtime directory %s: %w", runtimeDir, err)
	}
	probe, err := os.CreateTemp(runtimeDir, ".lab-runtime-probe-*")
	if err != nil {
		if os.IsPermission(err) && euid != 0 {
			return fmt.Errorf("insufficient permissions to write to %s (euid=%d): run '%s'", runtimeDir, euid, suggestedCmd)
		}
		return fmt.Errorf("runtime directory %s is not writable: %w", runtimeDir, err)
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return nil
}

func prepareAptTempDir(tmpDir string, euid int) {
	_ = os.Chmod(tmpDir, 0o755)
	if euid == 0 {
		if aptUser, err := user.Lookup("_apt"); err == nil && aptUser != nil {
			uid, uErr := strconv.Atoi(aptUser.Uid)
			gid, gErr := strconv.Atoi(aptUser.Gid)
			if uErr == nil && gErr == nil && uid > 0 {
				_ = os.Chown(tmpDir, uid, gid)
			}
		}
	}
}

func listDebFiles(dir string) map[string]bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	res := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".deb") {
			res[e.Name()] = true
		}
	}
	return res
}

func findDownloadedDeb(dir, pkg string, before map[string]bool) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	prefix := cleanPkgToken(pkg) + "_"

	// 1. Prefer the newly downloaded .deb file just created by apt-get download <pkg>.
	var newMatches []string
	var anyNew []string
	var existingMatches []string

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".deb") {
			continue
		}
		isNew := !before[name]
		matchesPrefix := strings.HasPrefix(name, prefix) || name == cleanPkgToken(pkg)+".deb"
		switch {
		case isNew && matchesPrefix:
			newMatches = append(newMatches, name)
		case isNew:
			anyNew = append(anyNew, name)
		case matchesPrefix:
			existingMatches = append(existingMatches, name)
		}
	}

	sort.Strings(newMatches)
	if len(newMatches) > 0 {
		return filepath.Join(dir, newMatches[len(newMatches)-1]), true
	}
	sort.Strings(anyNew)
	if len(anyNew) > 0 {
		return filepath.Join(dir, anyNew[len(anyNew)-1]), true
	}
	sort.Strings(existingMatches)
	if len(existingMatches) > 0 {
		return filepath.Join(dir, existingMatches[len(existingMatches)-1]), true
	}
	return "", false
}

// resolveProxmoxDebClosure expands missing packages with recommended ROM packages (ipxe-qemu, seabios)
// and the transitive closure of Debian dependencies (Depends/PreDepends) not yet installed on the host
// nor extracted into the isolated runtime.
func resolveProxmoxDebClosure(seeds []string, isSatisfied func(string) bool) ([]string, error) {
	initial := append([]string(nil), seeds...)
	for _, romPkg := range proxmoxRecommendedROMPackages {
		if !isSatisfied(romPkg) && aptPackageAvailable(romPkg) {
			initial = append(initial, romPkg)
		}
	}
	return expandMissingDepsBFS(initial, isSatisfied, queryAptCacheDepends)
}

func aptPackageAvailable(pkg string) bool {
	out, err := exec.Command("apt-cache", "show", pkg).Output()
	return err == nil && strings.Contains(string(out), "Package:")
}

func queryAptCacheDepends(pkgs []string) (string, error) {
	args := []string{
		"depends",
		"--no-recommends",
		"--no-suggests",
		"--no-conflicts",
		"--no-breaks",
		"--no-replaces",
		"--no-enhances",
	}
	args = append(args, pkgs...)
	cmd := exec.Command("apt-cache", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func expandMissingDepsBFS(
	seeds []string,
	isSatisfied func(string) bool,
	fetchDepends func(pkgs []string) (string, error),
) ([]string, error) {
	var ordered []string
	selected := make(map[string]bool)
	var frontier []string

	addPkg := func(raw string) {
		p := cleanPkgToken(raw)
		if p == "" || neverExtractProxmoxPkgs[p] || selected[p] || isSatisfied(p) {
			return
		}
		selected[p] = true
		ordered = append(ordered, p)
		frontier = append(frontier, p)
	}

	for _, s := range seeds {
		addPkg(s)
	}

	const maxDepth = 10
	for depth := 0; depth < maxDepth && len(frontier) > 0; depth++ {
		batch := frontier
		frontier = nil

		rawOut, err := fetchDepends(batch)
		if err != nil {
			return ordered, err
		}
		orGroups := parseAptCacheDepends(rawOut)
		for _, group := range orGroups {
			groupSatisfied := false
			for _, alt := range group {
				clean := cleanPkgToken(alt)
				if clean != "" && (selected[clean] || isSatisfied(clean)) {
					groupSatisfied = true
					break
				}
			}
			if groupSatisfied {
				continue
			}
			for _, alt := range group {
				clean := cleanPkgToken(alt)
				if clean != "" && !neverExtractProxmoxPkgs[clean] {
					addPkg(clean)
					break
				}
			}
		}
	}

	return ordered, nil
}

// parseAptCacheDepends parses `LC_ALL=C apt-cache depends` output into OR alternative groups
// (1 element for simple Depends, or N elements for `|Depends:` and `<virtual>` packages followed
// by 4-space indented providers).
func parseAptCacheDepends(raw string) [][]string {
	var groups [][]string
	var current []string
	expectingProviders := false
	groupOpen := false

	flush := func() {
		if len(current) > 0 {
			groups = append(groups, append([]string(nil), current...))
		}
		current = nil
		expectingProviders = false
		groupOpen = false
	}

	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			flush()
			continue
		}
		if strings.HasPrefix(line, "    ") && expectingProviders {
			prov := cleanPkgToken(strings.TrimSpace(line))
			if prov != "" && !strings.HasPrefix(prov, "<") {
				current = append(current, prov)
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		hasPipe := strings.HasPrefix(trimmed, "|")
		if hasPipe {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "|"))
		}

		if !groupOpen {
			flush()
		}

		var depRaw string
		if after, ok := strings.CutPrefix(trimmed, "Depends:"); ok {
			depRaw = strings.TrimSpace(after)
		} else if after, ok := strings.CutPrefix(trimmed, "PreDepends:"); ok {
			depRaw = strings.TrimSpace(after)
		} else {
			expectingProviders = false
			groupOpen = false
			continue
		}

		if strings.HasPrefix(depRaw, "<") {
			expectingProviders = true
		} else {
			expectingProviders = false
			if dep := cleanPkgToken(depRaw); dep != "" {
				current = append(current, dep)
			}
		}
		groupOpen = hasPipe
	}
	flush()
	return groups
}

func cleanPkgToken(raw string) string {
	tok := strings.TrimSpace(raw)
	if tok == "" || strings.HasPrefix(tok, "<") {
		return ""
	}
	if idx := strings.IndexAny(tok, " \t("); idx > 0 {
		tok = tok[:idx]
	}
	if base, qual, ok := strings.Cut(tok, ":"); ok {
		if qual == "any" || qual == "native" || qual == "" {
			tok = base
		}
	}
	return tok
}

func deduplicatePackages(pkgs []string) []string {
	var out []string
	seen := make(map[string]bool, len(pkgs))
	for _, p := range pkgs {
		clean := cleanPkgToken(p)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

// normalizeRuntimeTree ensures all directories, binaries, shared libraries, and firmware
// extracted into the isolated runtime are readable/executable by non-root users (e.g. SUDO_USER),
// and converts internal absolute symlinks (/usr/..., /lib/...) into runtime-relative symlinks.
func normalizeRuntimeTree(runtimeDir string) error {
	cleanRoot := filepath.Clean(runtimeDir)
	if err := os.Chmod(cleanRoot, 0o755); err != nil {
		return err
	}
	parent := filepath.Dir(cleanRoot)
	if filepath.Base(parent) == "penguins-lab" {
		_ = os.Chmod(parent, 0o755)
	}

	return filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		rel, relErr := filepath.Rel(cleanRoot, p)
		if relErr != nil {
			rel = ""
		}
		relSlash := filepath.ToSlash(rel)

		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil || !filepath.IsAbs(target) {
				return nil
			}
			inRuntime := filepath.Join(cleanRoot, strings.TrimPrefix(target, "/"))
			if _, stErr := os.Lstat(inRuntime); stErr == nil {
				if relTarget, rErr := filepath.Rel(filepath.Dir(p), inRuntime); rErr == nil {
					_ = os.Remove(p)
					_ = os.Symlink(relTarget, p)
				}
			}
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		if d.IsDir() {
			want := info.Mode().Perm() | 0o755
			if info.Mode().Perm() != want {
				return os.Chmod(p, want)
			}
			return nil
		}

		if !info.Mode().IsRegular() {
			return nil
		}

		perm := info.Mode().Perm()
		var want os.FileMode
		if shouldBeRuntimeExecutable(relSlash, perm) {
			want = (perm | 0o755) & 0o775
		} else {
			want = (perm | 0o644) & 0o664
		}
		if perm != want {
			return os.Chmod(p, want)
		}
		return nil
	})
}

func shouldBeRuntimeExecutable(relSlash string, currentPerm os.FileMode) bool {
	if currentPerm&0o111 != 0 {
		return true
	}
	for _, prefix := range []string{"bin/", "usr/bin/", "sbin/", "usr/sbin/", "usr/libexec/"} {
		if strings.HasPrefix(relSlash, prefix) {
			return true
		}
	}
	base := filepath.Base(relSlash)
	return strings.HasSuffix(base, ".so") || strings.Contains(base, ".so.")
}

func printReport(rep Report, out io.Writer) {
	osName := rep.OSPrettyName
	if osName == "" {
		osName = "Linux"
	}
	fmt.Fprintf(out, "==> Penguins Lab Setup — %s (%s host)\n", osName, rep.HostArch)
	fmt.Fprintf(out, "==> Checked architectures: %s\n\n", strings.Join(rep.Archs, ", "))

	fmt.Fprintln(out, "[Debian Packages]")
	for _, p := range rep.Packages {
		tag := "[OK]"
		if !p.Installed {
			tag = "[MISSING]"
		}
		desc := p.Description
		if p.InIsolatedRuntime {
			desc += " [isolated runtime]"
		}
		fmt.Fprintf(out, "  %-10s %-26s (%-10s) %s\n", tag, p.Name, p.Scope, desc)
	}

	fmt.Fprintln(out, "\n[KVM Hardware Acceleration]")
	switch {
	case !rep.KVM.Exists:
		fmt.Fprintf(out, "  [WARN]     %s not found (TCG fallback active)\n", rep.KVM.DevicePath)
	case rep.KVM.ReadWrite:
		fmt.Fprintf(out, "  [OK]       %s accessible R/W (KVM active for '%s' guests, TCG for other architectures)\n",
			rep.KVM.DevicePath, rep.HostArch)
	default:
		fmt.Fprintf(out, "  [MISSING]  %s present but not R/W accessible for '%s' (run: sudo usermod -aG kvm %s)\n",
			rep.KVM.DevicePath, rep.KVM.TargetUser, rep.KVM.TargetUser)
	}
}

func resolveTargetArchs(paths config.Paths, requested []string, hostArch string) ([]string, error) {
	if len(requested) == 0 {
		return config.ListArchs(paths)
	}
	var res []string
	seen := make(map[string]bool)
	for _, raw := range requested {
		tok := strings.ToLower(strings.TrimSpace(raw))
		switch tok {
		case "all":
			return config.ListArchs(paths)
		case "host", "native":
			tok = hostArch
		}
		cfg, err := config.LoadArch(paths, tok)
		if err != nil {
			return nil, err
		}
		if !seen[cfg.Name] {
			seen[cfg.Name] = true
			res = append(res, cfg.Name)
		}
	}
	return res, nil
}

func parseOSRelease(path string) (pretty string, isDebian bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var id, idLike string
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "PRETTY_NAME":
			pretty = v
		case "ID":
			id = strings.ToLower(v)
		case "ID_LIKE":
			idLike = strings.ToLower(v)
		}
	}
	isDebian = id == "debian" || id == "ubuntu" || strings.Contains(idLike, "debian")
	return pretty, isDebian
}

func inspectKVM(kvmPath string) KVMStatus {
	st := KVMStatus{DevicePath: kvmPath}
	if _, err := os.Stat(kvmPath); err == nil {
		st.Exists = true
	}
	targetName := strings.TrimSpace(os.Getenv("SUDO_USER"))
	var u *user.User
	if targetName != "" {
		u, _ = user.Lookup(targetName)
	}
	if u == nil {
		u, _ = user.Current()
	}
	if u != nil {
		st.TargetUser = u.Username
	}
	if grp, err := user.LookupGroup("kvm"); err == nil && grp != nil {
		st.GroupExists = true
		if u != nil {
			if gids, err := u.GroupIds(); err == nil && slices.Contains(gids, grp.Gid) {
				st.InKVMGroup = true
			}
		}
	}
	if st.Exists {
		if os.Geteuid() == 0 && targetName != "" && targetName != "root" {
			st.ReadWrite = st.InKVMGroup
		} else {
			st.ReadWrite = vm.IsDeviceReadWrite(kvmPath)
		}
	}
	return st
}

func formatAptPreview(missing []string, euid int, lookPath func(string) (string, error)) string {
	pkgs := strings.Join(missing, " ")
	if euid == 0 {
		return fmt.Sprintf("apt-get update && apt-get install -y %s", pkgs)
	}
	if _, err := lookPath("sudo"); err == nil {
		return fmt.Sprintf("sudo apt-get update && sudo apt-get install -y %s", pkgs)
	}
	return fmt.Sprintf("su -c \"apt-get update && apt-get install -y %s\"", pkgs)
}

func runAptInstall(
	missing []string,
	euid int,
	lookPath func(string) (string, error),
	runCmd func(name string, args []string, in io.Reader, out, errOut io.Writer) error,
	in io.Reader,
	out, errOut io.Writer,
) error {
	if _, err := lookPath("apt-get"); err != nil {
		return fmt.Errorf("'apt-get' not found in PATH: %w", err)
	}
	bin := "apt-get"
	var prefix []string
	if euid != 0 {
		if _, err := lookPath("sudo"); err != nil {
			return fmt.Errorf("root privileges required and 'sudo' is unavailable")
		}
		bin = "sudo"
		prefix = []string{"apt-get"}
	}

	updateArgs := append(append([]string{}, prefix...), "update")
	if err := runCmd(bin, updateArgs, in, out, errOut); err != nil {
		return fmt.Errorf("apt-get update failed: %w", err)
	}

	installArgs := append(append([]string{}, prefix...), "install", "-y")
	installArgs = append(installArgs, missing...)
	if err := runCmd(bin, installArgs, in, out, errOut); err != nil {
		return fmt.Errorf("apt-get install failed: %w", err)
	}
	return nil
}

func defaultRunCmd(name string, args []string, in io.Reader, out, errOut io.Writer) error {
	return defaultRunCmdInDir("", name, args, in, out, errOut)
}

func defaultRunCmdInDir(dir, name string, args []string, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut
	if slices.Contains(args, "install") && os.Geteuid() == 0 {
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	}
	return cmd.Run()
}

func wrapRunCmdInDir(
	runCmd func(name string, args []string, in io.Reader, out, errOut io.Writer) error,
) func(dir, name string, args []string, in io.Reader, out, errOut io.Writer) error {
	return func(dir, name string, args []string, in io.Reader, out, errOut io.Writer) error {
		if dir != "" {
			if prev, err := os.Getwd(); err == nil {
				if chErr := os.Chdir(dir); chErr == nil {
					defer func() { _ = os.Chdir(prev) }()
				}
			}
		}
		return runCmd(name, args, in, out, errOut)
	}
}
