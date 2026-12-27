package config

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// EnvLabHome sovrascrive esplicitamente la directory radice dei dati (es. nei test o con --home).
	EnvLabHome = "PENGUINS_LAB_HOME"
	// EnvLabISODir forza la directory delle immagini ISO.
	EnvLabISODir = "PENGUINS_LAB_ISO_DIR"

	// DefaultSystemStaticDir contiene gli asset statici installati a livello di sistema (archs/ e runtime/).
	DefaultSystemStaticDir = "/usr/lib/penguins-lab"
	// DefaultSystemDataDir contiene i dati mutabili di sistema (qemu-server/, vms/ e run/).
	DefaultSystemDataDir = "/var/lib/penguins-lab"
	// DefaultProxmoxISODir è la directory ISO standard di Proxmox VE / penguins-eggs.
	DefaultProxmoxISODir = "/var/lib/vz/template/iso"
)

// Paths raccoglie le directory FHS principali di penguins-lab.
type Paths struct {
	LabDir        string
	ArchsDir      string
	ISODir        string
	RuntimeDir    string
	QemuServerDir string
	VMsDir        string
	RunDir        string
}

// NewPaths costruisce tutti i percorsi a partire da una singola directory radice (usato nei test unitari o con --home).
func NewPaths(labDir string) Paths {
	return Paths{
		LabDir:        labDir,
		ArchsDir:      filepath.Join(labDir, "archs"),
		ISODir:        filepath.Join(labDir, "iso"),
		RuntimeDir:    filepath.Join(labDir, "runtime"),
		QemuServerDir: filepath.Join(labDir, "qemu-server"),
		VMsDir:        filepath.Join(labDir, "vms"),
		RunDir:        filepath.Join(labDir, "run"),
	}
}

// ResolveOptions configura i parametri di risoluzione percorsi FHS (iniettabile nei test).
type ResolveOptions struct {
	HomeFlag        string
	EnvHome         string
	EnvISODir       string
	CWD             string
	UserHomeDir     string
	SystemStaticDir string
	SystemDataDir   string
	ProxmoxISODir   string
}

// ResolvePaths risolve tutti i percorsi di penguins-lab secondo lo schema FHS:
//  1. Override esplicito tramite flag `--home <path>` o env `PENGUINS_LAB_HOME`
//  2. Override esplicito ISO tramite env `PENGUINS_LAB_ISO_DIR`
//  3. Schema FHS standard: `/usr/lib/penguins-lab/{archs,runtime}`, `/var/lib/vz/template/iso`,
//     `/var/lib/penguins-lab/{qemu-server,vms,run}`
func ResolvePaths(homeFlag string) (Paths, error) {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	userHome, _ := os.UserHomeDir()

	return ResolvePathsWith(ResolveOptions{
		HomeFlag:        homeFlag,
		EnvHome:         os.Getenv(EnvLabHome),
		EnvISODir:       os.Getenv(EnvLabISODir),
		CWD:             cwd,
		UserHomeDir:     userHome,
		SystemStaticDir: DefaultSystemStaticDir,
		SystemDataDir:   DefaultSystemDataDir,
		ProxmoxISODir:   DefaultProxmoxISODir,
	})
}

// ResolvePathsWith esegue la risoluzione FHS dei percorsi a partire dalle opzioni fornite.
func ResolvePathsWith(opts ResolveOptions) (Paths, error) {
	sysStatic := strings.TrimSpace(opts.SystemStaticDir)
	if sysStatic == "" {
		sysStatic = DefaultSystemStaticDir
	}
	sysData := strings.TrimSpace(opts.SystemDataDir)
	if sysData == "" {
		sysData = DefaultSystemDataDir
	}
	pveISO := strings.TrimSpace(opts.ProxmoxISODir)
	if pveISO == "" {
		pveISO = DefaultProxmoxISODir
	}

	userHome := strings.TrimSpace(opts.UserHomeDir)
	cwd := strings.TrimSpace(opts.CWD)
	if cwd != "" {
		cwd = resolveAbsPath("", cwd, userHome)
	}

	var (
		dataDir    string
		archsDir   string
		runtimeDir string
		isoDir     string
	)

	homeOverride := strings.TrimSpace(opts.HomeFlag)
	if homeOverride == "" {
		homeOverride = strings.TrimSpace(opts.EnvHome)
	}

	if homeOverride != "" {
		dataDir = resolveAbsPath(cwd, homeOverride, userHome)

		if isExistingDir(filepath.Join(dataDir, "archs")) {
			archsDir = filepath.Join(dataDir, "archs")
		} else {
			archsDir = filepath.Join(sysStatic, "archs")
		}

		if isExistingDir(filepath.Join(dataDir, "runtime")) {
			runtimeDir = filepath.Join(dataDir, "runtime")
		} else if isExistingDir(filepath.Join(sysStatic, "runtime")) || isExistingDir(sysStatic) {
			runtimeDir = filepath.Join(sysStatic, "runtime")
		} else {
			runtimeDir = filepath.Join(dataDir, "runtime")
		}

		if isExistingDir(filepath.Join(dataDir, "iso")) {
			isoDir = filepath.Join(dataDir, "iso")
		} else if isReadableDir(pveISO) {
			isoDir = filepath.Clean(pveISO)
		} else {
			isoDir = filepath.Join(dataDir, "iso")
		}
	} else {
		archsDir = filepath.Join(sysStatic, "archs")
		runtimeDir = filepath.Join(sysStatic, "runtime")
		dataDir = filepath.Clean(sysData)

		if isReadableDir(pveISO) {
			isoDir = filepath.Clean(pveISO)
		} else {
			isoDir = filepath.Join(dataDir, "iso")
		}
	}

	if envISO := strings.TrimSpace(opts.EnvISODir); envISO != "" {
		isoDir = resolveAbsPath(cwd, envISO, userHome)
	}

	return Paths{
		LabDir:        dataDir,
		ArchsDir:      archsDir,
		ISODir:        isoDir,
		RuntimeDir:    runtimeDir,
		QemuServerDir: filepath.Join(dataDir, "qemu-server"),
		VMsDir:        filepath.Join(dataDir, "vms"),
		RunDir:        filepath.Join(dataDir, "run"),
	}, nil
}

func resolveAbsPath(cwd, p, userHome string) string {
	trimmed := strings.TrimSpace(p)
	if userHome != "" {
		if trimmed == "~" {
			trimmed = userHome
		} else if strings.HasPrefix(trimmed, "~/") {
			trimmed = filepath.Join(userHome, trimmed[2:])
		}
	}
	if filepath.IsAbs(trimmed) {
		return filepath.Clean(trimmed)
	}
	if cwd != "" {
		return filepath.Clean(filepath.Join(cwd, trimmed))
	}
	if abs, err := filepath.Abs(trimmed); err == nil {
		return abs
	}
	return filepath.Clean(trimmed)
}

func isExistingDir(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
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
