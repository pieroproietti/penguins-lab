package vm

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// DefaultKVMDevice è il device Linux standard per l'accelerazione hardware KVM.
const DefaultKVMDevice = "/dev/kvm"

// ConnectMode identifica la modalità di connessione a una VM.
type ConnectMode string

const (
	ConnectViewer ConnectMode = "viewer"
	ConnectSSH    ConnectMode = "ssh"
)

// State rappresenta lo stato runtime di una VM attiva in run/<vmid>.yaml.
type State struct {
	VMID      int       `yaml:"vmid"`
	Arch      string    `yaml:"arch"`
	Profile   string    `yaml:"profile"`
	PID       int       `yaml:"pid"`
	SSHPort   int       `yaml:"ssh_port"`
	SpicePort int       `yaml:"spice_port"`
	Accel     string    `yaml:"accel"`
	ISO       string    `yaml:"iso,omitempty"`
	Daemon    bool      `yaml:"daemon"`
	QMPSocket string    `yaml:"qmp_socket"`
	LogFile   string    `yaml:"log_file"`
	StartedAt time.Time `yaml:"started_at"`
}

// ResolvedRuntime descrive i percorsi QEMU/UEFI risolti (priorità /usr/lib/penguins-lab/runtime -> sistema Debian).
type ResolvedRuntime struct {
	Source       string   // "local" (runtime isolato) oppure "system" (/usr)
	QemuBinPath  string
	ShareDir     string
	ShareDirs    []string
	LibDir       string
	ModuleDir    string
	UEFICodePath string
	UEFIVarsPath string
}

// VMStatus espone lo stato completo di una VM sia per `lab list` sia per `GET /api/vms`.
type VMStatus struct {
	VMID          int    `json:"vmid"`
	VMIDFormatted string `json:"vmid_formatted"`
	Name          string `json:"name"`
	Arch          string `json:"arch"`
	Profile       string `json:"profile"`
	Status        string `json:"status"`
	Running       bool   `json:"running"`
	QMPStatus     string `json:"qmp_status,omitempty"`
	PID           int    `json:"pid,omitempty"`
	Accel         string `json:"accel"`
	QemuBin       string `json:"qemu_bin"`
	Machine       string `json:"machine"`
	CPU           string `json:"cpu"`
	SMP           int    `json:"smp"`
	RAM           string `json:"ram"`
	DiskSize      string `json:"disk_size"`
	HasDisk       bool   `json:"has_disk"`
	DiskBytes     int64  `json:"disk_bytes"`
	HasNVRAM      bool   `json:"has_nvram"`
	CDROMBus      string `json:"cdrom_bus"`
	DisplayDevice string `json:"display_device"`
	DisplayRes    string `json:"display_res"`
	SSHBind       string `json:"ssh_bind"`
	SSHPort       int    `json:"ssh_port"`
	SSHUser       string `json:"ssh_user"`
	SpiceHost     string `json:"spice_host"`
	SpicePort     int    `json:"spice_port"`
	ISO           string `json:"iso,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
	RuntimeReady  bool   `json:"runtime_ready"`
	RuntimeSource string `json:"runtime_source,omitempty"`
	ConfigFile    string `json:"config_file,omitempty"`
	DiskFile      string `json:"disk_file,omitempty"`
	LogFile       string `json:"log_file"`
}

// ISOInfo descrive un file .iso disponibile nello storage ISO configurato.
type ISOInfo struct {
	Name      string `json:"name"`
	RelPath   string `json:"rel_path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
	ModTime   string `json:"mod_time"`
	ArchHint  string `json:"arch_hint,omitempty"`
}

// CreateOptions configura la creazione di una nuova VM.
type CreateOptions struct {
	Arch        string
	Profile     string
	VMID        int
	DiskSize    string
	RAM         string
	SMP         int
	ISO         string
	CallerPWD   string
	DiskCreator func(diskPath, size string, out io.Writer) error
}

// StartOptions configura l'avvio di una VM esistente.
type StartOptions struct {
	Instance    config.VMInstance
	ISOArg      string
	CallerPWD   string
	Foreground  bool
	RAMOverride string
	SMPOverride int
	HostArch    string
	KVMPath     string
}

// StopOptions configura l'arresto di una VM.
type StopOptions struct {
	Force   bool
	Timeout time.Duration
}

// ListOptions permette di sovrascrivere hostArch e kvmPath (es. nei test unitari o nel server Web).
type ListOptions struct {
	HostArch string
	KVMPath  string
}

// ConnectOptions configura `lab connect [ssh] <target>`.
type ConnectOptions struct {
	Mode     ConnectMode
	SSHUser  string
	LookPath func(string) (string, error)
	ExecFunc func(argv0 string, argv []string, envv []string) error
}

// IsDeviceReadWrite verifica se un device file (es. /dev/kvm) è accessibile in lettura e scrittura.
func IsDeviceReadWrite(devPath string) bool {
	if strings.TrimSpace(devPath) == "" {
		return false
	}
	f, err := os.OpenFile(devPath, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func isNativeHostArch(archCfg config.ArchConfig, hostArch string) bool {
	guestHost := archCfg.HostArch
	if guestHost == "" {
		guestHost = archCfg.Name
	}
	if guestHost == "" || strings.TrimSpace(hostArch) == "" {
		return false
	}
	return config.NormalizeArch(guestHost) == config.NormalizeArch(hostArch)
}

func canUseKVMWith(archCfg config.ArchConfig, hostArch, kvmPath string) bool {
	if !isNativeHostArch(archCfg, hostArch) {
		return false
	}
	return IsDeviceReadWrite(kvmPath)
}

// CanUseKVM verifica se la VM può usare l'accelerazione hardware KVM sull'host corrente.
func CanUseKVM(archCfg config.ArchConfig) bool {
	return canUseKVMWith(archCfg, runtime.GOARCH, DefaultKVMDevice)
}

// CanUseKVMOn verifica se archCfg può usare KVM rispetto a un hostArch e kvmPath espliciti.
func CanUseKVMOn(archCfg config.ArchConfig, hostArch, kvmPath string) bool {
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	if kvmPath == "" {
		kvmPath = DefaultKVMDevice
	}
	return canUseKVMWith(archCfg, hostArch, kvmPath)
}

// EffectiveSpec restituisce machine, cpu e stringa acceleratore ("KVM" o "TCG") effettivi.
func EffectiveSpec(archCfg config.ArchConfig, useKVM bool) (machine, cpu, accel string) {
	machine = archCfg.Machine
	cpu = archCfg.CPU
	accel = "TCG"
	if useKVM {
		if archCfg.KVMMachine != "" {
			machine = archCfg.KVMMachine
		}
		if archCfg.KVMCPU != "" {
			cpu = archCfg.KVMCPU
		} else {
			cpu = "host"
		}
		accel = "KVM"
	}
	return machine, cpu, accel
}

func effectiveInstanceSpec(archCfg config.ArchConfig, vmCfg config.VMConfig, useKVM bool) (machine, cpu, accel string) {
	machine, cpu, accel = EffectiveSpec(archCfg, useKVM)
	customCPU := strings.TrimSpace(vmCfg.CPU)
	if customCPU != "" &&
		customCPU != "host" &&
		customCPU != archCfg.CPU &&
		customCPU != config.DefaultPVECPU(archCfg.Name) {
		cpu = customCPU
	}
	return machine, cpu, accel
}

// ResolveRuntime risolve eseguibile QEMU, moduli SPICE e firmware UEFI con priorità al runtime isolato
// (/usr/lib/penguins-lab/runtime) e fallback trasparente sui pacchetti Debian di sistema.
func ResolveRuntime(paths config.Paths, archCfg config.ArchConfig) (ResolvedRuntime, bool) {
	if rt, ok := resolveIsolatedRuntime(paths, archCfg); ok {
		return rt, true
	}
	return resolveSystemRuntimeWith("/", exec.LookPath, archCfg)
}

func resolveIsolatedRuntime(paths config.Paths, archCfg config.ArchConfig) (ResolvedRuntime, bool) {
	binPath := filepath.Join(paths.RuntimeDir, "usr", "bin", archCfg.QemuBin)
	st, err := os.Stat(binPath)
	if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return ResolvedRuntime{}, false
	}

	for _, extra := range archCfg.SystemExtraFiles {
		inRT := filepath.Join(paths.RuntimeDir, extra)
		inSys := filepath.Join("/", extra)
		if !isRegularOrTargetFile(inRT) && !isRegularOrTargetFile(inSys) {
			return ResolvedRuntime{}, false
		}
	}

	codePath, ok := firstExistingCandidate(paths.RuntimeDir, archCfg.SystemUEFICode)
	if !ok {
		return ResolvedRuntime{}, false
	}

	varsPath, ok := firstExistingCandidate(paths.RuntimeDir, archCfg.SystemUEFIVars)
	if !ok {
		return ResolvedRuntime{}, false
	}

	modDir, modOK := findSpiceModuleDir(paths.RuntimeDir)
	if !modOK {
		if sysMod, sysOK := findSpiceModuleDir("/"); sysOK {
			modDir = sysMod
			modOK = true
		}
	}
	if !modOK {
		return ResolvedRuntime{}, false
	}

	shareDirs := collectRuntimeShareDirs(paths.RuntimeDir, archCfg)
	shareDir := filepath.Join(paths.RuntimeDir, "usr", "share", "qemu")
	if len(shareDirs) > 0 {
		shareDir = shareDirs[0]
	}

	libDir := RuntimeLibraryPath(paths.RuntimeDir)
	if libDir == "" {
		triplet := hostMultiarchTriplet(runtime.GOARCH)
		libDir = filepath.Join(paths.RuntimeDir, "usr", "lib", triplet) + ":" + filepath.Join(paths.RuntimeDir, "lib", triplet)
	}

	return ResolvedRuntime{
		Source:       "local",
		QemuBinPath:  binPath,
		ShareDir:     shareDir,
		ShareDirs:    shareDirs,
		LibDir:       libDir,
		ModuleDir:    modDir,
		UEFICodePath: codePath,
		UEFIVarsPath: varsPath,
	}, true
}

func hasSpiceModules(modDir string) bool {
	for _, mod := range []string{"ui-spice-core.so", "chardev-spice.so"} {
		if !isRegularOrTargetFile(filepath.Join(modDir, mod)) {
			return false
		}
	}
	return true
}

func findSpiceModuleDir(rootDir string) (string, bool) {
	triplet := hostMultiarchTriplet(runtime.GOARCH)
	candidates := []string{
		filepath.Join(rootDir, "usr", "lib", triplet, "qemu"),
		filepath.Join(rootDir, "lib", triplet, "qemu"),
		filepath.Join(rootDir, "usr", "lib", "qemu"),
		filepath.Join(rootDir, "lib", "qemu"),
	}
	if matches, err := filepath.Glob(filepath.Join(rootDir, "usr", "lib", "*", "qemu")); err == nil {
		sort.Strings(matches)
		candidates = append(candidates, matches...)
	}
	if matches, err := filepath.Glob(filepath.Join(rootDir, "lib", "*", "qemu")); err == nil {
		sort.Strings(matches)
		candidates = append(candidates, matches...)
	}
	seen := make(map[string]bool)
	for _, dir := range candidates {
		clean := filepath.Clean(dir)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if isExistingRuntimeDir(clean) && hasSpiceModules(clean) {
			return clean, true
		}
	}
	return "", false
}

func collectRuntimeShareDirs(runtimeDir string, archCfg config.ArchConfig) []string {
	candidates := []string{
		filepath.Join(runtimeDir, "usr", "share", "qemu"),
		filepath.Join(runtimeDir, "usr", "share", "seabios"),
		filepath.Join(runtimeDir, "usr", "lib", "ipxe", "qemu"),
		filepath.Join(runtimeDir, "usr", "share", "ipxe", "qemu"),
		filepath.Join(runtimeDir, "share", "qemu"),
	}
	for _, extra := range archCfg.SystemExtraFiles {
		extraDir := filepath.Dir(filepath.Join(runtimeDir, extra))
		candidates = append(candidates, extraDir)
	}
	var dirs []string
	seen := make(map[string]bool)
	for _, d := range candidates {
		clean := filepath.Clean(d)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if isExistingRuntimeDir(clean) {
			dirs = append(dirs, clean)
		}
	}
	return dirs
}

// RuntimeLibraryPath costruisce il valore di LD_LIBRARY_PATH per il runtime isolato
// (es. <runtime>/usr/lib/x86_64-linux-gnu:<runtime>/lib/x86_64-linux-gnu:...).
func RuntimeLibraryPath(runtimeDir string) string {
	triplet := hostMultiarchTriplet(runtime.GOARCH)
	candidates := []string{
		filepath.Join(runtimeDir, "usr", "lib", triplet),
		filepath.Join(runtimeDir, "lib", triplet),
	}
	for _, pattern := range []string{
		filepath.Join(runtimeDir, "usr", "lib", "*-linux-gnu*"),
		filepath.Join(runtimeDir, "lib", "*-linux-gnu*"),
	} {
		if matches, err := filepath.Glob(pattern); err == nil {
			sort.Strings(matches)
			candidates = append(candidates, matches...)
		}
	}
	candidates = append(candidates,
		filepath.Join(runtimeDir, "usr", "lib"),
		filepath.Join(runtimeDir, "lib"),
	)

	var dirs []string
	seen := make(map[string]bool)
	for _, d := range candidates {
		clean := filepath.Clean(d)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if isExistingRuntimeDir(clean) {
			dirs = append(dirs, clean)
		}
	}
	return strings.Join(dirs, ":")
}

// BuildRuntimeEnv prepara le variabili d'ambiente per eseguire QEMU o qemu-img dal runtime isolato,
// preponendo libPath a LD_LIBRARY_PATH e impostando QEMU_MODULE_DIR se specificato.
func BuildRuntimeEnv(baseEnv []string, libPath, moduleDir string) []string {
	out := make([]string, 0, len(baseEnv)+2)
	var prevLD string
	for _, kv := range baseEnv {
		switch {
		case strings.HasPrefix(kv, "LD_LIBRARY_PATH="):
			prevLD = strings.TrimPrefix(kv, "LD_LIBRARY_PATH=")
		case moduleDir != "" && strings.HasPrefix(kv, "QEMU_MODULE_DIR="):
			continue
		default:
			out = append(out, kv)
		}
	}
	ldVal := strings.TrimSpace(libPath)
	if prevLD != "" {
		if ldVal != "" {
			ldVal = ldVal + ":" + prevLD
		} else {
			ldVal = prevLD
		}
	}
	if ldVal != "" {
		out = append(out, "LD_LIBRARY_PATH="+ldVal)
	}
	if moduleDir != "" {
		out = append(out, "QEMU_MODULE_DIR="+moduleDir)
	}
	return out
}

func hostMultiarchTriplet(goarch string) string {
	switch config.NormalizeArch(goarch) {
	case "amd64":
		return "x86_64-linux-gnu"
	case "arm64":
		return "aarch64-linux-gnu"
	case "riscv64":
		return "riscv64-linux-gnu"
	case "loong64":
		return "loongarch64-linux-gnu"
	default:
		return goarch + "-linux-gnu"
	}
}

func isExistingRuntimeDir(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

func isRegularOrTargetFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func resolveSystemRuntimeWith(rootDir string, lookPath func(string) (string, error), archCfg config.ArchConfig) (ResolvedRuntime, bool) {
	binPath, err := lookPath(archCfg.QemuBin)
	if err != nil || binPath == "" {
		return ResolvedRuntime{}, false
	}
	if st, err := os.Stat(binPath); err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return ResolvedRuntime{}, false
	}

	for _, extra := range archCfg.SystemExtraFiles {
		p := filepath.Join(rootDir, extra)
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			return ResolvedRuntime{}, false
		}
	}

	codePath, ok := firstExistingCandidate(rootDir, archCfg.SystemUEFICode)
	if !ok {
		return ResolvedRuntime{}, false
	}
	varsPath, ok := firstExistingCandidate(rootDir, archCfg.SystemUEFIVars)
	if !ok {
		return ResolvedRuntime{}, false
	}

	return ResolvedRuntime{
		Source:       "system",
		QemuBinPath:  binPath,
		UEFICodePath: codePath,
		UEFIVarsPath: varsPath,
	}, true
}

func firstExistingCandidate(rootDir string, candidates []string) (string, bool) {
	for _, rel := range candidates {
		p := filepath.Join(rootDir, rel)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

func vmRunTag(vmid int) string {
	return config.FormatVMID(vmid)
}

func pidFilePath(paths config.Paths, vmid int) string {
	return filepath.Join(paths.RunDir, vmRunTag(vmid)+".pid")
}

func stateFilePath(paths config.Paths, vmid int) string {
	return filepath.Join(paths.RunDir, vmRunTag(vmid)+".yaml")
}

func qmpSocketPath(paths config.Paths, vmid int) string {
	return filepath.Join(paths.RunDir, vmRunTag(vmid)+".qmp.sock")
}

// LogFilePath restituisce il percorso del log seriale della VM (run/<vmid>.log).
func LogFilePath(paths config.Paths, vmid int) string {
	return filepath.Join(paths.RunDir, vmRunTag(vmid)+".log")
}

func cleanupRunFiles(paths config.Paths, vmid int) {
	_ = os.Remove(pidFilePath(paths, vmid))
	_ = os.Remove(stateFilePath(paths, vmid))
	_ = os.Remove(qmpSocketPath(paths, vmid))
}

func saveState(paths config.Paths, st State) error {
	if err := os.MkdirAll(paths.RunDir, 0o775); err != nil {
		return err
	}
	data, err := yaml.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(stateFilePath(paths, st.VMID), data, 0o664)
}

func loadState(paths config.Paths, vmid int) (State, error) {
	data, err := os.ReadFile(stateFilePath(paths, vmid))
	if err != nil {
		return State{}, err
	}
	var st State
	if err := yaml.Unmarshal(data, &st); err != nil {
		return State{}, err
	}
	return st, nil
}

// GetRunningState verifica se il processo QEMU per la VM è effettivamente vivo.
func GetRunningState(paths config.Paths, inst config.VMInstance, archCfg config.ArchConfig) (int, State, bool) {
	st, _ := loadState(paths, inst.VMID)

	if raw, err := os.ReadFile(pidFilePath(paths, inst.VMID)); err == nil {
		if pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && pid > 0 {
			if isQemuProcessAlive(pid, archCfg.QemuBin) {
				st.PID = pid
				return pid, st, true
			}
		}
		cleanupRunFiles(paths, inst.VMID)
	}

	if st.PID > 0 && isQemuProcessAlive(st.PID, archCfg.QemuBin) {
		return st.PID, st, true
	}

	return 0, State{}, false
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func isQemuProcessAlive(pid int, expectedBin string) bool {
	if !isProcessAlive(pid) {
		return false
	}
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil || len(cmdline) == 0 {
		return err != nil
	}
	args := strings.Split(string(cmdline), "\x00")
	if len(args) == 0 || args[0] == "" {
		return false
	}
	return filepath.Base(args[0]) == expectedBin
}

// ResolveISOPath risolve il percorso di una ISO rispetto a callerPWD, labDir o labDir/iso.
func ResolveISOPath(paths config.Paths, isoArg, callerPWD string) (string, error) {
	trimmed := strings.TrimSpace(isoArg)
	if trimmed == "" {
		return "", nil
	}
	var candidates []string
	if filepath.IsAbs(trimmed) {
		candidates = []string{trimmed}
	} else {
		if callerPWD != "" {
			candidates = append(candidates, filepath.Join(callerPWD, trimmed))
		}
		candidates = append(candidates,
			trimmed,
			filepath.Join(paths.LabDir, trimmed),
			filepath.Join(paths.ISODir, trimmed),
		)
		slashClean := filepath.ToSlash(filepath.Clean(trimmed))
		if strings.HasPrefix(slashClean, "iso/") {
			relInISO := filepath.FromSlash(strings.TrimPrefix(slashClean, "iso/"))
			candidates = append(candidates, filepath.Join(paths.ISODir, relInISO))
		}
	}

	for _, c := range candidates {
		info, err := os.Stat(c)
		if err == nil && !info.IsDir() {
			if resolved, err := filepath.EvalSymlinks(c); err == nil {
				return filepath.Abs(resolved)
			}
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("immagine ISO non trovata: %s", isoArg)
}

// CanonicalISOPath normalizza il riferimento a un'immagine ISO: se il file risiede
// nello storage ISO configurato (es. /var/lib/vz/template/iso), restituisce sempre "iso/<nome>.iso",
// identico a ISOInfo.RelPath restituito da GET /api/isos.
func CanonicalISOPath(paths config.Paths, isoArg string) string {
	trimmed := strings.TrimSpace(isoArg)
	if trimmed == "" {
		return ""
	}

	slashClean := filepath.ToSlash(filepath.Clean(trimmed))
	if !filepath.IsAbs(trimmed) {
		dirPart := filepath.ToSlash(filepath.Dir(slashClean))
		base := filepath.Base(slashClean)
		if base != "" && base != "." && base != ".." {
			if dirPart == "iso" {
				return "iso/" + base
			}
			if dirPart == "." {
				if st, err := os.Stat(filepath.Join(paths.ISODir, base)); err == nil && !st.IsDir() {
					return "iso/" + base
				}
			}
		}
	}

	absTarget := filepath.Clean(trimmed)
	if !filepath.IsAbs(absTarget) {
		absTarget = filepath.Join(paths.LabDir, absTarget)
	}

	if isoAbs, err := filepath.Abs(paths.ISODir); err == nil {
		if rel, rErr := filepath.Rel(isoAbs, absTarget); rErr == nil && isDirectChildRel(rel) {
			return "iso/" + filepath.ToSlash(rel)
		}
	}

	if realISODir, err := filepath.EvalSymlinks(paths.ISODir); err == nil {
		if realISODirAbs, aErr := filepath.Abs(realISODir); aErr == nil {
			if rel, rErr := filepath.Rel(realISODirAbs, absTarget); rErr == nil && isDirectChildRel(rel) {
				return "iso/" + filepath.ToSlash(rel)
			}
			if realTarget, tErr := filepath.EvalSymlinks(absTarget); tErr == nil {
				if rel, rErr := filepath.Rel(realISODirAbs, realTarget); rErr == nil && isDirectChildRel(rel) {
					return "iso/" + filepath.ToSlash(rel)
				}
			}
		}
	}

	base := filepath.Base(absTarget)
	if base != "" && base != "." && base != "/" {
		inISO := filepath.Join(paths.ISODir, base)
		if st1, err1 := os.Stat(absTarget); err1 == nil && !st1.IsDir() {
			if st2, err2 := os.Stat(inISO); err2 == nil && !st2.IsDir() && os.SameFile(st1, st2) {
				return "iso/" + base
			}
		}
	}

	return trimmed
}

func isDirectChildRel(rel string) bool {
	s := filepath.ToSlash(rel)
	return s != "" && s != "." && !strings.HasPrefix(s, "..") && !strings.Contains(s, "/")
}

func canonicalizeResolvedISO(paths config.Paths, rawArg, resolvedAbs string) string {
	if c := CanonicalISOPath(paths, rawArg); strings.HasPrefix(c, "iso/") {
		relInISO := filepath.FromSlash(strings.TrimPrefix(c, "iso/"))
		if st, err := os.Stat(filepath.Join(paths.ISODir, relInISO)); err == nil && !st.IsDir() {
			return c
		}
		if st, err := os.Stat(filepath.Join(paths.LabDir, filepath.FromSlash(c))); err == nil && !st.IsDir() {
			return c
		}
	}
	return CanonicalISOPath(paths, resolvedAbs)
}

// SetISO aggiorna o rimuove (se isoArg è vuoto) l'immagine ISO predefinita in <vmid>.conf (ide2).
func SetISO(paths config.Paths, inst config.VMInstance, isoArg, callerPWD string) (config.VMInstance, error) {
	trimmed := strings.TrimSpace(isoArg)
	if trimmed == "" {
		inst.ISO = ""
	} else {
		resolved, err := ResolveISOPath(paths, trimmed, callerPWD)
		if err != nil {
			return config.VMInstance{}, err
		}
		inst.ISO = canonicalizeResolvedISO(paths, trimmed, resolved)
	}
	config.ApplyVMDefaults(&inst.VMConfig)
	cfgPath := inst.ConfigPath
	if cfgPath == "" {
		cfgPath = config.VMConfPath(paths, inst.VMID)
		inst.ConfigPath = cfgPath
	}
	if err := config.SaveVMConfig(cfgPath, inst.VMConfig); err != nil {
		return config.VMInstance{}, err
	}
	return inst, nil
}

// Create crea una nuova VM con VMID dedicato (esplicito o auto-assegnato),
// disco qcow2 e nvram.fd in <data_dir>/vms/<vmid>/ e config in <data_dir>/qemu-server/<vmid>.conf.
func Create(paths config.Paths, opts CreateOptions, out io.Writer) (config.VMInstance, error) {
	archCfg, err := config.LoadArch(paths, opts.Arch)
	if err != nil {
		return config.VMInstance{}, err
	}
	profile := strings.TrimSpace(opts.Profile)
	if err := config.ValidateProfile(profile); err != nil {
		return config.VMInstance{}, err
	}

	vmid, err := config.AllocateVMID(paths, archCfg.Name, profile, opts.VMID)
	if err != nil {
		return config.VMInstance{}, err
	}

	var isoStored string
	if strings.TrimSpace(opts.ISO) != "" {
		isoResolved, err := ResolveISOPath(paths, opts.ISO, opts.CallerPWD)
		if err != nil {
			return config.VMInstance{}, err
		}
		isoStored = canonicalizeResolvedISO(paths, opts.ISO, isoResolved)
	}

	vmDir := config.VMStorageDir(paths, vmid)
	diskPath := filepath.Join(vmDir, "disk.qcow2")
	varsPath := filepath.Join(vmDir, "nvram.fd")
	cfgPath := config.VMConfPath(paths, vmid)

	diskVol := fmt.Sprintf("vms/%d/disk.qcow2", vmid)
	if relDisk, rErr := filepath.Rel(paths.LabDir, diskPath); rErr == nil && !strings.HasPrefix(relDisk, "..") {
		diskVol = filepath.ToSlash(relDisk)
	}

	vmCfg := config.VMConfig{
		VMID:     vmid,
		Arch:     archCfg.Name,
		Profile:  profile,
		SMP:      opts.SMP,
		RAM:      strings.TrimSpace(opts.RAM),
		DiskSize: strings.TrimSpace(opts.DiskSize),
		DiskVol:  diskVol,
		ISO:      isoStored,
	}
	config.ApplyVMDefaults(&vmCfg)

	if err := os.MkdirAll(vmDir, 0o775); err != nil {
		return config.VMInstance{}, err
	}

	creator := opts.DiskCreator
	if creator == nil {
		creator = func(dp, sz string, w io.Writer) error {
			return createQcow2(paths, dp, sz, w)
		}
	}

	if _, err := os.Stat(diskPath); os.IsNotExist(err) {
		fmt.Fprintf(out, "==> Creazione disco qcow2 %s (%s)...\n", diskPath, vmCfg.DiskSize)
		if err := creator(diskPath, vmCfg.DiskSize, out); err != nil {
			_ = os.RemoveAll(vmDir)
			return config.VMInstance{}, err
		}
	}

	hasVars := false
	if varsTpl := findUEFIVarsTemplate(paths, archCfg); varsTpl != "" {
		if _, err := os.Stat(varsPath); os.IsNotExist(err) {
			if err := copyFile(varsTpl, varsPath, 0o664); err != nil {
				_ = os.RemoveAll(vmDir)
				return config.VMInstance{}, fmt.Errorf("copia NVRAM %s: %w", varsPath, err)
			}
		}
		hasVars = true
	}

	if err := config.SaveVMConfig(cfgPath, vmCfg); err != nil {
		_ = os.RemoveAll(vmDir)
		return config.VMInstance{}, err
	}

	fmt.Fprintf(out, "==> Creata VM %s (%s/%s) — %d vCPU, %s RAM, disco %s, SSH :%d, SPICE :%d\n",
		config.FormatVMID(vmid), archCfg.Name, profile, vmCfg.SMP, vmCfg.RAM, vmCfg.DiskSize, vmCfg.SSHPort, vmCfg.SpicePort)

	return config.VMInstance{
		VMConfig:   vmCfg,
		Dir:        vmDir,
		ConfigPath: cfgPath,
		DiskPath:   diskPath,
		VarsPath:   varsPath,
		HasDisk:    true,
		HasNVRAM:   hasVars,
	}, nil
}

func findUEFIVarsTemplate(paths config.Paths, archCfg config.ArchConfig) string {
	if rt, ok := ResolveRuntime(paths, archCfg); ok && rt.UEFIVarsPath != "" {
		return rt.UEFIVarsPath
	}
	if extractedVars, ok := firstExistingCandidate(paths.RuntimeDir, archCfg.SystemUEFIVars); ok {
		return extractedVars
	}
	if sysVars, ok := firstExistingCandidate("/", archCfg.SystemUEFIVars); ok {
		return sysVars
	}
	return ""
}

// BuildQemuArgs costruisce gli argomenti della riga di comando per qemu-system-<arch>.
func BuildQemuArgs(
	rt ResolvedRuntime,
	useKVM bool,
	archCfg config.ArchConfig,
	inst config.VMInstance,
	isoPath, pidFile, qmpSock, logFile string,
	daemon bool,
) []string {
	xres, yres := splitResolution(inst.DisplayRes)
	displayDev := inst.DisplayDevice
	if archCfg.DisplayDevice != "" {
		displayDev = archCfg.DisplayDevice
	}
	if displayDev == "" {
		displayDev = config.DefaultDisplayDevice
	}

	machine, cpuModel, _ := effectiveInstanceSpec(archCfg, inst.VMConfig, useKVM)
	diskBootIdx, cdBootIdx := resolveBootIndices(inst.Boot)

	args := []string{
		"-name", fmt.Sprintf("vm-%s-%s-%s", config.FormatVMID(inst.VMID), archCfg.Name, inst.Profile),
		"-pidfile", pidFile,
		"-qmp", fmt.Sprintf("unix:%s,server=on,wait=off", qmpSock),
	}
	seenShare := make(map[string]bool)
	if rt.ShareDir != "" {
		args = append(args, "-L", rt.ShareDir)
		seenShare[filepath.Clean(rt.ShareDir)] = true
	}
	for _, sd := range rt.ShareDirs {
		cleanSD := filepath.Clean(sd)
		if sd == "" || seenShare[cleanSD] {
			continue
		}
		seenShare[cleanSD] = true
		args = append(args, "-L", sd)
	}

	args = append(args, "-machine", machine)
	if useKVM {
		args = append(args, "-enable-kvm")
	}

	args = append(args,
		"-cpu", cpuModel,
		"-m", inst.RAM,
		"-smp", strconv.Itoa(inst.SMP),
		"-spice", fmt.Sprintf("port=%d,addr=%s,disable-ticketing=on", inst.SpicePort, inst.SpiceHost),
		"-device", "virtio-serial-pci",
		"-chardev", "spicevmc,id=vdagent,name=vdagent",
		"-device", "virtserialport,chardev=vdagent,name=com.redhat.spice.0",
		"-k", inst.Keymap,
	)

	switch displayDev {
	case "none":
		args = append(args, "-display", "none")
	case "bochs-display", "virtio-gpu-pci":
		args = append(args, "-device", fmt.Sprintf("%s,xres=%s,yres=%s", displayDev, xres, yres))
	default:
		args = append(args, "-device", displayDev)
	}

	args = append(args,
		"-device", "qemu-xhci",
		"-device", "usb-kbd",
		"-device", "usb-tablet",
		"-drive", fmt.Sprintf("if=pflash,format=raw,unit=0,readonly=on,file=%s", rt.UEFICodePath),
		"-drive", fmt.Sprintf("if=pflash,format=raw,unit=1,file=%s", inst.VarsPath),
		"-drive", fmt.Sprintf("file=%s,format=qcow2,if=none,id=hd0", inst.DiskPath),
		"-device", fmt.Sprintf("virtio-blk-pci,drive=hd0,bootindex=%d", diskBootIdx),
	)

	if isoPath != "" {
		switch archCfg.CDROMBus {
		case "virtio-blk":
			args = append(args,
				"-drive", fmt.Sprintf("file=%s,if=none,id=cd0,media=cdrom,readonly=on", isoPath),
				"-device", fmt.Sprintf("virtio-blk-pci,drive=cd0,bootindex=%d", cdBootIdx),
			)
		default:
			args = append(args,
				"-device", "virtio-scsi-pci,id=scsi0",
				"-drive", fmt.Sprintf("file=%s,if=none,id=cd0,media=cdrom,readonly=on", isoPath),
				"-device", fmt.Sprintf("scsi-cd,bus=scsi0.0,drive=cd0,bootindex=%d", cdBootIdx),
			)
		}
	}

	args = append(args,
		"-netdev", fmt.Sprintf("user,id=net0,hostfwd=tcp:%s:%d-:22", inst.SSHBind, inst.SSHPort),
		"-device", "virtio-net-pci,netdev=net0",
		"-device", "virtio-rng-pci",
	)

	if daemon {
		args = append(args,
			"-serial", fmt.Sprintf("file:%s", logFile),
			"-daemonize",
		)
	}

	args = append(args, archCfg.ExtraQemuArgs...)
	return args
}

// Start avvia una VM esistente (default: daemon in background con socket QMP e log seriale).
func Start(paths config.Paths, opts StartOptions, out, errOut io.Writer) error {
	inst := opts.Instance
	config.ApplyVMDefaults(&inst.VMConfig)

	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}

	if opts.RAMOverride != "" {
		inst.RAM = opts.RAMOverride
	}
	if opts.SMPOverride > 0 {
		inst.SMP = opts.SMPOverride
	}

	if pid, _, running := GetRunningState(paths, inst, archCfg); running {
		return fmt.Errorf("la VM %s (%s/%s) è già in esecuzione (PID %d)",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, pid)
	}

	rt, ok := ResolveRuntime(paths, archCfg)
	if !ok {
		return fmt.Errorf("runtime QEMU o firmware UEFI mancante per '%s' (esegui 'sudo lab setup %s')", archCfg.Name, archCfg.Name)
	}

	var isoPath string
	var isoDisplay string
	if strings.TrimSpace(opts.ISOArg) != "" {
		isoPath, err = ResolveISOPath(paths, opts.ISOArg, opts.CallerPWD)
		if err != nil {
			return err
		}
		isoDisplay = canonicalizeResolvedISO(paths, opts.ISOArg, isoPath)
	} else if strings.TrimSpace(inst.ISO) != "" {
		if resolved, rErr := ResolveISOPath(paths, inst.ISO, paths.LabDir); rErr == nil {
			isoPath = resolved
			isoDisplay = canonicalizeResolvedISO(paths, inst.ISO, resolved)
		}
	}

	if err := os.MkdirAll(inst.Dir, 0o775); err != nil {
		return err
	}
	if _, err := os.Stat(inst.DiskPath); os.IsNotExist(err) {
		fmt.Fprintf(out, "==> Creazione disco qcow2 %s (%s)...\n", inst.DiskPath, inst.DiskSize)
		if err := createQcow2(paths, inst.DiskPath, inst.DiskSize, out); err != nil {
			return err
		}
	}
	if _, err := os.Stat(inst.VarsPath); os.IsNotExist(err) {
		if err := copyFile(rt.UEFIVarsPath, inst.VarsPath, 0o664); err != nil {
			return fmt.Errorf("copia NVRAM %s: %w", inst.VarsPath, err)
		}
	}
	if err := os.MkdirAll(paths.RunDir, 0o775); err != nil {
		return err
	}

	pidFile := pidFilePath(paths, inst.VMID)
	qmpSock := qmpSocketPath(paths, inst.VMID)
	logFile := LogFilePath(paths, inst.VMID)
	_ = os.Remove(qmpSock)

	useKVM := CanUseKVMOn(archCfg, opts.HostArch, opts.KVMPath)
	_, _, accel := EffectiveSpec(archCfg, useKVM)
	daemon := !opts.Foreground

	qemuArgs := BuildQemuArgs(rt, useKVM, archCfg, inst, isoPath, pidFile, qmpSock, logFile, daemon)

	st := State{
		VMID:      inst.VMID,
		Arch:      archCfg.Name,
		Profile:   inst.Profile,
		SSHPort:   inst.SSHPort,
		SpicePort: inst.SpicePort,
		Accel:     accel,
		ISO:       isoDisplay,
		Daemon:    daemon,
		QMPSocket: qmpSock,
		LogFile:   logFile,
		StartedAt: time.Now(),
	}
	if daemon {
		_ = os.WriteFile(logFile, nil, 0o664)
	}
	if err := saveState(paths, st); err != nil {
		return fmt.Errorf("salvataggio stato runtime: %w", err)
	}

	fmt.Fprintf(out, "==> Avvio VM %s (%s/%s) [%s, %d vCPU, %s RAM, SSH :%d, SPICE :%d]...\n",
		config.FormatVMID(inst.VMID), archCfg.Name, inst.Profile, accel, inst.SMP, inst.RAM, inst.SSHPort, inst.SpicePort)
	if isoPath != "" {
		fmt.Fprintf(out, "==> Boot da ISO: %s\n", isoPath)
	}

	cmd := exec.Command(rt.QemuBinPath, qemuArgs...)
	if rt.Source == "local" {
		cmd.Env = BuildRuntimeEnv(os.Environ(), rt.LibDir, rt.ModuleDir)
	}
	cmd.Stdout = out
	cmd.Stderr = errOut

	if daemon {
		if err := cmd.Run(); err != nil {
			cleanupRunFiles(paths, inst.VMID)
			return fmt.Errorf("avvio QEMU fallito: %w", err)
		}
		if rawPID, err := os.ReadFile(pidFile); err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(rawPID))); convErr == nil {
				st.PID = pid
				_ = saveState(paths, st)
			}
		}
		fmt.Fprintf(out, "==> VM %s avviata in background (PID %d).\n", config.FormatVMID(inst.VMID), st.PID)
		return nil
	}

	cmd.Stdin = os.Stdin
	if err := cmd.Start(); err != nil {
		cleanupRunFiles(paths, inst.VMID)
		return fmt.Errorf("avvio QEMU fallito: %w", err)
	}
	st.PID = cmd.Process.Pid
	_ = saveState(paths, st)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- cmd.Wait()
	}()

	var runErr error
	select {
	case runErr = <-doneCh:
	case sig := <-sigCh:
		_ = cmd.Process.Signal(sig)
		runErr = <-doneCh
	}
	signal.Stop(sigCh)
	cleanupRunFiles(paths, inst.VMID)
	return runErr
}

// Stop arresta una VM attiva (ACPI QMP -> SIGTERM -> SIGKILL, oppure hard stop immediato con Force).
func Stop(paths config.Paths, inst config.VMInstance, opts StopOptions, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}

	pid, st, running := GetRunningState(paths, inst, archCfg)
	if !running {
		cleanupRunFiles(paths, inst.VMID)
		fmt.Fprintf(out, "==> VM %s (%s/%s) già ferma.\n", config.FormatVMID(inst.VMID), inst.Arch, inst.Profile)
		return nil
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	qmpSock := st.QMPSocket
	if qmpSock == "" {
		qmpSock = qmpSocketPath(paths, inst.VMID)
	}

	if !opts.Force {
		if _, err := os.Stat(qmpSock); err == nil {
			if err := QMPPowerdown(qmpSock, 1500*time.Millisecond); err == nil {
				fmt.Fprintf(out, "==> [VM %s] Inviato spegnimento ACPI/QMP (PID %d)...\n", config.FormatVMID(inst.VMID), pid)
				if waitForExit(pid, timeout) {
					cleanupRunFiles(paths, inst.VMID)
					fmt.Fprintf(out, "==> [VM %s] Arrestata in modo pulito.\n", config.FormatVMID(inst.VMID))
					return nil
				}
			}
		}
	}

	fmt.Fprintf(out, "==> [VM %s] Invio SIGTERM a PID %d...\n", config.FormatVMID(inst.VMID), pid)
	_ = syscall.Kill(pid, syscall.SIGTERM)
	if waitForExit(pid, timeout) {
		cleanupRunFiles(paths, inst.VMID)
		fmt.Fprintf(out, "==> [VM %s] Arrestata.\n", config.FormatVMID(inst.VMID))
		return nil
	}

	fmt.Fprintf(out, "==> [VM %s] Invio SIGKILL a PID %d...\n", config.FormatVMID(inst.VMID), pid)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	_ = waitForExit(pid, 2*time.Second)
	cleanupRunFiles(paths, inst.VMID)
	fmt.Fprintf(out, "==> [VM %s] Terminata forzatamente.\n", config.FormatVMID(inst.VMID))
	return nil
}

// Reboot riavvia a caldo una VM attiva tramite QMP system_reset.
func Reboot(paths config.Paths, inst config.VMInstance, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}
	pid, st, running := GetRunningState(paths, inst, archCfg)
	if !running {
		return fmt.Errorf("la VM %s (%s/%s) non è in esecuzione", config.FormatVMID(inst.VMID), inst.Arch, inst.Profile)
	}
	qmpSock := st.QMPSocket
	if qmpSock == "" {
		qmpSock = qmpSocketPath(paths, inst.VMID)
	}
	if err := QMPReset(qmpSock, 2*time.Second); err != nil {
		return fmt.Errorf("reboot QMP fallito per VM %s (PID %d): %w", config.FormatVMID(inst.VMID), pid, err)
	}
	fmt.Fprintf(out, "==> [VM %s] Inviato reboot QMP (system_reset) a PID %d.\n", config.FormatVMID(inst.VMID), pid)
	return nil
}

// Destroy elimina definitivamente disco qcow2, nvram.fd e configurazione <vmid>.conf di una VM ferma.
func Destroy(paths config.Paths, inst config.VMInstance, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}
	if pid, _, running := GetRunningState(paths, inst, archCfg); running {
		return fmt.Errorf("la VM %s (%s/%s) è in esecuzione (PID %d): fermala prima con 'lab stop %s'",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, pid, config.FormatVMID(inst.VMID))
	}

	cleanupRunFiles(paths, inst.VMID)
	_ = os.Remove(LogFilePath(paths, inst.VMID))

	confCandidates := []string{
		inst.ConfigPath,
		config.VMConfPath(paths, inst.VMID),
	}
	if paths.QemuServerDir != "" {
		confCandidates = append(confCandidates,
			filepath.Join(paths.QemuServerDir, strconv.Itoa(inst.VMID)+".conf"),
			filepath.Join(paths.QemuServerDir, config.FormatVMID(inst.VMID)+".conf"),
		)
	}
	for _, cp := range confCandidates {
		if strings.TrimSpace(cp) == "" {
			continue
		}
		if err := os.Remove(cp); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("rimozione %s: %w", cp, err)
		}
	}

	if strings.TrimSpace(inst.Dir) != "" {
		if err := os.RemoveAll(inst.Dir); err != nil {
			return fmt.Errorf("rimozione %s: %w", inst.Dir, err)
		}
	}
	stdVMDir := config.VMStorageDir(paths, inst.VMID)
	if stdVMDir != inst.Dir {
		_ = os.RemoveAll(stdVMDir)
	}

	targetDesc := inst.ConfigPath
	if targetDesc == "" {
		targetDesc = inst.Dir
	}
	fmt.Fprintf(out, "==> VM %s (%s/%s) eliminata (%s).\n",
		config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, targetDesc)
	return nil
}

// List restituisce lo stato completo di tutte le VM configurate, ordinate per VMID crescente.
func List(paths config.Paths, opts ListOptions) ([]VMStatus, error) {
	instances, err := config.LoadAllVMs(paths)
	if err != nil {
		return nil, err
	}

	type archInfo struct {
		cfg    config.ArchConfig
		rt     ResolvedRuntime
		rtOK   bool
		useKVM bool
	}
	cache := make(map[string]archInfo)

	rows := make([]VMStatus, 0, len(instances))
	for _, inst := range instances {
		ai, ok := cache[inst.Arch]
		if !ok {
			cfg, err := config.LoadArch(paths, inst.Arch)
			if err != nil {
				return nil, err
			}
			rt, rtOK := ResolveRuntime(paths, cfg)
			ai = archInfo{
				cfg:    cfg,
				rt:     rt,
				rtOK:   rtOK,
				useKVM: CanUseKVMOn(cfg, opts.HostArch, opts.KVMPath),
			}
			cache[inst.Arch] = ai
		}

		effMachine, effCPU, accel := effectiveInstanceSpec(ai.cfg, inst.VMConfig, ai.useKVM)
		pid, st, running := GetRunningState(paths, inst, ai.cfg)

		status := "stopped"
		qmpSt := ""
		iso := inst.ISO
		startedAt := ""
		sshPort := inst.SSHPort
		spicePort := inst.SpicePort

		if running {
			status = "running"
			sock := st.QMPSocket
			if sock == "" {
				sock = qmpSocketPath(paths, inst.VMID)
			}
			if qs, qErr := QMPQueryStatus(sock, 300*time.Millisecond); qErr == nil {
				qmpSt = qs
			}
			if st.ISO != "" {
				iso = st.ISO
			}
			if !st.StartedAt.IsZero() {
				startedAt = st.StartedAt.Format(time.RFC3339)
			}
			if st.SSHPort > 0 {
				sshPort = st.SSHPort
			}
			if st.SpicePort > 0 {
				spicePort = st.SpicePort
			}
		}

		var diskBytes int64
		hasDisk := false
		if fi, err := os.Stat(inst.DiskPath); err == nil && !fi.IsDir() {
			hasDisk = true
			diskBytes = fi.Size()
		}
		hasNVRAM := false
		if fi, err := os.Stat(inst.VarsPath); err == nil && !fi.IsDir() {
			hasNVRAM = true
		}

		displayDev := inst.DisplayDevice
		if ai.cfg.DisplayDevice != "" {
			displayDev = ai.cfg.DisplayDevice
		}

		cfgRel := inst.ConfigPath
		if rel, rErr := filepath.Rel(paths.LabDir, inst.ConfigPath); rErr == nil && !strings.HasPrefix(rel, "..") {
			cfgRel = filepath.ToSlash(rel)
		}
		diskRel := inst.DiskPath
		if rel, rErr := filepath.Rel(paths.LabDir, inst.DiskPath); rErr == nil && !strings.HasPrefix(rel, "..") {
			diskRel = filepath.ToSlash(rel)
		}

		rows = append(rows, VMStatus{
			VMID:          inst.VMID,
			VMIDFormatted: config.FormatVMID(inst.VMID),
			Name:          fmt.Sprintf("%s-%s", inst.Arch, inst.Profile),
			Arch:          inst.Arch,
			Profile:       inst.Profile,
			Status:        status,
			Running:       running,
			QMPStatus:     qmpSt,
			PID:           pid,
			Accel:         accel,
			QemuBin:       ai.cfg.QemuBin,
			Machine:       effMachine,
			CPU:           effCPU,
			SMP:           inst.SMP,
			RAM:           inst.RAM,
			DiskSize:      inst.DiskSize,
			HasDisk:       hasDisk,
			DiskBytes:     diskBytes,
			HasNVRAM:      hasNVRAM,
			CDROMBus:      ai.cfg.CDROMBus,
			DisplayDevice: displayDev,
			DisplayRes:    inst.DisplayRes,
			SSHBind:       inst.SSHBind,
			SSHPort:       sshPort,
			SSHUser:       inst.SSHUser,
			SpiceHost:     inst.SpiceHost,
			SpicePort:     spicePort,
			ISO:           CanonicalISOPath(paths, iso),
			StartedAt:     startedAt,
			RuntimeReady:  ai.rtOK,
			RuntimeSource: ai.rt.Source,
			ConfigFile:    cfgRel,
			DiskFile:      diskRel,
			LogFile:       LogFilePath(paths, inst.VMID),
		})
	}
	return rows, nil
}

// ListISOs scansiona la directory ISO configurata (es. /var/lib/vz/template/iso) ed elenca i file .iso.
func ListISOs(paths config.Paths) ([]ISOInfo, error) {
	entries, err := os.ReadDir(paths.ISODir)
	if err != nil {
		if os.IsNotExist(err) {
			return []ISOInfo{}, nil
		}
		return nil, err
	}

	isos := make([]ISOInfo, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".iso") {
			continue
		}
		full := filepath.Join(paths.ISODir, name)
		st, err := os.Stat(full)
		if err != nil || st.IsDir() {
			continue
		}
		isos = append(isos, ISOInfo{
			Name:      name,
			RelPath:   filepath.ToSlash(filepath.Join("iso", name)),
			SizeBytes: st.Size(),
			SizeHuman: FormatBytes(st.Size()),
			ModTime:   st.ModTime().Format(time.RFC3339),
			ArchHint:  detectISOArchHint(name),
		})
	}

	sort.Slice(isos, func(i, j int) bool {
		return isos[i].Name < isos[j].Name
	})
	return isos, nil
}

// FormatVirtViewerVV genera il payload INI .vv per remote-viewer (usato sia da GET /api/vms/{vmid}/spice sia da lab connect).
func FormatVirtViewerVV(inst config.VMInstance, spiceHost string, spicePort int) string {
	vmidFormatted := config.FormatVMID(inst.VMID)
	name := fmt.Sprintf("%s-%s", inst.Arch, inst.Profile)
	return fmt.Sprintf(
		"[virt-viewer]\ntype=spice\nhost=%s\nport=%d\ntitle=%s (VM %s)\ndelete-this-file=1\n",
		spiceHost,
		spicePort,
		name,
		vmidFormatted,
	)
}

func writeVirtViewerVVFile(paths config.Paths, inst config.VMInstance) (string, error) {
	vmidTag := config.FormatVMID(inst.VMID)
	body := FormatVirtViewerVV(inst, inst.SpiceHost, inst.SpicePort)

	if err := os.MkdirAll(paths.RunDir, 0o775); err == nil {
		vvPath := filepath.Join(paths.RunDir, fmt.Sprintf("vm-%s.vv", vmidTag))
		if wErr := os.WriteFile(vvPath, []byte(body), 0o600); wErr == nil {
			return vvPath, nil
		}
	}

	tmpFile, err := os.CreateTemp("", fmt.Sprintf("vm-%s-*.vv", vmidTag))
	if err != nil {
		return "", fmt.Errorf("creazione file temporaneo .vv: %w", err)
	}
	vvPath := tmpFile.Name()
	if _, err := tmpFile.WriteString(body); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(vvPath)
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(vvPath)
		return "", err
	}
	return vvPath, nil
}

// BuildConnectArgv prepara binario e argomenti per la connessione SPICE viewer (.vv) o SSH.
func BuildConnectArgv(inst config.VMInstance, mode ConnectMode, sshUser string, vvFilePath string, lookPath func(string) (string, error)) (binPath string, argv []string, err error) {
	config.ApplyVMDefaults(&inst.VMConfig)
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	switch mode {
	case ConnectSSH:
		user := strings.TrimSpace(sshUser)
		if user == "" {
			user = inst.SSHUser
		}
		p, err := lookPath("ssh")
		if err != nil {
			return "", nil, fmt.Errorf("client 'ssh' non trovato nel PATH (installa 'openssh-client' con 'lab setup'): %w", err)
		}
		return p, []string{
			"ssh",
			"-o", "StrictHostKeyChecking=no",
			"-o", "UserKnownHostsFile=/dev/null",
			"-o", "LogLevel=ERROR",
			"-p", strconv.Itoa(inst.SSHPort),
			fmt.Sprintf("%s@127.0.0.1", user),
		}, nil

	default:
		p, err := lookPath("remote-viewer")
		if err != nil {
			return "", nil, fmt.Errorf("client 'remote-viewer' non trovato; installa 'virt-viewer' con 'lab setup': %w", err)
		}
		return p, []string{"remote-viewer", vvFilePath}, nil
	}
}

// Connect avvia il viewer grafico SPICE tramite file .vv (default) o il client SSH sostituendo il processo corrente.
func Connect(paths config.Paths, inst config.VMInstance, opts ConnectOptions, out io.Writer) error {
	config.ApplyVMDefaults(&inst.VMConfig)
	if archCfg, err := config.LoadArch(paths, inst.Arch); err == nil {
		if _, st, running := GetRunningState(paths, inst, archCfg); running {
			if st.SSHPort > 0 {
				inst.SSHPort = st.SSHPort
			}
			if st.SpicePort > 0 {
				inst.SpicePort = st.SpicePort
			}
		}
	}

	mode := opts.Mode
	if mode == "" {
		mode = ConnectViewer
	}

	var vvPath string
	if mode != ConnectSSH {
		var err error
		vvPath, err = writeVirtViewerVVFile(paths, inst)
		if err != nil {
			return err
		}
	}

	binPath, argv, err := BuildConnectArgv(inst, mode, opts.SSHUser, vvPath, opts.LookPath)
	if err != nil {
		if vvPath != "" {
			_ = os.Remove(vvPath)
		}
		return err
	}

	if mode == ConnectSSH {
		fmt.Fprintf(out, "==> Connessione SSH a VM %s (%s/%s) su porta %d...\n",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, inst.SSHPort)
	} else {
		fmt.Fprintf(out, "==> Apertura viewer SPICE (.vv) per VM %s (%s/%s) su %s:%d...\n",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, inst.SpiceHost, inst.SpicePort)
	}

	execFn := opts.ExecFunc
	if execFn == nil {
		execFn = syscall.Exec
	}
	return execFn(binPath, argv, os.Environ())
}

// ReadLogs restituisce le ultime maxLines righe del log seriale della VM (run/<vmid>.log).
func ReadLogs(paths config.Paths, inst config.VMInstance, maxLines int) (logPath string, exists bool, content string, err error) {
	target := LogFilePath(paths, inst.VMID)
	if _, stErr := os.Stat(target); os.IsNotExist(stErr) {
		return target, false, "", nil
	}

	data, err := os.ReadFile(target)
	if err != nil {
		return target, false, "", err
	}
	if maxLines <= 0 || len(data) == 0 {
		return target, true, string(data), nil
	}

	allLines := bytes.Split(data, []byte("\n"))
	end := len(allLines)
	trailingNL := data[len(data)-1] == '\n'
	if trailingNL && end > 0 {
		end--
	}
	start := 0
	if end > maxLines {
		start = end - maxLines
	}
	if start >= end {
		return target, true, "", nil
	}
	out := string(bytes.Join(allLines[start:end], []byte("\n")))
	if trailingNL {
		out += "\n"
	}
	return target, true, out, nil
}

// FormatBytes converte una dimensione in byte in formato leggibile (KiB, MiB, GiB).
func FormatBytes(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	val := float64(b)
	idx := -1
	for val >= 1024 && idx < len(units)-1 {
		val /= 1024
		idx++
	}
	return fmt.Sprintf("%.1f %s", val, units[idx])
}

func detectISOArchHint(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "amd64") || strings.Contains(lower, "x86_64") || strings.Contains(lower, "x86-64"):
		return "amd64"
	case strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64"):
		return "arm64"
	case strings.Contains(lower, "loong64") || strings.Contains(lower, "loongarch64") || strings.Contains(lower, "loongarch"):
		return "loong64"
	case strings.Contains(lower, "riscv64") || strings.Contains(lower, "riscv"):
		return "riscv64"
	default:
		return ""
	}
}

func waitForExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !isProcessAlive(pid) {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return !isProcessAlive(pid)
}

func resolveBootIndices(bootSpec string) (diskBootIdx int, cdBootIdx int) {
	s := strings.ToLower(strings.TrimSpace(bootSpec))
	s = strings.TrimPrefix(s, "order=")
	if s == "" {
		return 1, 0
	}
	scsiPos := strings.Index(s, "scsi0")
	idePos := strings.Index(s, "ide2")
	if scsiPos >= 0 && (idePos < 0 || scsiPos < idePos) {
		return 0, 1
	}
	return 1, 0
}

func splitResolution(res string) (string, string) {
	x, y, ok := strings.Cut(res, "x")
	if !ok || x == "" || y == "" {
		return "1280", "720"
	}
	return x, y
}

func createQcow2(paths config.Paths, diskPath, size string, out io.Writer) error {
	qemuImg := ""
	useRuntimeEnv := false
	rtImg := filepath.Join(paths.RuntimeDir, "usr", "bin", "qemu-img")
	if st, err := os.Stat(rtImg); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
		qemuImg = rtImg
		useRuntimeEnv = true
	} else if sysImg, err := exec.LookPath("qemu-img"); err == nil {
		qemuImg = sysImg
	}
	if qemuImg == "" {
		return fmt.Errorf("'qemu-img' non trovato (installa 'qemu-utils' con 'lab setup')")
	}

	cmd := exec.Command(qemuImg, "create", "-f", "qcow2", diskPath, size)
	if useRuntimeEnv {
		cmd.Env = BuildRuntimeEnv(os.Environ(), RuntimeLibraryPath(paths.RuntimeDir), "")
	}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("qemu-img create fallito: %w", err)
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Chmod(mode)
}
