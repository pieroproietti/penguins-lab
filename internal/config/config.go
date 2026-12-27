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

// Paths raccoglie i percorsi principali del laboratorio penguins-lab.
type Paths struct {
	LabDir      string
	ArchsDir    string
	ProfilesDir string
	RuntimeDir  string
	VMsDir      string
	RunDir      string
}

// NewPaths costruisce la struttura Paths a partire dalla root del progetto.
func NewPaths(labDir string) Paths {
	return Paths{
		LabDir:      labDir,
		ArchsDir:    filepath.Join(labDir, "archs"),
		ProfilesDir: filepath.Join(labDir, "profiles"),
		RuntimeDir:  filepath.Join(labDir, "runtime"),
		VMsDir:      filepath.Join(labDir, "vms"),
		RunDir:      filepath.Join(labDir, "run"),
	}
}

// FindLabDir individua la directory radice di penguins-lab (via env, path del binario o cwd).
func FindLabDir() (string, error) {
	if envDir := os.Getenv("PENGUINS_LAB_DIR"); envDir != "" {
		if abs, err := filepath.Abs(envDir); err == nil && isLabRoot(abs) {
			return abs, nil
		}
	}

	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		if isLabRoot(exeDir) {
			return exeDir, nil
		}
	}

	if cwd, err := os.Getwd(); err == nil {
		dir := cwd
		for {
			if isLabRoot(dir) {
				return dir, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}

	return "", fmt.Errorf("impossibile individuare la directory penguins-lab (directory 'archs/' e 'profiles/' non trovate)")
}

func isLabRoot(dir string) bool {
	archsInfo, err1 := os.Stat(filepath.Join(dir, "archs"))
	profsInfo, err2 := os.Stat(filepath.Join(dir, "profiles"))
	return err1 == nil && err2 == nil && archsInfo.IsDir() && profsInfo.IsDir()
}

// ExtraExtractFile descrive un file extra da copiare dall'estrazione .deb in runtime/.
type ExtraExtractFile struct {
	Src        string `yaml:"src"`
	Dest       string `yaml:"dest"`
	RemoveGlob string `yaml:"remove_glob,omitempty"`
}

// ArchConfig rappresenta la configurazione YAML di una singola architettura QEMU.
type ArchConfig struct {
	Name                      string             `yaml:"-"`
	Description               string             `yaml:"description"`
	QemuBin                   string             `yaml:"qemu_bin"`
	Machine                   string             `yaml:"machine"`
	KVMMachine                string             `yaml:"kvm_machine,omitempty"`
	CPU                       string             `yaml:"cpu"`
	HostArch                  string             `yaml:"host_arch,omitempty"`
	KVMCPU                    string             `yaml:"kvm_cpu,omitempty"`
	SSHPort                   int                `yaml:"ssh_port"`
	VNCDisplay                int                `yaml:"vnc_display"`
	CDROMBus                  string             `yaml:"cdrom_bus"`
	DisplayDevice             string             `yaml:"display_device,omitempty"`
	UEFICode                  string             `yaml:"uefi_code"`
	UEFIVarsTemplate          string             `yaml:"uefi_vars_template"`
	DebPackages               []string           `yaml:"deb_packages"`
	ExtractUEFICodeCandidates []string           `yaml:"extract_uefi_code_candidates"`
	ExtractUEFIVarsCandidates []string           `yaml:"extract_uefi_vars_candidates"`
	ExtraExtractFiles         []ExtraExtractFile `yaml:"extra_extract_files,omitempty"`
	ExtraQemuArgs             []string           `yaml:"extra_qemu_args,omitempty"`
}

// VNCPort restituisce la porta TCP VNC associata al display configurato (5900 + display).
func (a ArchConfig) VNCPort() int {
	return 5900 + a.VNCDisplay
}

// ProfileConfig rappresenta le risorse e opzioni di un profilo VM.
type ProfileConfig struct {
	Name             string `yaml:"-"`
	Description      string `yaml:"description,omitempty"`
	VMID             int    `yaml:"vmid,omitempty"`
	SMP              int    `yaml:"smp"`
	RAM              string `yaml:"ram"`
	DiskSize         string `yaml:"disk_size"`
	VNCHost          string `yaml:"vnc_host"`
	SSHBind          string `yaml:"ssh_bind"`
	Keymap           string `yaml:"keymap"`
	DisplayRes       string `yaml:"display_res"`
	DisplayDevice    string `yaml:"display_device"`
	DefaultSSHUser   string `yaml:"default_ssh_user"`
	RemoteTunnelHost string `yaml:"remote_tunnel_host"`
	AutoCreate       bool   `yaml:"auto_create"`
	ProtectReset     bool   `yaml:"protect_reset"`
}

// ListArchs elenca in ordine alfabetico tutte le architetture con arch.yaml valido.
func ListArchs(paths Paths) ([]string, error) {
	entries, err := os.ReadDir(paths.ArchsDir)
	if err != nil {
		return nil, err
	}
	var archs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		confPath := filepath.Join(paths.ArchsDir, e.Name(), "arch.yaml")
		if info, err := os.Stat(confPath); err == nil && !info.IsDir() {
			archs = append(archs, e.Name())
		}
	}
	sort.Strings(archs)
	return archs, nil
}

// ListProfiles elenca in ordine alfabetico tutti i profili disponibili (escluso 'default').
func ListProfiles(paths Paths) ([]string, error) {
	entries, err := os.ReadDir(paths.ProfilesDir)
	if err != nil {
		return nil, err
	}
	var profiles []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".yaml")
		if name == "default" {
			continue
		}
		profiles = append(profiles, name)
	}
	sort.Strings(profiles)
	return profiles, nil
}

// IsKnownProfile verifica se il nome corrisponde a un profilo YAML configurato (diverso da 'default').
func IsKnownProfile(paths Paths, candidate string) bool {
	if candidate == "" || candidate == "default" {
		return false
	}
	p := filepath.Join(paths.ProfilesDir, candidate+".yaml")
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// NormalizeArch converte eventuali alias comuni (es. x86_64 -> amd64, aarch64 -> arm64, loongarch64 -> loong64)
// nel nome canonico usato in archs/ e in runtime.GOARCH.
func NormalizeArch(arch string) string {
	s := strings.ToLower(strings.TrimSpace(arch))
	switch s {
	case "amd64", "x86_64", "x86-64":
		return "amd64"
	case "arm64", "aarch64":
		return "arm64"
	case "riscv64", "riscv":
		return "riscv64"
	case "loong64", "loongarch64", "loongarch":
		return "loong64"
	default:
		return s
	}
}

// HostMultiarchTriple restituisce la tripla multiarch Debian/GNU corrispondente all'architettura Go/Debian.
func HostMultiarchTriple(arch string) string {
	switch NormalizeArch(arch) {
	case "amd64":
		return "x86_64-linux-gnu"
	case "arm64":
		return "aarch64-linux-gnu"
	case "riscv64":
		return "riscv64-linux-gnu"
	case "loong64":
		return "loongarch64-linux-gnu"
	default:
		return NormalizeArch(arch) + "-linux-gnu"
	}
}

// LoadArch carica la configurazione YAML dell'architettura richiesta.
func LoadArch(paths Paths, arch string) (ArchConfig, error) {
	if norm := NormalizeArch(arch); norm != "" {
		arch = norm
	}
	confPath := filepath.Join(paths.ArchsDir, arch, "arch.yaml")
	data, err := os.ReadFile(confPath)
	if err != nil {
		if os.IsNotExist(err) {
			avail, _ := ListArchs(paths)
			return ArchConfig{}, fmt.Errorf("architettura sconosciuta '%s' (disponibili: %s)", arch, strings.Join(avail, " "))
		}
		return ArchConfig{}, fmt.Errorf("lettura %s: %w", confPath, err)
	}

	cfg := ArchConfig{
		Name:     arch,
		CDROMBus: "virtio-scsi",
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ArchConfig{}, fmt.Errorf("parsing %s: %w", confPath, err)
	}
	if cfg.HostArch != "" {
		cfg.HostArch = NormalizeArch(cfg.HostArch)
	}
	if cfg.CDROMBus == "" {
		cfg.CDROMBus = "virtio-scsi"
	}
	return cfg, nil
}

// LoadDefaults carica profiles/default.yaml applicando eventuali override da variabili d'ambiente.
func LoadDefaults(paths Paths) (ProfileConfig, error) {
	defaultPath := filepath.Join(paths.ProfilesDir, "default.yaml")
	data, err := os.ReadFile(defaultPath)
	if err != nil {
		return ProfileConfig{}, fmt.Errorf("lettura %s: %w", defaultPath, err)
	}

	cfg := ProfileConfig{
		Name:             "default",
		SMP:              6,
		RAM:              "4G",
		DiskSize:         "32G",
		VNCHost:          "127.0.0.1",
		SSHBind:          "0.0.0.0",
		Keymap:           "it",
		DisplayRes:       "1280x720",
		DisplayDevice:    "bochs-display",
		DefaultSSHUser:   "artisan",
		RemoteTunnelHost: "fabrica",
		AutoCreate:       false,
		ProtectReset:     true,
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ProfileConfig{}, fmt.Errorf("parsing %s: %w", defaultPath, err)
	}
	applyEnvOverrides(&cfg)
	if cfg.VMID != 0 {
		if err := ValidateVMID(cfg.VMID); err != nil {
			return ProfileConfig{}, fmt.Errorf("%s: %w", defaultPath, err)
		}
	}
	return cfg, nil
}

// LoadProfile carica profiles/default.yaml, sovrappone profiles/<profile>.yaml e applica gli override da ambiente.
func LoadProfile(paths Paths, profile string) (ProfileConfig, error) {
	cfg, err := LoadDefaults(paths)
	if err != nil {
		return ProfileConfig{}, err
	}

	if profile == "" || profile == "default" {
		avail, _ := ListProfiles(paths)
		return ProfileConfig{}, fmt.Errorf("profilo sconosciuto '%s' (disponibili: %s)", profile, strings.Join(avail, " "))
	}

	profPath := filepath.Join(paths.ProfilesDir, profile+".yaml")
	data, err := os.ReadFile(profPath)
	if err != nil {
		if os.IsNotExist(err) {
			avail, _ := ListProfiles(paths)
			return ProfileConfig{}, fmt.Errorf("profilo sconosciuto '%s' (disponibili: %s)", profile, strings.Join(avail, " "))
		}
		return ProfileConfig{}, fmt.Errorf("lettura %s: %w", profPath, err)
	}

	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ProfileConfig{}, fmt.Errorf("parsing %s: %w", profPath, err)
	}
	cfg.Name = profile
	applyEnvOverrides(&cfg)
	if cfg.VMID != 0 {
		if err := ValidateVMID(cfg.VMID); err != nil {
			return ProfileConfig{}, fmt.Errorf("%s: %w", profPath, err)
		}
	}
	return cfg, nil
}

func applyEnvOverrides(cfg *ProfileConfig) {
	if v := os.Getenv("VMID"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			cfg.VMID = n
		}
	}
	if v := os.Getenv("SMP"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.SMP = n
		}
	}
	if v := os.Getenv("RAM"); v != "" {
		cfg.RAM = v
	}
	if v := os.Getenv("DISK_SIZE"); v != "" {
		cfg.DiskSize = v
	}
	if v := os.Getenv("VNC_HOST"); v != "" {
		cfg.VNCHost = v
	}
	if v := os.Getenv("SSH_BIND"); v != "" {
		cfg.SSHBind = v
	}
	if v := os.Getenv("KEYMAP"); v != "" {
		cfg.Keymap = v
	}
	if v := os.Getenv("DISPLAY_RES"); v != "" {
		cfg.DisplayRes = v
	}
	if v := os.Getenv("DISPLAY_DEVICE"); v != "" {
		cfg.DisplayDevice = v
	}
	if v := os.Getenv("DEFAULT_SSH_USER"); v != "" {
		cfg.DefaultSSHUser = v
	}
	if v := os.Getenv("REMOTE_TUNNEL_HOST"); v != "" {
		cfg.RemoteTunnelHost = v
	}
	if v := os.Getenv("AUTO_CREATE"); v != "" {
		if b, ok := parseBoolLoose(v); ok {
			cfg.AutoCreate = b
		}
	}
	if v := os.Getenv("PROTECT_RESET"); v != "" {
		if b, ok := parseBoolLoose(v); ok {
			cfg.ProtectReset = b
		}
	}
}

func parseBoolLoose(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}
