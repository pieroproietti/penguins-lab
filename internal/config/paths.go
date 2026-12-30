package config

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// EnvLabHome explicitly overrides the root data directory (e.g. in tests or with --home).
	EnvLabHome = "PENGUINS_LAB_HOME"
	// EnvLabISODir forces the ISO images directory.
	EnvLabISODir = "PENGUINS_LAB_ISO_DIR"

	// DefaultSystemStaticDir holds system-installed static assets (archs/ and runtime/).
	DefaultSystemStaticDir = "/usr/lib/penguins-lab"
	// DefaultSystemDataDir holds mutable system state (qemu-server/, vms/, and run/).
	DefaultSystemDataDir = "/var/lib/penguins-lab"
	// DefaultProxmoxISODir is the standard Proxmox VE / penguins-eggs ISO directory.
	DefaultProxmoxISODir = "/var/lib/vz/template/iso"
)

// Paths groups the primary FHS directories for penguins-lab.
type Paths struct {
	LabDir        string
	ArchsDir      string
	ISODir        string
	RuntimeDir    string
	QemuServerDir string
	VMsDir        string
	RunDir        string
}

// TasksDirPath returns the UPID task logs and index directory (<LabDir>/tasks).
func (p Paths) TasksDirPath() string {
	if p.LabDir == "" {
		return filepath.Join(DefaultSystemDataDir, "tasks")
	}
	return filepath.Join(p.LabDir, "tasks")
}

// PrivDirPath returns the root-only secrets directory (<LabDir>/priv).
func (p Paths) PrivDirPath() string {
	if p.LabDir == "" {
		return filepath.Join(DefaultSystemDataDir, "priv")
	}
	return filepath.Join(p.LabDir, "priv")
}

// SSLDirPath returns the TLS certificates directory for labproxy (<LabDir>/ssl).
func (p Paths) SSLDirPath() string {
	if p.LabDir == "" {
		return filepath.Join(DefaultSystemDataDir, "ssl")
	}
	return filepath.Join(p.LabDir, "ssl")
}

// DaemonSocketPath returns the local Unix domain socket path for labdaemon (<RunDir>/labdaemon.sock).
func (p Paths) DaemonSocketPath() string {
	if p.RunDir != "" {
		return filepath.Join(p.RunDir, "labdaemon.sock")
	}
	return filepath.Join(p.LabDir, "run", "labdaemon.sock")
}

// PeersConfigPath returns the optional multi-node peer registry (<LabDir>/nodes.json).
func (p Paths) PeersConfigPath() string {
	if p.LabDir == "" {
		return filepath.Join(DefaultSystemDataDir, "nodes.json")
	}
	return filepath.Join(p.LabDir, "nodes.json")
}

// NewPaths builds all paths under a single root directory (used in unit tests or with --home).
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

// ResolveOptions configures FHS path resolution parameters (injectable in tests).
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

// ResolvePaths resolves all penguins-lab paths according to the FHS layout:
//  1. Explicit override via `--home <path>` flag or `PENGUINS_LAB_HOME` env var
//  2. Explicit ISO override via `PENGUINS_LAB_ISO_DIR` env var
//  3. Standard FHS layout: `/usr/lib/penguins-lab/{archs,runtime}`, `/var/lib/vz/template/iso`,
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

// ResolvePathsWith resolves FHS paths using the provided options.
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
