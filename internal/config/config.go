package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultSMP           = 4
	DefaultRAM           = "4G"
	DefaultDiskSize      = "32G"
	DefaultSSHUser       = "artisan"
	DefaultSSHBind       = "0.0.0.0"
	DefaultSpiceHost     = "127.0.0.1"
	DefaultKeymap        = "it"
	DefaultDisplayRes    = "1280x720"
	DefaultDisplayDevice = "bochs-display"
)

var validProfileRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Paths raccoglie le directory principali del laboratorio penguins-lab.
type Paths struct {
	LabDir     string
	ArchsDir   string
	ISODir     string
	RuntimeDir string
	VMsDir     string
	RunDir     string
}

// NewPaths costruisce tutti i percorsi a partire dalla directory radice del progetto.
func NewPaths(labDir string) Paths {
	return Paths{
		LabDir:     labDir,
		ArchsDir:   filepath.Join(labDir, "archs"),
		ISODir:     filepath.Join(labDir, "iso"),
		RuntimeDir: filepath.Join(labDir, "runtime"),
		VMsDir:     filepath.Join(labDir, "vms"),
		RunDir:     filepath.Join(labDir, "run"),
	}
}

// FindLabDir individua la directory radice di penguins-lab tramite PENGUINS_LAB_DIR,
// la posizione del binario `lab` oppure risalendo dalla working directory corrente.
func FindLabDir() (string, error) {
	if envDir := strings.TrimSpace(os.Getenv("PENGUINS_LAB_DIR")); envDir != "" {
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

	return "", fmt.Errorf("impossibile individuare la directory penguins-lab ('archs/' non trovata)")
}

func isLabRoot(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "archs"))
	return err == nil && st.IsDir()
}

// ArchConfig descrive la configurazione dichiarativa YAML di una singola architettura QEMU.
type ArchConfig struct {
	Name             string   `yaml:"-"`
	Description      string   `yaml:"description"`
	QemuBin          string   `yaml:"qemu_bin"`
	Machine          string   `yaml:"machine"`
	KVMMachine       string   `yaml:"kvm_machine,omitempty"`
	CPU              string   `yaml:"cpu"`
	HostArch         string   `yaml:"host_arch"`
	KVMCPU           string   `yaml:"kvm_cpu,omitempty"`
	CDROMBus         string   `yaml:"cdrom_bus"`
	DisplayDevice    string   `yaml:"display_device,omitempty"`
	UEFICode         string   `yaml:"uefi_code"`
	UEFIVarsTemplate string   `yaml:"uefi_vars_template"`
	DebPackages      []string `yaml:"deb_packages"`
	SystemUEFICode   []string `yaml:"system_uefi_code"`
	SystemUEFIVars   []string `yaml:"system_uefi_vars"`
	SystemExtraFiles []string `yaml:"system_extra_files,omitempty"`
	ExtraQemuArgs    []string `yaml:"extra_qemu_args,omitempty"`
}

// NormalizeArch converte eventuali alias comuni (x86_64->amd64, aarch64->arm64, loongarch64->loong64)
// nel nome canonico allineato a runtime.GOARCH e alle sottocartelle di archs/.
func NormalizeArch(arch string) string {
	s := strings.ToLower(strings.TrimSpace(arch))
	switch s {
	case "amd64", "x86_64", "x86-64":
		return "amd64"
	case "arm64", "aarch64":
		return "arm64"
	case "loong64", "loongarch64", "loongarch":
		return "loong64"
	case "riscv64", "riscv":
		return "riscv64"
	default:
		return s
	}
}

// ValidateProfile verifica che il nome profilo sia un identificatore sicuro e non un file .iso.
func ValidateProfile(profile string) error {
	p := strings.TrimSpace(profile)
	if p == "" {
		return fmt.Errorf("nome profilo vuoto")
	}
	if strings.HasSuffix(strings.ToLower(p), ".iso") {
		return fmt.Errorf("nome profilo %q non valido: sembra un file ISO", profile)
	}
	if !validProfileRe.MatchString(p) {
		return fmt.Errorf("nome profilo %q non valido: usa solo lettere, cifre, '-', '_' o '.'", profile)
	}
	return nil
}

// ListArchs restituisce le architetture configurate in archs/, ordinate per fascia VMID crescente.
func ListArchs(paths Paths) ([]string, error) {
	entries, err := os.ReadDir(paths.ArchsDir)
	if err != nil {
		return nil, err
	}
	var archs []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		confPath := filepath.Join(paths.ArchsDir, e.Name(), "arch.yaml")
		if st, err := os.Stat(confPath); err == nil && !st.IsDir() {
			archs = append(archs, e.Name())
		}
	}
	SortArchsByRange(archs)
	return archs, nil
}

// LoadArch carica e normalizza archs/<arch>/arch.yaml risolvendo gli alias di architettura.
func LoadArch(paths Paths, arch string) (ArchConfig, error) {
	norm := NormalizeArch(arch)
	if norm == "" {
		return ArchConfig{}, fmt.Errorf("architettura non specificata")
	}
	confPath := filepath.Join(paths.ArchsDir, norm, "arch.yaml")
	data, err := os.ReadFile(confPath)
	if err != nil {
		if os.IsNotExist(err) {
			avail, _ := ListArchs(paths)
			return ArchConfig{}, fmt.Errorf("architettura sconosciuta %q (disponibili: %s)", arch, strings.Join(avail, ", "))
		}
		return ArchConfig{}, fmt.Errorf("lettura %s: %w", confPath, err)
	}

	cfg := ArchConfig{
		Name:     norm,
		CDROMBus: "virtio-scsi",
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ArchConfig{}, fmt.Errorf("parsing %s: %w", confPath, err)
	}
	if cfg.HostArch != "" {
		cfg.HostArch = NormalizeArch(cfg.HostArch)
	} else {
		cfg.HostArch = norm
	}
	if cfg.KVMCPU == "" {
		cfg.KVMCPU = "host"
	}
	if cfg.CDROMBus == "" {
		cfg.CDROMBus = "virtio-scsi"
	}
	return cfg, nil
}
