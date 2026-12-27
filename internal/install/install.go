package install

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/setup"
	"github.com/pieroproietti/penguins-lab/internal/vm"
	"github.com/pieroproietti/penguins-lab/internal/web"
)

const (
	DefaultInstallPrefix  = "/usr/local/bin"
	FallbackInstallPrefix = "/usr/bin"
	BinaryName            = "lab"
	DefaultStaticDir      = config.DefaultSystemStaticDir
	DefaultStateDir       = config.DefaultSystemDataDir
	DefaultProxmoxISODir  = config.DefaultProxmoxISODir
)

// ErrAborted indica che l'utente ha annullato la conferma interattiva (es. --purge senza --yes).
var ErrAborted = errors.New("operazione annullata")

// RealUser rappresenta l'utente reale non-root dietro una sessione elevata (es. SUDO_USER).
type RealUser struct {
	Username string
	HomeDir  string
	UID      int
	GID      int
}

// PayloadSummary riassume il contenuto del payload embeddato in lab-setup-<arch>.
type PayloadSummary struct {
	LabSize            int64
	ArchFiles          int
	HasEmbeddedRuntime bool
}

// InstallOptions configura l'installazione FHS eseguita da `lab-setup-<arch>`.
type InstallOptions struct {
	PayloadFS       fs.FS
	LocalRuntimeDir string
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

// UninstallOptions configura la disinstallazione FHS condivisa tra `lab uninstall` e `lab-setup-<arch> uninstall`.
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

// ResolvePrefixFlag valida --prefix e --usr-bin insieme, restituendo il percorso normalizzato
// e un booleano che indica se il prefisso è stato scelto esplicitamente dall'utente.
func ResolvePrefixFlag(rawPrefix string, prefixExplicit bool, usrBin bool, fallbackPrefix string) (string, bool, error) {
	targetPrefix := strings.TrimSpace(rawPrefix)
	if usrBin {
		if prefixExplicit && filepath.Clean(targetPrefix) != filepath.Clean(fallbackPrefix) {
			return "", false, errors.New("impossibile usare --prefix e --usr-bin insieme con valori discordanti")
		}
		targetPrefix = fallbackPrefix
		prefixExplicit = true
	}
	if targetPrefix == "" {
		return "", false, errors.New("--prefix non può essere vuoto")
	}
	return filepath.Clean(targetPrefix), prefixExplicit, nil
}

// ValidatePayload verifica che il payload embeddato contenga `payload/lab` e `payload/archs/<arch>/arch.yaml`.
func ValidatePayload(payloadFS fs.FS) (PayloadSummary, error) {
	if payloadFS == nil {
		return PayloadSummary{}, errors.New("payload embeddato non inizializzato")
	}

	labInfo, err := fs.Stat(payloadFS, "payload/"+BinaryName)
	if err != nil {
		return PayloadSummary{}, fmt.Errorf("payload incompleto: binario embeddato %q mancante (compila tramite 'make setup' o 'make setup-all')", BinaryName)
	}
	if labInfo.IsDir() || labInfo.Size() == 0 {
		return PayloadSummary{}, fmt.Errorf("payload non valido: binario embeddato %q vuoto", BinaryName)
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
		return PayloadSummary{}, errors.New("payload incompleto: nessun profilo 'archs/<arch>/arch.yaml' embeddato (compila tramite 'make setup' o 'make setup-all')")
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

// ResolveRealUser individua l'utente reale non-root quando il processo gira sotto sudo/doas/pkexec.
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

// Install installa il binario `lab`, gli asset statici in `/usr/lib/penguins-lab/`,
// prepara `/var/lib/penguins-lab/{vms,run}` con permessi coerenti per `SUDO_USER`
// e verifica `/var/lib/vz/template/iso/` (o crea il fallback `/var/lib/penguins-lab/iso`).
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
		fmt.Fprintf(out, "==> Directory %s non scrivibile: fallback automatico su %s\n", opts.TargetPrefix, resolvedPrefix)
	}

	fmt.Fprintf(out, "==> Installazione penguins-lab %s (%s/%s) in %s...\n", appVer, goos, goarch, resolvedPrefix)

	destBin := filepath.Join(resolvedPrefix, BinaryName)
	if err := installBinaryAtomic(opts.PayloadFS, "payload/"+BinaryName, destBin); err != nil {
		return fmt.Errorf("installazione %s fallita: %w", destBin, err)
	}
	fmt.Fprintf(out, "  [OK] %s (%.2f MiB)\n", destBin, float64(summary.LabSize)/(1024*1024))

	if err := cleanupDuplicateStandardPrefix(resolvedPrefix, opts.TargetPrefix, opts.FallbackPrefix, opts.PrefixExplicit, out); err != nil {
		return err
	}

	staticDir := rootJoined(rootDir, DefaultStaticDir)
	archsDest := filepath.Join(staticDir, "archs")
	if err := copyEmbeddedTree(opts.PayloadFS, "payload/archs", archsDest, false); err != nil {
		return fmt.Errorf("installazione profili archs in %s: %w", archsDest, err)
	}
	fmt.Fprintf(out, "  [OK] %s (%d architetture)\n", archsDest, summary.ArchFiles)

	runtimeDest := filepath.Join(staticDir, "runtime")
	switch {
	case summary.HasEmbeddedRuntime:
		if err := copyEmbeddedTree(opts.PayloadFS, "payload/runtime", runtimeDest, true); err != nil {
			return fmt.Errorf("installazione runtime embeddato in %s: %w", runtimeDest, err)
		}
		fmt.Fprintf(out, "  [OK] %s (runtime QEMU/UEFI embeddato)\n", runtimeDest)
	case isNonEmptyLocalDir(opts.LocalRuntimeDir):
		if err := copyLocalTree(opts.LocalRuntimeDir, runtimeDest); err != nil {
			return fmt.Errorf("installazione runtime locale da %s a %s: %w", opts.LocalRuntimeDir, runtimeDest, err)
		}
		fmt.Fprintf(out, "  [OK] %s (copiato da %s)\n", runtimeDest, opts.LocalRuntimeDir)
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

	stateDir := rootJoined(rootDir, DefaultStateDir)
	for _, dir := range []string{
		stateDir,
		filepath.Join(stateDir, "vms"),
		filepath.Join(stateDir, "run"),
	} {
		if err := ensureStateDir(dir, stateMode, chownUID, chownGID, chownFn); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "  [OK] %s/{vms,run} (permessi predisposti per %s)\n", stateDir, ownerLabel)

	pveISODir := rootJoined(rootDir, DefaultProxmoxISODir)
	if isReadableDir(pveISODir) {
		fmt.Fprintf(out, "  [OK] Directory ISO rilevata: %s\n", pveISODir)
	} else {
		fallbackISO := filepath.Join(stateDir, "iso")
		if err := ensureStateDir(fallbackISO, stateMode, chownUID, chownGID, chownFn); err != nil {
			return err
		}
		fmt.Fprintf(out, "  [OK] %s non presente: creata directory ISO fallback %s\n", pveISODir, fallbackISO)
	}

	prereqWarn := false
	switch {
	case opts.NoPrerequisites:
		fmt.Fprintln(out, "==> Controllo prerequisiti host saltato (--no-prerequisites).")
	case rootDir != "/":
		fmt.Fprintf(out, "==> Controllo prerequisiti host saltato (--root %s).\n", rootDir)
	case goarch != hostArch:
		fmt.Fprintf(out, "==> Controllo prerequisiti host saltato (architettura target %s su host %s).\n", goarch, hostArch)
	case opts.RunInteractive != nil:
		setupArgs := []string{"setup"}
		if opts.AssumeYes {
			setupArgs = append(setupArgs, "-y")
		}
		fmt.Fprintf(out, "==> Verifica prerequisiti host (%s %s)...\n", destBin, strings.Join(setupArgs, " "))
		if runErr := opts.RunInteractive(opts.Stdin, out, errOut, destBin, setupArgs...); runErr != nil {
			prereqWarn = true
			fmt.Fprintf(errOut, "  [WARN] Verifica/installazione prerequisiti non completata: %v\n", runErr)
			fmt.Fprintf(errOut, "         Puoi eseguire '%s setup' in seguito per verificare i pacchetti host.\n", destBin)
		}
	}

	if rootDir == "/" && !isDirInPath(resolvedPrefix, getenv("PATH")) && opts.FallbackPrefix != "" && filepath.Clean(resolvedPrefix) != filepath.Clean(opts.FallbackPrefix) {
		fmt.Fprintf(out, "Nota: %s non figura nel PATH corrente (es. sudo secure_path). Se necessario usa --usr-bin o aggiungi %s al PATH.\n",
			resolvedPrefix, resolvedPrefix)
	}

	if prereqWarn {
		fmt.Fprintln(out, "==> Installazione completata (con avviso sui prerequisiti host).")
	} else {
		fmt.Fprintln(out, "==> Installazione completata con successo!")
	}
	return nil
}

// Uninstall esegue la disinstallazione di `penguins-lab` (logica identica per `lab uninstall` e `lab-setup-<arch> uninstall`).
// Senza --purge conserva `/var/lib/penguins-lab/` e `/var/lib/vz/template/iso/`.
// Con --purge rimuove anche `/var/lib/penguins-lab/` e `~/.local/share/penguins-lab/`,
// chiedendo conferma esplicita (a meno che --yes sia attivo) e senza mai toccare `/var/lib/vz/template/iso/`.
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
		fmt.Fprintf(out, "ATTENZIONE: --purge eliminerà definitivamente tutte le VM, i dischi .qcow2 e i dati in %s e ~/.local/share/penguins-lab (conservando %s).\n",
			stateDir, pveISODir)
		fmt.Fprint(out, "Continuare con la rimozione completa? [y/N] ")
		if !setup.Confirm(in) {
			fmt.Fprintln(out, "==> Operazione annullata.")
			return ErrAborted
		}
	}

	if opts.Purge {
		fmt.Fprintf(out, "==> Purge di penguins-lab da %s...\n", targetPrefix)
	} else {
		fmt.Fprintf(out, "==> Disinstallazione di penguins-lab da %s...\n", targetPrefix)
	}

	// 1. Arresta eventuali demoni Web UI attivi (e, in caso di --purge, eventuali VM attive prima di rimuovere archs/).
	allDataDirs := append([]string{stateDir}, userDataDirs...)
	for _, d := range allDataDirs {
		p := config.Paths{
			LabDir:     d,
			ArchsDir:   filepath.Join(staticDir, "archs"),
			ISODir:     pveISODir,
			RuntimeDir: filepath.Join(staticDir, "runtime"),
			VMsDir:     filepath.Join(d, "vms"),
			RunDir:     filepath.Join(d, "run"),
		}
		if _, err := os.Lstat(web.PIDFilePath(p)); err == nil {
			_ = web.StopDaemon(p, 3*time.Second, out)
		}
		if opts.Purge {
			stopActiveVMsForPurge(p, out)
		}
	}

	// 2. Rimuove il binario `lab` dal prefisso target (ed eventuale fallback standard se --prefix non era esplicito).
	binPath := filepath.Join(targetPrefix, BinaryName)
	removed, err := RemoveFileIfExists(binPath)
	if err != nil {
		return fmt.Errorf("rimozione %s fallita: %w", binPath, err)
	}
	if removed {
		fmt.Fprintf(out, "  [REMOVED] %s\n", binPath)
	} else {
		fmt.Fprintf(out, "  [ABSENT] %s\n", binPath)
	}

	if !opts.PrefixExplicit && opts.FallbackPrefix != "" && targetPrefix != filepath.Clean(opts.FallbackPrefix) {
		altBin := filepath.Join(filepath.Clean(opts.FallbackPrefix), BinaryName)
		altRemoved, altErr := RemoveFileIfExists(altBin)
		if altErr != nil {
			return fmt.Errorf("rimozione %s fallita: %w", altBin, altErr)
		}
		if altRemoved {
			fmt.Fprintf(out, "  [REMOVED] %s\n", altBin)
		}
	}

	// 3. Rimuove gli asset statici `/usr/lib/penguins-lab/`.
	staticRemoved, err := removePenguinsLabDir(staticDir, pveISODir)
	if err != nil {
		return fmt.Errorf("rimozione %s fallita: %w", staticDir, err)
	}
	if staticRemoved {
		fmt.Fprintf(out, "  [REMOVED] %s\n", staticDir)
	} else {
		fmt.Fprintf(out, "  [ABSENT] %s\n", staticDir)
	}

	// 4. Gestione directory dati (`/var/lib/penguins-lab/` e `~/.local/share/penguins-lab/`) con guardia assoluta su `/var/lib/vz/template/iso/`.
	if !opts.Purge {
		if pathExistsLstat(stateDir) {
			fmt.Fprintf(out, "  [KEPT] %s (passa --purge per rimuovere anche VM, dischi .qcow2 e dati)\n", stateDir)
		}
		for _, uDir := range userDataDirs {
			if pathExistsLstat(uDir) {
				fmt.Fprintf(out, "  [KEPT] %s (passa --purge per rimuovere anche i dati utente)\n", uDir)
			}
		}
		if pathExistsLstat(pveISODir) {
			fmt.Fprintf(out, "  [KEPT] %s\n", pveISODir)
		}
		fmt.Fprintln(out, "==> Disinstallazione completata.")
		return nil
	}

	statePurged, err := removePenguinsLabDir(stateDir, pveISODir)
	if err != nil {
		return fmt.Errorf("purge %s fallito: %w", stateDir, err)
	}
	if statePurged {
		fmt.Fprintf(out, "  [PURGED] %s\n", stateDir)
	} else {
		fmt.Fprintf(out, "  [ABSENT] %s\n", stateDir)
	}

	for _, uDir := range userDataDirs {
		uPurged, uErr := removePenguinsLabDir(uDir, pveISODir)
		if uErr != nil {
			return fmt.Errorf("purge %s fallito: %w", uDir, uErr)
		}
		if uPurged {
			fmt.Fprintf(out, "  [PURGED] %s\n", uDir)
		}
	}

	if pathExistsLstat(pveISODir) {
		fmt.Fprintf(out, "  [KEPT] %s (ISO condivise con Proxmox VE)\n", pveISODir)
	}

	fmt.Fprintln(out, "==> Purge completato.")
	return nil
}

// RemoveFileIfExists rimuove un singolo file (o symlink) se esiste.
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

func stopActiveVMsForPurge(paths config.Paths, out io.Writer) {
	if !isReadableDir(paths.VMsDir) || !isReadableDir(paths.ArchsDir) {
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
		return false, fmt.Errorf("rifiuto di rimuovere percorso inatteso %s", cleanDir)
	}
	if isProtectedISOPath(cleanDir, protectedISODir) {
		return false, fmt.Errorf("rifiuto di toccare directory ISO protetta %s", protectedISODir)
	}

	info, err := os.Lstat(cleanDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	// Se è un symlink, rimuove solo il link simbolico senza mai attraversarlo.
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
		return fmt.Errorf("creazione directory %s: %w", dir, err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		return fmt.Errorf("impostazione permessi su %s: %w", dir, err)
	}
	if uid >= 0 && gid >= 0 && chownFn != nil {
		if err := chownFn(dir, uid, gid); err != nil {
			return fmt.Errorf("impostazione proprietario su %s: %w", dir, err)
		}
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
			return fmt.Errorf("rimozione duplicato %s: %w", dupPath, err)
		}
		if removed {
			fmt.Fprintf(out, "  [CLEANUP] Rimosso duplicato %s\n", dupPath)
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
		return "", false, fmt.Errorf("directory di destinazione %s non utilizzabile: %w", targetPrefix, err)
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
	if strings.HasPrefix(relSlash, "bin/") {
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

func copyLocalTree(srcRoot, dstRoot string) error {
	cleanSrc := filepath.Clean(srcRoot)
	return filepath.WalkDir(cleanSrc, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(cleanSrc, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstRoot, 0o755)
		}
		if filepath.Base(p) == ".gitkeep" {
			return nil
		}
		target := filepath.Join(dstRoot, rel)

		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(linkTarget, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		return copyDiskFileAtomic(p, target, mode)
	})
}

func copyDiskFileAtomic(srcPath, destPath string, mode os.FileMode) (retErr error) {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".lab-copy-*")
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

func isNonEmptyLocalDir(dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return false
	}
	entries, err := os.ReadDir(trimmed)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() != ".gitkeep" {
			return true
		}
	}
	return false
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
