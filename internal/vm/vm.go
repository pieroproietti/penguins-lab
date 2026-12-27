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
	"github.com/pieroproietti/penguins-lab/internal/i18n"
)

// DefaultKVMDevice is the standard Linux device node for KVM hardware acceleration.
const DefaultKVMDevice = "/dev/kvm"

// ConnectMode identifies how to connect to a VM.
type ConnectMode string

const (
	ConnectViewer ConnectMode = "viewer"
	ConnectSSH    ConnectMode = "ssh"
)

// State represents the runtime state of a running VM stored in run/<vmid>.yaml.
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

// ResolvedRuntime describes the resolved QEMU/UEFI paths (priority: /usr/lib/penguins-lab/runtime -> Debian system).
type ResolvedRuntime struct {
	Source       string // "local" (isolated runtime) or "system" (/usr)
	QemuBinPath  string
	ShareDir     string
	ShareDirs    []string
	LibDir       string
	ModuleDir    string
	UEFICodePath string
	UEFIVarsPath string
}

// VMStatus exposes the full status of a VM for both `lab list` and `GET /api/vms`.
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

// ISOInfo describes an .iso file available in the configured ISO storage.
type ISOInfo struct {
	Name      string `json:"name"`
	RelPath   string `json:"rel_path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
	ModTime   string `json:"mod_time"`
	ArchHint  string `json:"arch_hint,omitempty"`
}

// CreateOptions configures creation of a new VM.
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

// StartOptions configures starting an existing VM.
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

// StopOptions configures stopping a VM.
type StopOptions struct {
	Force   bool
	Timeout time.Duration
}

// ListOptions allows overriding hostArch and kvmPath (e.g. in unit tests or the Web server).
type ListOptions struct {
	HostArch string
	KVMPath  string
}

// ConnectOptions configures `lab connect [ssh] <target>`.
type ConnectOptions struct {
	Mode     ConnectMode
	SSHUser  string
	LookPath func(string) (string, error)
	ExecFunc func(argv0 string, argv []string, envv []string) error
}

// IsDeviceReadWrite checks whether a device node (e.g. /dev/kvm) is accessible for read and write.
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

// CanUseKVM reports whether the VM can use KVM hardware acceleration on the current host.
func CanUseKVM(archCfg config.ArchConfig) bool {
	return canUseKVMWith(archCfg, runtime.GOARCH, DefaultKVMDevice)
}

// CanUseKVMOn reports whether archCfg can use KVM for an explicit hostArch and kvmPath.
func CanUseKVMOn(archCfg config.ArchConfig, hostArch, kvmPath string) bool {
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	if kvmPath == "" {
		kvmPath = DefaultKVMDevice
	}
	return canUseKVMWith(archCfg, hostArch, kvmPath)
}

// EffectiveSpec returns the effective machine, cpu, and accelerator string ("KVM" or "TCG").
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

// ResolveRuntime resolves the QEMU binary, SPICE modules, and UEFI firmware with priority to the
// isolated runtime (/usr/lib/penguins-lab/runtime) and transparent fallback to Debian system packages.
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

// RuntimeLibraryPath builds LD_LIBRARY_PATH for the isolated runtime
// (e.g. <runtime>/usr/lib/x86_64-linux-gnu:<runtime>/lib/x86_64-linux-gnu:...).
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

// BuildRuntimeEnv prepares environment variables for running QEMU or qemu-img from the isolated runtime,
// prepending libPath to LD_LIBRARY_PATH and setting QEMU_MODULE_DIR when provided.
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

// LogFilePath returns the VM serial log path (run/<vmid>.log).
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

// GetRunningState verifies whether the QEMU process for the VM is alive.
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

// ResolveISOPath resolves an ISO file path relative to callerPWD, labDir, or labDir/iso.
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
	return "", fmt.Errorf("ISO image not found: %s", isoArg)
}

// CanonicalISOPath normalizes an ISO image reference: if the file resides inside
// the configured ISO storage (e.g. /var/lib/vz/template/iso), it always returns "iso/<name>.iso",
// matching ISOInfo.RelPath returned by GET /api/isos.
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

// SetISO updates or clears (when isoArg is empty) the default ISO image in <vmid>.conf (ide2).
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

// Create creates a new VM with a dedicated VMID (explicit or auto-assigned),
// qcow2 disk and nvram.fd in <data_dir>/vms/<vmid>/, and config in <data_dir>/qemu-server/<vmid>.conf.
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
		fmt.Fprintln(out, i18n.T("cli.vm.creating_disk", "path", diskPath, "size", vmCfg.DiskSize))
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
				return config.VMInstance{}, fmt.Errorf("copy NVRAM %s: %w", varsPath, err)
			}
		}
		hasVars = true
	}

	if err := config.SaveVMConfig(cfgPath, vmCfg); err != nil {
		_ = os.RemoveAll(vmDir)
		return config.VMInstance{}, err
	}

	fmt.Fprintln(out, i18n.T("cli.vm.created",
		"vmid", config.FormatVMID(vmid),
		"arch", archCfg.Name,
		"profile", profile,
		"smp", vmCfg.SMP,
		"ram", vmCfg.RAM,
		"disk", vmCfg.DiskSize,
		"ssh", vmCfg.SSHPort,
		"spice", vmCfg.SpicePort,
	))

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

// BuildQemuArgs builds the command-line arguments for qemu-system-<arch>.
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

// Start launches an existing VM (default: background daemon with QMP socket and serial log).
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
		return fmt.Errorf("VM %s (%s/%s) is already running (PID %d)",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, pid)
	}

	rt, ok := ResolveRuntime(paths, archCfg)
	if !ok {
		return fmt.Errorf("missing QEMU runtime or UEFI firmware for '%s' (run 'sudo lab setup %s')", archCfg.Name, archCfg.Name)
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
		fmt.Fprintln(out, i18n.T("cli.vm.creating_disk", "path", inst.DiskPath, "size", inst.DiskSize))
		if err := createQcow2(paths, inst.DiskPath, inst.DiskSize, out); err != nil {
			return err
		}
	}
	if _, err := os.Stat(inst.VarsPath); os.IsNotExist(err) {
		if err := copyFile(rt.UEFIVarsPath, inst.VarsPath, 0o664); err != nil {
			return fmt.Errorf("copy NVRAM %s: %w", inst.VarsPath, err)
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
		return fmt.Errorf("save runtime state: %w", err)
	}

	fmt.Fprintln(out, i18n.T("cli.vm.starting",
		"vmid", config.FormatVMID(inst.VMID),
		"arch", archCfg.Name,
		"profile", inst.Profile,
		"accel", accel,
		"smp", inst.SMP,
		"ram", inst.RAM,
		"ssh", inst.SSHPort,
		"spice", inst.SpicePort,
	))
	if isoPath != "" {
		fmt.Fprintln(out, i18n.T("cli.vm.booting_iso", "path", isoPath))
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
			return fmt.Errorf("failed to start QEMU: %w", err)
		}
		if rawPID, err := os.ReadFile(pidFile); err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(rawPID))); convErr == nil {
				st.PID = pid
				_ = saveState(paths, st)
			}
		}
		fmt.Fprintln(out, i18n.T("cli.vm.started_bg", "vmid", config.FormatVMID(inst.VMID), "pid", st.PID))
		return nil
	}

	cmd.Stdin = os.Stdin
	if err := cmd.Start(); err != nil {
		cleanupRunFiles(paths, inst.VMID)
		return fmt.Errorf("failed to start QEMU: %w", err)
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

// Stop shuts down a running VM (ACPI QMP -> SIGTERM -> SIGKILL, or immediate hard stop with Force).
func Stop(paths config.Paths, inst config.VMInstance, opts StopOptions, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}

	pid, st, running := GetRunningState(paths, inst, archCfg)
	if !running {
		cleanupRunFiles(paths, inst.VMID)
		fmt.Fprintln(out, i18n.T("cli.vm.already_stopped", "vmid", config.FormatVMID(inst.VMID), "arch", inst.Arch, "profile", inst.Profile))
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
				fmt.Fprintln(out, i18n.T("cli.vm.sent_acpi", "vmid", config.FormatVMID(inst.VMID), "pid", pid))
				if waitForExit(pid, timeout) {
					cleanupRunFiles(paths, inst.VMID)
					fmt.Fprintln(out, i18n.T("cli.vm.stopped_cleanly", "vmid", config.FormatVMID(inst.VMID)))
					return nil
				}
			}
		}
	}

	fmt.Fprintln(out, i18n.T("cli.vm.sending_sigterm", "vmid", config.FormatVMID(inst.VMID), "pid", pid))
	_ = syscall.Kill(pid, syscall.SIGTERM)
	if waitForExit(pid, timeout) {
		cleanupRunFiles(paths, inst.VMID)
		fmt.Fprintln(out, i18n.T("cli.vm.stopped", "vmid", config.FormatVMID(inst.VMID)))
		return nil
	}

	fmt.Fprintln(out, i18n.T("cli.vm.sending_sigkill", "vmid", config.FormatVMID(inst.VMID), "pid", pid))
	_ = syscall.Kill(pid, syscall.SIGKILL)
	_ = waitForExit(pid, 2*time.Second)
	cleanupRunFiles(paths, inst.VMID)
	fmt.Fprintln(out, i18n.T("cli.vm.force_terminated", "vmid", config.FormatVMID(inst.VMID)))
	return nil
}

// Reboot warm-reboots a running VM via QMP system_reset.
func Reboot(paths config.Paths, inst config.VMInstance, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}
	pid, st, running := GetRunningState(paths, inst, archCfg)
	if !running {
		return fmt.Errorf("VM %s (%s/%s) is not running", config.FormatVMID(inst.VMID), inst.Arch, inst.Profile)
	}
	qmpSock := st.QMPSocket
	if qmpSock == "" {
		qmpSock = qmpSocketPath(paths, inst.VMID)
	}
	if err := QMPReset(qmpSock, 2*time.Second); err != nil {
		return fmt.Errorf("QMP reboot failed for VM %s (PID %d): %w", config.FormatVMID(inst.VMID), pid, err)
	}
	fmt.Fprintln(out, i18n.T("cli.vm.sent_reboot", "vmid", config.FormatVMID(inst.VMID), "pid", pid))
	return nil
}

// Destroy permanently deletes the qcow2 disk, nvram.fd, and <vmid>.conf configuration of a stopped VM.
func Destroy(paths config.Paths, inst config.VMInstance, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, inst.Arch)
	if err != nil {
		return err
	}
	if pid, _, running := GetRunningState(paths, inst, archCfg); running {
		return fmt.Errorf("VM %s (%s/%s) is running (PID %d): stop it first with 'sudo lab stop %s'",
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
			return fmt.Errorf("remove %s: %w", cp, err)
		}
	}

	if strings.TrimSpace(inst.Dir) != "" {
		if err := os.RemoveAll(inst.Dir); err != nil {
			return fmt.Errorf("remove %s: %w", inst.Dir, err)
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
	fmt.Fprintln(out, i18n.T("cli.vm.destroyed",
		"vmid", config.FormatVMID(inst.VMID),
		"arch", inst.Arch,
		"profile", inst.Profile,
		"target", targetDesc,
	))
	return nil
}

// List returns the full status of all configured VMs, sorted by ascending VMID.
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

// ListISOs scans the configured ISO directory (e.g. /var/lib/vz/template/iso) and lists .iso files.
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

// FormatVirtViewerVV builds the INI .vv payload for remote-viewer (used by both GET /api/vms/{vmid}/spice and lab connect).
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
		return "", fmt.Errorf("create temporary .vv file: %w", err)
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

// BuildConnectArgv prepares the binary and arguments for SPICE viewer (.vv) or SSH connections.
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
			return "", nil, fmt.Errorf("'ssh' client not found in PATH (install 'openssh-client' with 'sudo lab setup'): %w", err)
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
			return "", nil, fmt.Errorf("'remote-viewer' client not found; install 'virt-viewer' with 'sudo lab setup': %w", err)
		}
		return p, []string{"remote-viewer", vvFilePath}, nil
	}
}

// Connect launches the SPICE graphical viewer via .vv file (default) or the SSH client by replacing the current process.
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
		fmt.Fprintln(out, i18n.T("cli.vm.connecting_ssh",
			"vmid", config.FormatVMID(inst.VMID),
			"arch", inst.Arch,
			"profile", inst.Profile,
			"port", inst.SSHPort,
		))
	} else {
		fmt.Fprintln(out, i18n.T("cli.vm.opening_spice",
			"vmid", config.FormatVMID(inst.VMID),
			"arch", inst.Arch,
			"profile", inst.Profile,
			"host", inst.SpiceHost,
			"port", inst.SpicePort,
		))
	}

	execFn := opts.ExecFunc
	if execFn == nil {
		execFn = syscall.Exec
	}
	return execFn(binPath, argv, os.Environ())
}

// ReadLogs returns the last maxLines lines from the VM serial log (run/<vmid>.log).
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

// FormatBytes formats a byte count into a human-readable string (KiB, MiB, GiB).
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
		return fmt.Errorf("'qemu-img' not found (install 'qemu-utils' with 'sudo lab setup')")
	}

	cmd := exec.Command(qemuImg, "create", "-f", "qcow2", diskPath, size)
	if useRuntimeEnv {
		cmd.Env = BuildRuntimeEnv(os.Environ(), RuntimeLibraryPath(paths.RuntimeDir), "")
	}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("qemu-img create failed: %w", err)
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
