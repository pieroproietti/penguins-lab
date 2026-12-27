package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	// EnvLabHome sovrascrive la directory radice dei dati (e, se presenti, iso/, archs/, runtime/).
	EnvLabHome = "PENGUINS_LAB_HOME"
	// EnvLabISODir forza la directory delle immagini ISO.
	EnvLabISODir = "PENGUINS_LAB_ISO_DIR"

	// DefaultSystemStaticDir contiene gli asset statici read-only installati a livello di sistema (archs/ e runtime/).
	DefaultSystemStaticDir = "/usr/lib/penguins-lab"
	// DefaultSystemDataDir contiene i dati mutabili di sistema (vms/ e run/) quando scrivibile.
	DefaultSystemDataDir = "/var/lib/penguins-lab"
	// DefaultProxmoxISODir è la directory ISO standard di Proxmox VE / penguins-eggs.
	DefaultProxmoxISODir = "/var/lib/vz/template/iso"
)

// Paths raccoglie le directory principali del laboratorio penguins-lab.
type Paths struct {
	LabDir     string
	ArchsDir   string
	ISODir     string
	RuntimeDir string
	VMsDir     string
	RunDir     string
}

// NewPaths costruisce tutti i percorsi a partire da una singola directory radice (modalità monorepo / test).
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

// ResolveOptions configura i parametri di risoluzione percorsi FHS e locale (iniettabile nei test).
type ResolveOptions struct {
	HomeFlag        string
	EnvHome         string
	EnvISODir       string
	CWD             string
	ExeDir          string
	UserHomeDir     string
	EUID            *int
	SystemStaticDir string
	SystemDataDir   string
	ProxmoxISODir   string
}

// ResolvePaths risolve tutti i percorsi di penguins-lab secondo l'ordine:
//  1. Flag globale --home <path> o env PENGUINS_LAB_HOME
//  2. Env PENGUINS_LAB_ISO_DIR per forzare la directory delle ISO
//  3. Modalità dev/locale (./archs/ o ./vms/ nella working directory corrente)
//  4. Modalità installata FHS (/usr/lib/penguins-lab + /var/lib/penguins-lab o ~/.local/share/penguins-lab)
func ResolvePaths(homeFlag string) (Paths, error) {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			exe = resolved
		}
		exeDir = filepath.Dir(exe)
	}
	userHome, _ := os.UserHomeDir()
	euid := os.Geteuid()

	return ResolvePathsWith(ResolveOptions{
		HomeFlag:        homeFlag,
		EnvHome:         os.Getenv(EnvLabHome),
		EnvISODir:       os.Getenv(EnvLabISODir),
		CWD:             cwd,
		ExeDir:          exeDir,
		UserHomeDir:     userHome,
		EUID:            &euid,
		SystemStaticDir: DefaultSystemStaticDir,
		SystemDataDir:   DefaultSystemDataDir,
		ProxmoxISODir:   DefaultProxmoxISODir,
	})
}

// ResolvePathsWith esegue la risoluzione dei percorsi a partire dalle opzioni fornite.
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

	euid := os.Geteuid()
	if opts.EUID != nil {
		euid = *opts.EUID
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

	switch {
	// 1. Flag globale --home <path> o env PENGUINS_LAB_HOME
	case homeOverride != "":
		dataDir = resolveAbsPath(cwd, homeOverride, userHome)

		if isExistingDir(filepath.Join(dataDir, "archs")) {
			archsDir = filepath.Join(dataDir, "archs")
		} else if isExistingDir(filepath.Join(sysStatic, "archs")) {
			archsDir = filepath.Join(sysStatic, "archs")
		} else if cwd != "" && isExistingDir(filepath.Join(cwd, "archs")) {
			archsDir = filepath.Join(cwd, "archs")
		} else if opts.ExeDir != "" && isExistingDir(filepath.Join(opts.ExeDir, "archs")) {
			archsDir = filepath.Join(opts.ExeDir, "archs")
		} else {
			archsDir = filepath.Join(sysStatic, "archs")
		}

		if isExistingDir(filepath.Join(dataDir, "runtime")) {
			runtimeDir = filepath.Join(dataDir, "runtime")
		} else if isExistingDir(filepath.Join(sysStatic, "runtime")) {
			runtimeDir = filepath.Join(sysStatic, "runtime")
		} else if cwd != "" && isExistingDir(filepath.Join(cwd, "runtime")) {
			runtimeDir = filepath.Join(cwd, "runtime")
		} else if opts.ExeDir != "" && isExistingDir(filepath.Join(opts.ExeDir, "runtime")) {
			runtimeDir = filepath.Join(opts.ExeDir, "runtime")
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

	// 3. Modalità dev/locale: ./archs/ o ./vms/ presenti nella directory corrente
	case isDevLocalDir(cwd, sysStatic, sysData):
		dataDir = cwd

		if isExistingDir(filepath.Join(dataDir, "archs")) {
			archsDir = filepath.Join(dataDir, "archs")
		} else {
			archsDir = filepath.Join(sysStatic, "archs")
		}

		if isExistingDir(filepath.Join(dataDir, "runtime")) {
			runtimeDir = filepath.Join(dataDir, "runtime")
		} else if isExistingDir(filepath.Join(sysStatic, "runtime")) {
			runtimeDir = filepath.Join(sysStatic, "runtime")
		} else {
			runtimeDir = filepath.Join(dataDir, "runtime")
		}

		localISO := filepath.Join(dataDir, "iso")
		if isNonEmptyDir(localISO) {
			isoDir = localISO
		} else if isReadableDir(pveISO) {
			isoDir = filepath.Clean(pveISO)
		} else {
			isoDir = localISO
		}

	// 4. Modalità installata FHS
	default:
		archsDir = filepath.Join(sysStatic, "archs")
		runtimeDir = filepath.Join(sysStatic, "runtime")

		if isDirWritable(sysData, euid) {
			dataDir = filepath.Clean(sysData)
		} else {
			if userHome == "" {
				return Paths{}, fmt.Errorf("directory %s non scrivibile e HOME utente non disponibile per il fallback ~/.local/share/penguins-lab", sysData)
			}
			dataDir = filepath.Join(userHome, ".local", "share", "penguins-lab")
		}

		if isReadableDir(pveISO) {
			isoDir = filepath.Clean(pveISO)
		} else {
			isoDir = filepath.Join(dataDir, "iso")
		}
	}

	// 2. Env PENGUINS_LAB_ISO_DIR per forzare la directory delle ISO
	if envISO := strings.TrimSpace(opts.EnvISODir); envISO != "" {
		isoDir = resolveAbsPath(cwd, envISO, userHome)
	}

	return Paths{
		LabDir:     dataDir,
		ArchsDir:   archsDir,
		ISODir:     isoDir,
		RuntimeDir: runtimeDir,
		VMsDir:     filepath.Join(dataDir, "vms"),
		RunDir:     filepath.Join(dataDir, "run"),
	}, nil
}

// FindLabDir restituisce la directory dati radice risolta tramite ResolvePaths.
func FindLabDir() (string, error) {
	p, err := ResolvePaths("")
	if err != nil {
		return "", err
	}
	return p.LabDir, nil
}

func isDevLocalDir(cwd, sysStatic, sysData string) bool {
	if cwd == "" {
		return false
	}
	cleanCWD := filepath.Clean(cwd)
	if cleanCWD == filepath.Clean(sysStatic) || cleanCWD == filepath.Clean(sysData) {
		return false
	}
	return isExistingDir(filepath.Join(cleanCWD, "archs")) || isExistingDir(filepath.Join(cleanCWD, "vms"))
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

func isNonEmptyDir(dir string) bool {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			return true
		}
	}
	return false
}

const accessWOKXOK = 0x3 // W_OK (2) | X_OK (1)

func isDirWritable(dir string, euid int) bool {
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) && euid == 0 {
			parent := filepath.Dir(filepath.Clean(dir))
			if pst, perr := os.Stat(parent); perr == nil && pst.IsDir() {
				return syscall.Access(parent, accessWOKXOK) == nil
			}
		}
		return false
	}
	if !st.IsDir() {
		return false
	}
	if syscall.Access(dir, accessWOKXOK) != nil {
		return false
	}
	for _, sub := range []string{"vms", "run"} {
		subPath := filepath.Join(dir, sub)
		if sst, serr := os.Stat(subPath); serr == nil {
			if !sst.IsDir() || syscall.Access(subPath, accessWOKXOK) != nil {
				return false
			}
		}
	}
	return true
}
