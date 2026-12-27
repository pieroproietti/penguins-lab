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
	// MaxVMID è il valore massimo consentito (1-99, per non sovrapporsi al range 100+ di Proxmox VE).
	MaxVMID = 99
)

// VMConfig rappresenta i metadati persistenti della singola istanza VM in vms/<arch>/<profilo>/vm.yaml.
type VMConfig struct {
	VMID    int    `yaml:"vmid"`
	Arch    string `yaml:"arch,omitempty"`
	Profile string `yaml:"profile,omitempty"`
}

// VMInstance descrive una VM configurata e risolta su disco con il relativo VMID.
type VMInstance struct {
	VMID       int
	Arch       string
	Profile    string
	Dir        string
	ConfigPath string
	HasDisk    bool
}

// ValidateVMID verifica che il vmid sia compreso nell'intervallo valido 1-99.
func ValidateVMID(id int) error {
	if id < MinVMID || id > MaxVMID {
		return fmt.Errorf("vmid %d non valido: deve essere compreso tra %02d e %02d (il range 100+ è riservato a Proxmox VE)", id, MinVMID, MaxVMID)
	}
	return nil
}

// FormatVMID formatta un vmid valido a due cifre con zero iniziale (es. 1 -> "01", 40 -> "40").
func FormatVMID(id int) string {
	if id <= 0 {
		return "-"
	}
	return fmt.Sprintf("%02d", id)
}

// ParseVMIDArg rileva se un argomento CLI è un identificativo numerico (es. "1", "01", "40")
// e ne valida l'appartenenza al range 1-99. Se l'argomento non è numerico (es. "amd64"), restituisce isVMID=false.
func ParseVMIDArg(arg string) (id int, isVMID bool, err error) {
	s := strings.TrimSpace(arg)
	if !isNumericToken(s) {
		return 0, false, nil
	}
	n, convErr := strconv.Atoi(s)
	if convErr != nil {
		return 0, true, fmt.Errorf("vmid %q non valido: deve essere un intero tra %02d e %02d", arg, MinVMID, MaxVMID)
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

// ArchVMIDRange restituisce il range di auto-assegnazione del VMID per l'architettura indicata.
func ArchVMIDRange(arch string) (minID, maxID int) {
	switch NormalizeArch(arch) {
	case "amd64":
		return 1, 19
	case "arm64":
		return 20, 39
	case "riscv64":
		return 40, 59
	case "loongarch64":
		return 60, 79
	default:
		return 80, 99
	}
}

// VMConfigPath restituisce il percorso di vm.yaml per una coppia <arch>/<profilo>.
func VMConfigPath(paths Paths, arch, profile string) string {
	return filepath.Join(paths.VMsDir, arch, profile, "vm.yaml")
}

// SaveVMConfig valida e salva la configurazione vm.yaml della VM.
func SaveVMConfig(cfgPath string, cfg VMConfig) error {
	if err := ValidateVMID(cfg.VMID); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o775); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, data, 0o664)
}

// LoadAllVMs scansiona tutte le VM in vms/<arch>/<profilo>/, valida range (1-99) e univocità dei vmid,
// e assegna/persiste automaticamente un vmid alle eventuali VM legacy già presenti su disco prive di vm.yaml.
func LoadAllVMs(paths Paths) ([]VMInstance, error) {
	archEntries, err := os.ReadDir(paths.VMsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("lettura %s: %w", paths.VMsDir, err)
	}

	var archNames []string
	for _, e := range archEntries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			archNames = append(archNames, e.Name())
		}
	}
	sortArchsByVMIDRange(archNames)

	type pendingLegacy struct {
		arch       string
		profile    string
		vmDir      string
		cfgPath    string
		hasDisk    bool
		prefProfID int
	}

	byID := make(map[int]VMInstance)
	var instances []VMInstance
	var legacyList []pendingLegacy

	for _, archName := range archNames {
		archDir := filepath.Join(paths.VMsDir, archName)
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

			hasDisk := isRegularFile(diskPath)
			hasVars := isRegularFile(varsPath)
			hasCfg := isRegularFile(cfgPath)

			if !hasCfg && !hasDisk && !hasVars {
				continue
			}

			if hasCfg {
				raw, err := os.ReadFile(cfgPath)
				if err != nil {
					return nil, fmt.Errorf("lettura %s: %w", cfgPath, err)
				}
				var vmCfg VMConfig
				if err := yaml.Unmarshal(raw, &vmCfg); err != nil {
					return nil, fmt.Errorf("parsing %s: %w", cfgPath, err)
				}
				if err := ValidateVMID(vmCfg.VMID); err != nil {
					return nil, fmt.Errorf("%s (%s/%s): %w", cfgPath, archName, profName, err)
				}
				if prev, dup := byID[vmCfg.VMID]; dup {
					return nil, fmt.Errorf("vmid %s duplicato: assegnato sia a '%s/%s' che a '%s/%s'",
						FormatVMID(vmCfg.VMID), prev.Arch, prev.Profile, archName, profName)
				}
				inst := VMInstance{
					VMID:       vmCfg.VMID,
					Arch:       archName,
					Profile:    profName,
					Dir:        vmDir,
					ConfigPath: cfgPath,
					HasDisk:    hasDisk,
				}
				byID[vmCfg.VMID] = inst
				instances = append(instances, inst)
				continue
			}

			prefID := 0
			if profCfg, err := LoadProfile(paths, profName); err == nil && profCfg.VMID > 0 {
				prefID = profCfg.VMID
			}
			legacyList = append(legacyList, pendingLegacy{
				arch:       archName,
				profile:    profName,
				vmDir:      vmDir,
				cfgPath:    cfgPath,
				hasDisk:    hasDisk,
				prefProfID: prefID,
			})
		}
	}

	// Auto-assegna e salva vm.yaml per eventuali VM esistenti create prima dell'introduzione di vmid
	for _, leg := range legacyList {
		assigned := 0
		if leg.prefProfID > 0 {
			if _, taken := byID[leg.prefProfID]; !taken {
				assigned = leg.prefProfID
			}
		}
		if assigned == 0 {
			id, err := nextFreeVMIDInRange(leg.arch, byID)
			if err != nil {
				return nil, err
			}
			assigned = id
		}
		vmCfg := VMConfig{
			VMID:    assigned,
			Arch:    leg.arch,
			Profile: leg.profile,
		}
		if err := SaveVMConfig(leg.cfgPath, vmCfg); err != nil {
			return nil, fmt.Errorf("salvataggio %s: %w", leg.cfgPath, err)
		}
		inst := VMInstance{
			VMID:       assigned,
			Arch:       leg.arch,
			Profile:    leg.profile,
			Dir:        leg.vmDir,
			ConfigPath: leg.cfgPath,
			HasDisk:    leg.hasDisk,
		}
		byID[assigned] = inst
		instances = append(instances, inst)
	}

	sort.Slice(instances, func(i, j int) bool {
		return instances[i].VMID < instances[j].VMID
	})
	return instances, nil
}

// PlanVMID valida e determina il VMID per <arch>/<profilo> senza scrivere file su disco.
// Restituisce (vmid, isNewOrUpdated, error).
func PlanVMID(paths Paths, arch, profile string, explicitVMID int) (int, bool, error) {
	archCfg, err := LoadArch(paths, arch)
	if err != nil {
		return 0, false, err
	}
	profCfg, err := LoadProfile(paths, profile)
	if err != nil {
		return 0, false, err
	}
	if explicitVMID != 0 {
		if err := ValidateVMID(explicitVMID); err != nil {
			return 0, false, err
		}
	}

	instances, err := LoadAllVMs(paths)
	if err != nil {
		return 0, false, err
	}

	byID := make(map[int]VMInstance, len(instances))
	var existing *VMInstance
	for i := range instances {
		inst := instances[i]
		byID[inst.VMID] = inst
		if inst.Arch == archCfg.Name && inst.Profile == profCfg.Name {
			existing = &instances[i]
		}
	}

	if existing != nil {
		if explicitVMID == 0 || explicitVMID == existing.VMID {
			return existing.VMID, false, nil
		}
		if other, taken := byID[explicitVMID]; taken {
			return 0, false, fmt.Errorf("vmid %s già utilizzato da '%s/%s'",
				FormatVMID(explicitVMID), other.Arch, other.Profile)
		}
		return explicitVMID, true, nil
	}

	targetID := explicitVMID
	if targetID == 0 && profCfg.VMID != 0 {
		targetID = profCfg.VMID
	}
	if targetID != 0 {
		if other, taken := byID[targetID]; taken {
			return 0, false, fmt.Errorf("vmid %s già utilizzato da '%s/%s'",
				FormatVMID(targetID), other.Arch, other.Profile)
		}
		return targetID, true, nil
	}

	freeID, err := nextFreeVMIDInRange(archCfg.Name, byID)
	if err != nil {
		return 0, false, err
	}
	return freeID, true, nil
}

// EnsureVM assegna (o aggiorna/conferma) il VMID per <arch>/<profilo> e persiste vms/<arch>/<profilo>/vm.yaml.
func EnsureVM(paths Paths, arch, profile string, explicitVMID int) (VMInstance, bool, error) {
	archCfg, err := LoadArch(paths, arch)
	if err != nil {
		return VMInstance{}, false, err
	}
	profCfg, err := LoadProfile(paths, profile)
	if err != nil {
		return VMInstance{}, false, err
	}

	vmid, changed, err := PlanVMID(paths, archCfg.Name, profCfg.Name, explicitVMID)
	if err != nil {
		return VMInstance{}, false, err
	}

	vmDir := filepath.Join(paths.VMsDir, archCfg.Name, profCfg.Name)
	cfgPath := filepath.Join(vmDir, "vm.yaml")
	if changed || !isRegularFile(cfgPath) {
		if err := SaveVMConfig(cfgPath, VMConfig{
			VMID:    vmid,
			Arch:    archCfg.Name,
			Profile: profCfg.Name,
		}); err != nil {
			return VMInstance{}, false, err
		}
	}

	return VMInstance{
		VMID:       vmid,
		Arch:       archCfg.Name,
		Profile:    profCfg.Name,
		Dir:        vmDir,
		ConfigPath: cfgPath,
		HasDisk:    isRegularFile(filepath.Join(vmDir, "disk.qcow2")),
	}, changed, nil
}

// ResolveVMID cerca una VM configurata tramite il suo vmid numerico (1-99).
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
	return VMInstance{}, fmt.Errorf("nessuna VM configurata con vmid %s (controlla './lab status' o inizializzala con './lab init <arch> [profilo]')", FormatVMID(vmid))
}

// SortArchsByRange ordina i nomi delle architetture in base al range crescente di VMID (amd64, arm64, riscv64, loongarch64, altre).
func SortArchsByRange(archs []string) {
	sortArchsByVMIDRange(archs)
}

func sortArchsByVMIDRange(archs []string) {
	sort.Slice(archs, func(i, j int) bool {
		minI, _ := ArchVMIDRange(archs[i])
		minJ, _ := ArchVMIDRange(archs[j])
		if minI != minJ {
			return minI < minJ
		}
		return archs[i] < archs[j]
	})
}

func nextFreeVMIDInRange(arch string, taken map[int]VMInstance) (int, error) {
	minID, maxID := ArchVMIDRange(arch)
	for id := minID; id <= maxID; id++ {
		if _, used := taken[id]; !used {
			return id, nil
		}
	}
	return 0, fmt.Errorf("nessun vmid libero nel range %02d-%02d per l'architettura '%s'", minID, maxID, arch)
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
