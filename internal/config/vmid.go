package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	// MinVMID is the minimum allowed VMID in penguins-lab.
	MinVMID = 1
	// MaxVMID is the maximum allowed VMID (01–99, kept separate from Proxmox VE's 100+ range).
	MaxVMID = 99
)

// VMConfig represents persistent VM configuration stored in `<data_dir>/qemu-server/<vmid>.conf`
// using Proxmox VE-style `key: value` syntax (`/etc/pve/local/qemu-server/<vmid>.conf`).
type VMConfig struct {
	VMID          int
	Arch          string
	Profile       string
	Cores         int
	Sockets       int
	SMP           int
	MemoryMB      int
	RAM           string
	CPU           string
	Bios          string
	Boot          string
	SCSIHW        string
	Net0          string
	OSType        string
	VGA           string
	DiskSize      string
	DiskVol       string
	SSHPort       int
	SpicePort     int
	SSHUser       string
	SSHBind       string
	SpiceHost     string
	Keymap        string
	DisplayRes    string
	DisplayDevice string
	ISO           string
	ExtraConf     map[string]string
}

// VMInstance describes a resolved on-disk VM with all effective parameters.
type VMInstance struct {
	VMConfig
	Dir        string
	ConfigPath string
	DiskPath   string
	VarsPath   string
	HasDisk    bool
	HasNVRAM   bool
}

// DefaultSSHPort computes the deterministic, collision-free host SSH port for the VMID (2201–2299).
func DefaultSSHPort(vmid int) int {
	return 2200 + vmid
}

// DefaultSpicePort computes the deterministic, collision-free SPICE port for the VMID (5901–5999).
func DefaultSpicePort(vmid int) int {
	return 5900 + vmid
}

// ValidateVMID checks that the VMID falls within the 01–99 range reserved for penguins-lab.
func ValidateVMID(id int) error {
	if id < MinVMID || id > MaxVMID {
		return fmt.Errorf("vmid %d out of range: allowed %02d–%02d (100+ reserved for Proxmox VE)", id, MinVMID, MaxVMID)
	}
	return nil
}

// FormatVMID formats a VMID as a two-digit string (%02d).
func FormatVMID(id int) string {
	if id < MinVMID || id > MaxVMID {
		return "--"
	}
	return fmt.Sprintf("%02d", id)
}

// ParseVMIDArg detects whether a token is numeric (e.g. "10", "01", "-3", "100") and validates the 01–99 range.
// If the token is non-numeric (e.g. "amd64"), it returns isVMID=false and err=nil.
func ParseVMIDArg(arg string) (id int, isVMID bool, err error) {
	s := strings.TrimSpace(arg)
	if !isNumericToken(s) {
		return 0, false, nil
	}
	n, convErr := strconv.Atoi(s)
	if convErr != nil {
		return 0, true, fmt.Errorf("invalid vmid %q: expected integer %02d–%02d", arg, MinVMID, MaxVMID)
	}
	if err := ValidateVMID(n); err != nil {
		return 0, true, err
	}
	return n, true, nil
}

func isNumericToken(s string) bool {
	if s == "" {
		return false
	}
	start := 0
	if s[0] == '+' || s[0] == '-' {
		if len(s) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ArchVMIDRange returns the default VMID range for each architecture:
// 10–19 amd64, 20–29 arm64, 30–39 loong64 (loongarch64), 40–49 riscv64.
func ArchVMIDRange(arch string) (minID, maxID int) {
	switch NormalizeArch(arch) {
	case "amd64":
		return 10, 19
	case "arm64":
		return 20, 29
	case "loong64":
		return 30, 39
	case "riscv64":
		return 40, 49
	default:
		return 50, 99
	}
}

// SortArchsByRange sorts architecture names by their VMID range order (amd64, arm64, loong64, riscv64).
func SortArchsByRange(archs []string) {
	sort.Slice(archs, func(i, j int) bool {
		minI, _ := ArchVMIDRange(archs[i])
		minJ, _ := ArchVMIDRange(archs[j])
		if minI != minJ {
			return minI < minJ
		}
		return archs[i] < archs[j]
	})
}

// ApplyVMDefaults fills missing optional values in VMConfig.
func ApplyVMDefaults(cfg *VMConfig) {
	cfg.Arch = NormalizeArch(cfg.Arch)
	cfg.Profile = strings.TrimSpace(cfg.Profile)

	if cfg.Sockets <= 0 {
		cfg.Sockets = 1
	}
	if cfg.SMP <= 0 {
		if cfg.Cores > 0 {
			cfg.SMP = cfg.Cores * cfg.Sockets
		} else {
			cfg.SMP = DefaultSMP
		}
	}
	if cfg.Cores <= 0 || cfg.Cores*cfg.Sockets != cfg.SMP {
		if cfg.Sockets > 1 && cfg.SMP%cfg.Sockets == 0 {
			cfg.Cores = cfg.SMP / cfg.Sockets
		} else {
			cfg.Sockets = 1
			cfg.Cores = cfg.SMP
		}
	}

	if strings.TrimSpace(cfg.RAM) == "" {
		if cfg.MemoryMB > 0 {
			cfg.RAM = FormatMemoryHuman(cfg.MemoryMB)
		} else {
			cfg.RAM = DefaultRAM
		}
	}
	if cfg.MemoryMB <= 0 {
		if mb, err := ParseMemoryMB(cfg.RAM); err == nil && mb > 0 {
			cfg.MemoryMB = mb
		} else {
			cfg.MemoryMB = 4096
		}
	}

	if strings.TrimSpace(cfg.Bios) == "" {
		cfg.Bios = "ovmf"
	}
	if strings.TrimSpace(cfg.Boot) == "" {
		cfg.Boot = "order=ide2;scsi0"
	}
	if strings.TrimSpace(cfg.CPU) == "" && cfg.Arch != "" {
		cfg.CPU = DefaultPVECPU(cfg.Arch)
	}
	if strings.TrimSpace(cfg.SCSIHW) == "" {
		cfg.SCSIHW = "virtio-scsi-pci"
	}
	if strings.TrimSpace(cfg.Net0) == "" {
		cfg.Net0 = "virtio,mode=user"
	}
	if strings.TrimSpace(cfg.OSType) == "" {
		cfg.OSType = "l26"
	}
	if strings.TrimSpace(cfg.DiskSize) == "" {
		cfg.DiskSize = DefaultDiskSize
	}
	if cfg.SSHPort <= 0 && cfg.VMID >= MinVMID && cfg.VMID <= MaxVMID {
		cfg.SSHPort = DefaultSSHPort(cfg.VMID)
	}
	if cfg.SpicePort <= 0 && cfg.VMID >= MinVMID && cfg.VMID <= MaxVMID {
		cfg.SpicePort = DefaultSpicePort(cfg.VMID)
	}
	if strings.TrimSpace(cfg.SSHUser) == "" {
		cfg.SSHUser = DefaultSSHUser
	}
	if strings.TrimSpace(cfg.SSHBind) == "" {
		cfg.SSHBind = DefaultSSHBind
	}
	if strings.TrimSpace(cfg.SpiceHost) == "" {
		cfg.SpiceHost = DefaultSpiceHost
	}
	if strings.TrimSpace(cfg.Keymap) == "" {
		cfg.Keymap = DefaultKeymap
	}
	if strings.TrimSpace(cfg.DisplayRes) == "" {
		cfg.DisplayRes = DefaultDisplayRes
	}
	if strings.TrimSpace(cfg.DisplayDevice) == "" {
		cfg.DisplayDevice = DefaultDisplayDevice
	}
	if strings.TrimSpace(cfg.VGA) == "" {
		cfg.VGA = formatPVEVGA("", cfg.DisplayDevice)
	}
}

// SaveVMConfig validates and persists configuration in Proxmox VE `<vmid>.conf` format (`key: value`,
// sorted alphabetically by key).
func SaveVMConfig(cfgPath string, cfg VMConfig) error {
	content, err := FormatPVEConf(cfg)
	if err != nil {
		return err
	}
	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o755)
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Chmod(cfgPath, 0o644)
}

// LoadAllVMs reads `<data_dir>/qemu-server/<vmid>.conf`, validates 01–99 range and uniqueness,
// and returns all VMs sorted by ascending VMID.
func LoadAllVMs(paths Paths) ([]VMInstance, error) {
	qemuServerDir := paths.QemuServerDir
	if qemuServerDir == "" && paths.LabDir != "" {
		qemuServerDir = filepath.Join(paths.LabDir, "qemu-server")
	}

	confEntries, err := os.ReadDir(qemuServerDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", qemuServerDir, err)
	}

	var confNames []string
	for _, e := range confEntries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".conf") {
			confNames = append(confNames, e.Name())
		}
	}
	sort.Strings(confNames)

	byID := make(map[int]VMInstance, len(confNames))
	byKey := make(map[string]VMInstance, len(confNames))
	instances := make([]VMInstance, 0, len(confNames))

	for _, fname := range confNames {
		stem := strings.TrimSuffix(fname, ".conf")
		vmid, isID, idErr := ParseVMIDArg(stem)
		if idErr != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(qemuServerDir, fname), idErr)
		}
		if !isID {
			continue
		}

		confPath := filepath.Join(qemuServerDir, fname)
		if prev, dup := byID[vmid]; dup {
			return nil, fmt.Errorf("duplicate vmid %s in qemu-server (%s and %s)",
				FormatVMID(vmid), filepath.Base(prev.ConfigPath), fname)
		}

		raw, err := os.ReadFile(confPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", confPath, err)
		}
		vmCfg, err := ParsePVEConf(vmid, raw)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", confPath, err)
		}

		key := vmCfg.Arch + "/" + vmCfg.Profile
		if prevKey, exists := byKey[key]; exists {
			return nil, fmt.Errorf("duplicate VM for %s (vmid %s and vmid %s)",
				key, FormatVMID(prevKey.VMID), FormatVMID(vmid))
		}

		vmDir := VMStorageDir(paths, vmid)
		diskPath := resolveDiskPathFromConf(paths, vmid, vmCfg.DiskVol)
		varsPath := filepath.Join(vmDir, "nvram.fd")

		inst := VMInstance{
			VMConfig:   vmCfg,
			Dir:        vmDir,
			ConfigPath: confPath,
			DiskPath:   diskPath,
			VarsPath:   varsPath,
			HasDisk:    isRegularFile(diskPath),
			HasNVRAM:   isRegularFile(varsPath),
		}
		byID[vmid] = inst
		byKey[key] = inst
		instances = append(instances, inst)
	}

	sort.Slice(instances, func(i, j int) bool {
		return instances[i].VMID < instances[j].VMID
	})
	return instances, nil
}

// AllocateVMID validates an explicit VMID or auto-assigns the first free VMID in the architecture's range.
// When profile is empty, the caller may default the VM name to DefaultVMName(vmid) ("vm-<vmid>").
func AllocateVMID(paths Paths, arch, profile string, explicitVMID int) (int, error) {
	archCfg, err := LoadArch(paths, arch)
	if err != nil {
		return 0, err
	}
	cleanProfile := strings.TrimSpace(profile)
	if cleanProfile != "" {
		if err := ValidateProfile(cleanProfile); err != nil {
			return 0, err
		}
	}
	if explicitVMID != 0 {
		if err := ValidateVMID(explicitVMID); err != nil {
			return 0, err
		}
	}

	instances, err := LoadAllVMs(paths)
	if err != nil {
		return 0, err
	}

	byID := make(map[int]VMInstance, len(instances))
	for _, inst := range instances {
		byID[inst.VMID] = inst
		if cleanProfile != "" && inst.Arch == archCfg.Name && inst.Profile == cleanProfile {
			return 0, fmt.Errorf("VM '%s/%s' already exists with vmid %s", inst.Arch, inst.Profile, FormatVMID(inst.VMID))
		}
	}

	var chosenID int
	if explicitVMID != 0 {
		if prev, used := byID[explicitVMID]; used {
			return 0, fmt.Errorf("vmid %s is already used by '%s/%s'", FormatVMID(explicitVMID), prev.Arch, prev.Profile)
		}
		chosenID = explicitVMID
	} else {
		chosenID, err = nextFreeVMIDInRange(archCfg.Name, byID)
		if err != nil {
			return 0, err
		}
	}

	if cleanProfile == "" {
		defName := DefaultVMName(chosenID)
		for _, inst := range instances {
			if inst.Arch == archCfg.Name && inst.Profile == defName {
				return 0, fmt.Errorf("default VM name %q is already used by vmid %s; specify an explicit name", defName, FormatVMID(inst.VMID))
			}
		}
	}
	return chosenID, nil
}

// ResolveVMID locates an existing VM by its numeric VMID (01–99).
func ResolveVMID(paths Paths, vmid int) (VMInstance, error) {
	if err := ValidateVMID(vmid); err != nil {
		return VMInstance{}, err
	}
	instances, err := LoadAllVMs(paths)
	if err != nil {
		return VMInstance{}, err
	}
	for _, inst := range instances {
		if inst.VMID == vmid {
			return inst, nil
		}
	}
	return VMInstance{}, fmt.Errorf("no VM found with vmid %s", FormatVMID(vmid))
}

// ResolveArchProfile locates an existing VM by <arch> (or alias) and <profile>.
func ResolveArchProfile(paths Paths, arch, profile string) (VMInstance, error) {
	archCfg, err := LoadArch(paths, arch)
	if err != nil {
		return VMInstance{}, err
	}
	if err := ValidateProfile(profile); err != nil {
		return VMInstance{}, err
	}
	instances, err := LoadAllVMs(paths)
	if err != nil {
		return VMInstance{}, err
	}
	for _, inst := range instances {
		if inst.Arch == archCfg.Name && inst.Profile == profile {
			return inst, nil
		}
	}
	return VMInstance{}, fmt.Errorf("no VM found for '%s/%s' (create it with 'lab create %s %s')",
		archCfg.Name, profile, archCfg.Name, profile)
}

// ResolveTarget accepts either `<vmid>` (1 token) or `<arch> <profile>` (2 tokens) from args
// and returns the resolved VMInstance along with any remaining arguments.
func ResolveTarget(paths Paths, args []string) (VMInstance, []string, error) {
	if len(args) == 0 {
		return VMInstance{}, nil, fmt.Errorf("specify <vmid> or <arch> <profile>")
	}
	if id, isVMID, err := ParseVMIDArg(args[0]); err != nil {
		return VMInstance{}, nil, err
	} else if isVMID {
		inst, err := ResolveVMID(paths, id)
		if err != nil {
			return VMInstance{}, nil, err
		}
		return inst, args[1:], nil
	}

	if len(args) < 2 {
		return VMInstance{}, nil, fmt.Errorf("specify the profile for architecture %q (e.g. '%s test') or pass <vmid>", args[0], args[0])
	}
	inst, err := ResolveArchProfile(paths, args[0], args[1])
	if err != nil {
		return VMInstance{}, nil, err
	}
	return inst, args[2:], nil
}

func nextFreeVMIDInRange(arch string, taken map[int]VMInstance) (int, error) {
	minID, maxID := ArchVMIDRange(arch)
	for id := minID; id <= maxID; id++ {
		if _, used := taken[id]; !used {
			return id, nil
		}
	}
	return 0, fmt.Errorf("no free vmid in range %02d–%02d for '%s'", minID, maxID, arch)
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
