package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// MinVMID è il valore minimo consentito per una VM in penguins-lab.
	MinVMID = 1
	// MaxVMID è il valore massimo consentito (01–99, separato dal range 100+ di Proxmox VE).
	MaxVMID = 99
)

// VMConfig rappresenta i metadati persistenti in vms/<arch>/<profile>/vm.yaml.
type VMConfig struct {
	VMID          int    `yaml:"vmid"`
	Arch          string `yaml:"arch"`
	Profile       string `yaml:"profile"`
	SMP           int    `yaml:"smp,omitempty"`
	RAM           string `yaml:"ram,omitempty"`
	DiskSize      string `yaml:"disk_size,omitempty"`
	SSHPort       int    `yaml:"ssh_port,omitempty"`
	SpicePort     int    `yaml:"spice_port,omitempty"`
	SSHUser       string `yaml:"ssh_user,omitempty"`
	SSHBind       string `yaml:"ssh_bind,omitempty"`
	SpiceHost     string `yaml:"spice_host,omitempty"`
	Keymap        string `yaml:"keymap,omitempty"`
	DisplayRes    string `yaml:"display_res,omitempty"`
	DisplayDevice string `yaml:"display_device,omitempty"`
	ISO           string `yaml:"iso,omitempty"`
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
	if cfg.SMP <= 0 {
		cfg.SMP = DefaultSMP
	}
	if strings.TrimSpace(cfg.RAM) == "" {
		cfg.RAM = DefaultRAM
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
}

// SaveVMConfig valida e persiste vm.yaml nella cartella della VM.
func SaveVMConfig(cfgPath string, cfg VMConfig) error {
	if err := ValidateVMID(cfg.VMID); err != nil {
		return err
	}
	if err := ValidateProfile(cfg.Profile); err != nil {
		return err
	}
	cfg.Arch = NormalizeArch(cfg.Arch)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o775); err != nil {
		return err
	}
	persisted := VMConfig{
		VMID:          cfg.VMID,
		Arch:          cfg.Arch,
		Profile:       cfg.Profile,
		SMP:           cfg.SMP,
		RAM:           cfg.RAM,
		DiskSize:      cfg.DiskSize,
		SSHPort:       cfg.SSHPort,
		SpicePort:     cfg.SpicePort,
		SSHUser:       cfg.SSHUser,
		DisplayDevice: cfg.DisplayDevice,
		ISO:           cfg.ISO,
	}
	data, err := yaml.Marshal(persisted)
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, data, 0o664)
}

// LoadAllVMs scansiona vms/<arch>/<profile>/, valida range 01–99 e univocità dei VMID,
// e restituisce tutte le VM ordinate per VMID crescente.
func LoadAllVMs(paths Paths) ([]VMInstance, error) {
	archEntries, err := os.ReadDir(paths.VMsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("lettura %s: %w", paths.VMsDir, err)
	}

	var dirNames []string
	for _, e := range archEntries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirNames = append(dirNames, e.Name())
		}
	}
	SortArchsByRange(dirNames)

	type legacyEntry struct {
		arch     string
		profile  string
		vmDir    string
		cfgPath  string
		diskPath string
		varsPath string
		hasDisk  bool
		hasVars  bool
	}

	byID := make(map[int]VMInstance)
	byKey := make(map[string]VMInstance)
	var instances []VMInstance
	var legacies []legacyEntry

	for _, rawArch := range dirNames {
		normArch := NormalizeArch(rawArch)
		archDir := filepath.Join(paths.VMsDir, rawArch)
		profEntries, err := os.ReadDir(archDir)
		if err != nil {
			continue
		}
		var profNames []string
		for _, pe := range profEntries {
			if pe.IsDir() && !strings.HasPrefix(pe.Name(), ".") {
				profNames = append(profNames, pe.Name())
			}
		}
		sort.Strings(profNames)

		for _, profName := range profNames {
			vmDir := filepath.Join(archDir, profName)
			cfgPath := filepath.Join(vmDir, "vm.yaml")
			diskPath := filepath.Join(vmDir, "disk.qcow2")
			varsPath := filepath.Join(vmDir, "vars.fd")

			hasCfg := isRegularFile(cfgPath)
			hasDisk := isRegularFile(diskPath)
			hasVars := isRegularFile(varsPath)

			if !hasCfg && !hasDisk && !hasVars {
				continue
			}

			key := normArch + "/" + profName
			if prevKey, exists := byKey[key]; exists {
				return nil, fmt.Errorf("VM duplicata per %s (%s e %s)", key, prevKey.Dir, vmDir)
			}

			if !hasCfg {
				legacies = append(legacies, legacyEntry{
					arch:     normArch,
					profile:  profName,
					vmDir:    vmDir,
					cfgPath:  cfgPath,
					diskPath: diskPath,
					varsPath: varsPath,
					hasDisk:  hasDisk,
					hasVars:  hasVars,
				})
				continue
			}

			raw, err := os.ReadFile(cfgPath)
			if err != nil {
				return nil, fmt.Errorf("lettura %s: %w", cfgPath, err)
			}
			var vmCfg VMConfig
			if err := yaml.Unmarshal(raw, &vmCfg); err != nil {
				return nil, fmt.Errorf("parsing %s: %w", cfgPath, err)
			}
			if err := ValidateVMID(vmCfg.VMID); err != nil {
				return nil, fmt.Errorf("%s (%s/%s): %w", cfgPath, normArch, profName, err)
			}
			if prev, dup := byID[vmCfg.VMID]; dup {
				return nil, fmt.Errorf("vmid %s duplicato: assegnato sia a '%s/%s' sia a '%s/%s'",
					FormatVMID(vmCfg.VMID), prev.Arch, prev.Profile, normArch, profName)
			}

			vmCfg.Arch = normArch
			vmCfg.Profile = profName
			ApplyVMDefaults(&vmCfg)

			inst := VMInstance{
				VMConfig:   vmCfg,
				Dir:        vmDir,
				ConfigPath: cfgPath,
				DiskPath:   diskPath,
				VarsPath:   varsPath,
				HasDisk:    hasDisk,
				HasNVRAM:   hasVars,
			}
			byID[inst.VMID] = inst
			byKey[key] = inst
			instances = append(instances, inst)
		}
	}

	for _, leg := range legacies {
		id, err := nextFreeVMIDInRange(leg.arch, byID)
		if err != nil {
			return nil, err
		}
		vmCfg := VMConfig{
			VMID:    id,
			Arch:    leg.arch,
			Profile: leg.profile,
		}
		ApplyVMDefaults(&vmCfg)
		if err := SaveVMConfig(leg.cfgPath, vmCfg); err != nil {
			return nil, fmt.Errorf("salvataggio %s: %w", leg.cfgPath, err)
		}
		inst := VMInstance{
			VMConfig:   vmCfg,
			Dir:        leg.vmDir,
			ConfigPath: leg.cfgPath,
			DiskPath:   leg.diskPath,
			VarsPath:   leg.varsPath,
			HasDisk:    leg.hasDisk,
			HasNVRAM:   leg.hasVars,
		}
		byID[id] = inst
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
