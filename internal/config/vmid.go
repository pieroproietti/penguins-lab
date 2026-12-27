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
	// MinVMID è il valore minimo consentito per una VM in penguins-lab.
	MinVMID = 1
	// MaxVMID è il valore massimo consentito (01–99, separato dal range 100+ di Proxmox VE).
	MaxVMID = 99
)

// VMConfig rappresenta la configurazione persistente di una VM in `<data_dir>/qemu-server/<vmid>.conf`
// nel formato `chiave: valore` stile Proxmox VE (`/etc/pve/local/qemu-server/<vmid>.conf`).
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

// VMInstance descrive una VM risolta su disco con tutti i parametri effettivi.
type VMInstance struct {
	VMConfig
	Dir        string
	ConfigPath string
	DiskPath   string
	VarsPath   string
	HasDisk    bool
	HasNVRAM   bool
}

// DefaultSSHPort calcola la porta SSH host deterministica e priva di collisioni per il VMID (2201–2299).
func DefaultSSHPort(vmid int) int {
	return 2200 + vmid
}

// DefaultSpicePort calcola la porta SPICE deterministica e priva di collisioni per il VMID (5901–5999).
func DefaultSpicePort(vmid int) int {
	return 5900 + vmid
}

// ValidateVMID verifica che il VMID appartenga al range 01–99 riservato a penguins-lab.
func ValidateVMID(id int) error {
	if id < MinVMID || id > MaxVMID {
		return fmt.Errorf("vmid %d fuori range: consentito %02d–%02d (100+ riservato a Proxmox VE)", id, MinVMID, MaxVMID)
	}
	return nil
}

// FormatVMID formatta un VMID a due cifre (%02d).
func FormatVMID(id int) string {
	if id < MinVMID || id > MaxVMID {
		return "--"
	}
	return fmt.Sprintf("%02d", id)
}

// ParseVMIDArg rileva se un token è numerico (es. "10", "01", "-3", "100") e ne valida il range 01–99.
// Se il token non è numerico (es. "amd64"), restituisce isVMID=false ed err=nil.
func ParseVMIDArg(arg string) (id int, isVMID bool, err error) {
	s := strings.TrimSpace(arg)
	if !isNumericToken(s) {
		return 0, false, nil
	}
	n, convErr := strconv.Atoi(s)
	if convErr != nil {
		return 0, true, fmt.Errorf("vmid %q non valido: atteso intero %02d–%02d", arg, MinVMID, MaxVMID)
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

// ArchVMIDRange restituisce la fascia VMID predefinita per ciascuna architettura:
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

// SortArchsByRange ordina i nomi architettura secondo l'ordine delle fasce VMID (amd64, arm64, loong64, riscv64).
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

// ApplyVMDefaults completa i valori opzionali mancanti in VMConfig.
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

// SaveVMConfig valida e persiste la configurazione in formato Proxmox VE `<vmid>.conf` (`chiave: valore`,
// chiavi ordinate alfabeticamente).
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

// LoadAllVMs legge `<data_dir>/qemu-server/<vmid>.conf`, valida range 01–99 e univocità,
// e restituisce tutte le VM ordinate per VMID crescente.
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
		return nil, fmt.Errorf("lettura %s: %w", qemuServerDir, err)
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
			return nil, fmt.Errorf("vmid %s duplicato in qemu-server (%s e %s)",
				FormatVMID(vmid), filepath.Base(prev.ConfigPath), fname)
		}

		raw, err := os.ReadFile(confPath)
		if err != nil {
			return nil, fmt.Errorf("lettura %s: %w", confPath, err)
		}
		vmCfg, err := ParsePVEConf(vmid, raw)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", confPath, err)
		}

		key := vmCfg.Arch + "/" + vmCfg.Profile
		if prevKey, exists := byKey[key]; exists {
			return nil, fmt.Errorf("VM duplicata per %s (vmid %s e vmid %s)",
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

// AllocateVMID valida o auto-assegna il primo VMID libero nel range dell'architettura per una nuova VM.
func AllocateVMID(paths Paths, arch, profile string, explicitVMID int) (int, error) {
	archCfg, err := LoadArch(paths, arch)
	if err != nil {
		return 0, err
	}
	if err := ValidateProfile(profile); err != nil {
		return 0, err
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
		if inst.Arch == archCfg.Name && inst.Profile == profile {
			return 0, fmt.Errorf("la VM '%s/%s' esiste già con vmid %s", inst.Arch, inst.Profile, FormatVMID(inst.VMID))
		}
	}

	if explicitVMID != 0 {
		if prev, used := byID[explicitVMID]; used {
			return 0, fmt.Errorf("vmid %s già utilizzato da '%s/%s'", FormatVMID(explicitVMID), prev.Arch, prev.Profile)
		}
		return explicitVMID, nil
	}

	return nextFreeVMIDInRange(archCfg.Name, byID)
}

// ResolveVMID individua una VM esistente tramite il suo VMID numerico (01–99).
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
	return VMInstance{}, fmt.Errorf("nessuna VM trovata con vmid %s", FormatVMID(vmid))
}

// ResolveArchProfile individua una VM esistente tramite <arch> (o suo alias) e <profilo>.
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
	return VMInstance{}, fmt.Errorf("nessuna VM trovata per '%s/%s' (creala con 'lab create %s %s')",
		archCfg.Name, profile, archCfg.Name, profile)
}

// ResolveTarget accetta sia `<vmid>` (1 token) sia `<arch> <profilo>` (2 token) dalla lista argomenti
// e restituisce la VMInstance risolta insieme agli eventuali argomenti residui.
func ResolveTarget(paths Paths, args []string) (VMInstance, []string, error) {
	if len(args) == 0 {
		return VMInstance{}, nil, fmt.Errorf("specifica <vmid> oppure <arch> <profilo>")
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
		return VMInstance{}, nil, fmt.Errorf("specifica il profilo per l'architettura %q (es. '%s test') oppure usa <vmid>", args[0], args[0])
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
	return 0, fmt.Errorf("nessun vmid libero nella fascia %02d–%02d per '%s'", minID, maxID, arch)
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
