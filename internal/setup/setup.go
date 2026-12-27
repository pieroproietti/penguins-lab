package setup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"slices"
	"strings"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

// PackageRequirement descrive un pacchetto Debian controllato da `lab setup`.
type PackageRequirement struct {
	Name        string
	Scope       string
	Description string
	Installed   bool
}

// KVMStatus raccoglie lo stato di /dev/kvm e dell'appartenenza al gruppo 'kvm'.
type KVMStatus struct {
	DevicePath  string
	Exists      bool
	ReadWrite   bool
	GroupExists bool
	TargetUser  string
	InKVMGroup  bool
}

// Report sintetizza l'ispezione non distruttiva dell'ambiente Debian/Proxmox/KVM.
type Report struct {
	OSPrettyName string
	IsDebianLike bool
	IsProxmox    bool
	HostArch     string
	Archs        []string
	Packages     []PackageRequirement
	MissingPkgs  []string
	KVM          KVMStatus
}

// Options configura `lab setup` (alias `deps`) e fornisce hook iniettabili per i test.
type Options struct {
	Archs     []string
	CheckOnly bool
	AssumeYes bool
	NoGUI     bool

	HostArch   string
	PkgChecker func(pkg string) bool
	KVMPath    string
	OSRelease  string
	EUID       *int
	LookPath   func(file string) (string, error)
	RunCmd     func(name string, args []string, in io.Reader, out, errOut io.Writer) error
}

type basePkg struct {
	Name        string
	Description string
	GUIOnly     bool
}

var baseDebianPackages = []basePkg{
	{Name: "qemu-utils", Description: "qemu-img per creazione e gestione dischi qcow2"},
	{Name: "qemu-system-data", Description: "dati condivisi, keymap e ROM per QEMU"},
	{Name: "qemu-system-modules-spice", Description: "moduli grafici SPICE e canale clipboard vdagent"},
	{Name: "openssh-client", Description: "client ssh per accesso alle VM"},
	{Name: "virt-viewer", Description: "client grafico remote-viewer per console SPICE", GUIOnly: true},
}

var archPkgDescriptions = map[string]string{
	"qemu-system-x86":      "emulatore QEMU x86_64 / amd64",
	"ovmf":                 "firmware UEFI EDK2 (OVMF) per amd64",
	"qemu-system-arm":      "emulatore QEMU AArch64 / arm64",
	"qemu-efi-aarch64":     "firmware UEFI EDK2 (AAVMF) per arm64",
	"qemu-system-misc":     "emulatori QEMU aggiuntivi (include qemu-system-loongarch64)",
	"qemu-efi-loongarch64": "firmware UEFI EDK2 per loong64 (loongarch64)",
	"qemu-system-riscv":    "emulatore QEMU RISC-V 64-bit",
	"qemu-efi-riscv64":     "firmware UEFI EDK2 per riscv64",
	"opensbi":              "firmware OpenSBI per boot riscv64",
}

// Inspect verifica pacchetti Debian (dpkg-query), presenza di Proxmox VE e accesso a /dev/kvm.
func Inspect(paths config.Paths, opts Options) (Report, error) {
	pkgCheck := opts.PkgChecker
	if pkgCheck == nil {
		pkgCheck = IsDebInstalled
	}
	kvmPath := opts.KVMPath
	if kvmPath == "" {
		kvmPath = vm.DefaultKVMDevice
	}
	osRelease := opts.OSRelease
	if osRelease == "" {
		osRelease = "/etc/os-release"
	}
	hostArch := opts.HostArch
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	hostArch = config.NormalizeArch(hostArch)

	targetArchs, err := resolveTargetArchs(paths, opts.Archs, hostArch)
	if err != nil {
		return Report{}, err
	}

	pretty, isDeb := parseOSRelease(osRelease)
	isPVE := pkgCheck("pve-qemu-kvm") || pkgCheck("proxmox-ve") || pkgCheck("qemu-server")

	seen := make(map[string]int)
	var reqs []PackageRequirement
	addReq := func(name, scope, desc string) {
		if idx, ok := seen[name]; ok {
			if !strings.Contains(reqs[idx].Scope, scope) {
				reqs[idx].Scope += "," + scope
			}
			return
		}
		seen[name] = len(reqs)
		reqs = append(reqs, PackageRequirement{
			Name:        name,
			Scope:       scope,
			Description: desc,
			Installed:   pkgCheck(name),
		})
	}

	for _, b := range baseDebianPackages {
		if b.GUIOnly && opts.NoGUI {
			continue
		}
		addReq(b.Name, "base", b.Description)
	}

	for _, a := range targetArchs {
		archCfg, err := config.LoadArch(paths, a)
		if err != nil {
			return Report{}, err
		}
		for _, pkg := range archCfg.DebPackages {
			desc := archPkgDescriptions[pkg]
			if desc == "" {
				desc = "dipendenza architettura " + archCfg.Name
			}
			if strings.HasPrefix(pkg, "qemu-system-") {
				if config.NormalizeArch(archCfg.HostArch) == hostArch {
					desc += fmt.Sprintf(" (KVM nativo su %s)", hostArch)
				} else {
					desc += " (emulazione TCG)"
				}
			}
			addReq(pkg, archCfg.Name, desc)
		}
	}

	var missing []string
	for _, r := range reqs {
		if !r.Installed {
			missing = append(missing, r.Name)
		}
	}

	return Report{
		OSPrettyName: pretty,
		IsDebianLike: isDeb,
		IsProxmox:    isPVE,
		HostArch:     hostArch,
		Archs:        targetArchs,
		Packages:     reqs,
		MissingPkgs:  missing,
		KVM:          inspectKVM(kvmPath),
	}, nil
}

// Run esegue la diagnostica e, se su Debian standard (non Proxmox VE) e non in --check,
// propone o avvia `apt-get update && apt-get install -y` per i soli pacchetti mancanti.
func Run(paths config.Paths, opts Options, in io.Reader, out, errOut io.Writer) error {
	rep, err := Inspect(paths, opts)
	if err != nil {
		return err
	}

	euid := os.Geteuid()
	if opts.EUID != nil {
		euid = *opts.EUID
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	runCmd := opts.RunCmd
	if runCmd == nil {
		runCmd = defaultRunCmd
	}

	printReport(rep, out)

	if !rep.IsDebianLike {
		fmt.Fprintln(out, "\n==> Sistema non Debian/derivata: installa manualmente i pacchetti QEMU/UEFI equivalenti.")
		return nil
	}

	if rep.IsProxmox {
		fmt.Fprintln(out, "\nATTENZIONE: rilevato host Proxmox VE (pve-qemu-kvm / qemu-server).")
		fmt.Fprintln(out, "Guardia Proxmox VE attiva: apt-get install è disabilitato per evitare conflitti con lo stack PVE.")
		fmt.Fprintln(out, "Usa il runtime isolato in ./runtime/ per eseguire le VM senza toccare i pacchetti di sistema.")
		return nil
	}

	if len(rep.MissingPkgs) == 0 {
		fmt.Fprintln(out, "\n==> Tutti i pacchetti Debian richiesti sono installati.")
		return nil
	}

	preview := formatAptPreview(rep.MissingPkgs, euid, lookPath)
	fmt.Fprintf(out, "\n==> Pacchetti mancanti (%d): %s\n", len(rep.MissingPkgs), strings.Join(rep.MissingPkgs, " "))
	fmt.Fprintf(out, "    Comando: %s\n", preview)

	if opts.CheckOnly {
		return nil
	}

	proceed := opts.AssumeYes
	if !proceed {
		fmt.Fprintf(out, "\nInstallare ora i %d pacchetti mancanti tramite apt-get? [y/N] ", len(rep.MissingPkgs))
		proceed = Confirm(in)
	}
	if !proceed {
		fmt.Fprintln(out, "==> Installazione annullata.")
		return nil
	}

	if err := runAptInstall(rep.MissingPkgs, euid, lookPath, runCmd, in, out, errOut); err != nil {
		return err
	}
	fmt.Fprintln(out, "==> Installazione completata con successo.")
	return nil
}

// Confirm legge una conferma interattiva [y/N] da un io.Reader.
func Confirm(in io.Reader) bool {
	if in == nil {
		return false
	}
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "s", "si", "sì":
		return true
	default:
		return false
	}
}

// IsDebInstalled verifica tramite dpkg-query se un pacchetto Debian risulta installato.
func IsDebInstalled(pkg string) bool {
	out, err := exec.Command("dpkg-query", "-W", "-f=${db:Status-Status}\n", pkg).Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "installed" {
			return true
		}
	}
	return false
}

func printReport(rep Report, out io.Writer) {
	osName := rep.OSPrettyName
	if osName == "" {
		osName = "Linux"
	}
	fmt.Fprintf(out, "==> Penguins Lab Setup — %s (host %s)\n", osName, rep.HostArch)
	fmt.Fprintf(out, "==> Architetture verificate: %s\n\n", strings.Join(rep.Archs, ", "))

	fmt.Fprintln(out, "[Pacchetti Debian]")
	for _, p := range rep.Packages {
		tag := "[OK]"
		if !p.Installed {
			tag = "[MANCANTE]"
		}
		fmt.Fprintf(out, "  %-10s %-26s (%-10s) %s\n", tag, p.Name, p.Scope, p.Description)
	}

	fmt.Fprintln(out, "\n[Accelerazione Hardware KVM]")
	switch {
	case !rep.KVM.Exists:
		fmt.Fprintf(out, "  [AVVISO]   %s non presente (fallback TCG attivo)\n", rep.KVM.DevicePath)
	case rep.KVM.ReadWrite:
		fmt.Fprintf(out, "  [OK]       %s accessibile R/W (KVM attivo per guest '%s', TCG per le altre architetture)\n",
			rep.KVM.DevicePath, rep.HostArch)
	default:
		fmt.Fprintf(out, "  [MANCANTE] %s presente ma non accessibile R/W per '%s' (esegui: sudo usermod -aG kvm %s)\n",
			rep.KVM.DevicePath, rep.KVM.TargetUser, rep.KVM.TargetUser)
	}
}

func resolveTargetArchs(paths config.Paths, requested []string, hostArch string) ([]string, error) {
	if len(requested) == 0 {
		return config.ListArchs(paths)
	}
	var res []string
	seen := make(map[string]bool)
	for _, raw := range requested {
		tok := strings.ToLower(strings.TrimSpace(raw))
		switch tok {
		case "all":
			return config.ListArchs(paths)
		case "host", "native":
			tok = hostArch
		}
		cfg, err := config.LoadArch(paths, tok)
		if err != nil {
			return nil, err
		}
		if !seen[cfg.Name] {
			seen[cfg.Name] = true
			res = append(res, cfg.Name)
		}
	}
	return res, nil
}

func parseOSRelease(path string) (pretty string, isDebian bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var id, idLike string
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "PRETTY_NAME":
			pretty = v
		case "ID":
			id = strings.ToLower(v)
		case "ID_LIKE":
			idLike = strings.ToLower(v)
		}
	}
	isDebian = id == "debian" || id == "ubuntu" || strings.Contains(idLike, "debian")
	return pretty, isDebian
}

func inspectKVM(kvmPath string) KVMStatus {
	st := KVMStatus{DevicePath: kvmPath}
	if _, err := os.Stat(kvmPath); err == nil {
		st.Exists = true
	}
	targetName := strings.TrimSpace(os.Getenv("SUDO_USER"))
	var u *user.User
	if targetName != "" {
		u, _ = user.Lookup(targetName)
	}
	if u == nil {
		u, _ = user.Current()
	}
	if u != nil {
		st.TargetUser = u.Username
	}
	if grp, err := user.LookupGroup("kvm"); err == nil && grp != nil {
		st.GroupExists = true
		if u != nil {
			if gids, err := u.GroupIds(); err == nil && slices.Contains(gids, grp.Gid) {
				st.InKVMGroup = true
			}
		}
	}
	if st.Exists {
		if os.Geteuid() == 0 && targetName != "" && targetName != "root" {
			st.ReadWrite = st.InKVMGroup
		} else {
			st.ReadWrite = vm.IsDeviceReadWrite(kvmPath)
		}
	}
	return st
}

func formatAptPreview(missing []string, euid int, lookPath func(string) (string, error)) string {
	pkgs := strings.Join(missing, " ")
	if euid == 0 {
		return fmt.Sprintf("apt-get update && apt-get install -y %s", pkgs)
	}
	if _, err := lookPath("sudo"); err == nil {
		return fmt.Sprintf("sudo apt-get update && sudo apt-get install -y %s", pkgs)
	}
	return fmt.Sprintf("su -c \"apt-get update && apt-get install -y %s\"", pkgs)
}

func runAptInstall(
	missing []string,
	euid int,
	lookPath func(string) (string, error),
	runCmd func(name string, args []string, in io.Reader, out, errOut io.Writer) error,
	in io.Reader,
	out, errOut io.Writer,
) error {
	if _, err := lookPath("apt-get"); err != nil {
		return fmt.Errorf("'apt-get' non trovato nel PATH: %w", err)
	}
	bin := "apt-get"
	var prefix []string
	if euid != 0 {
		if _, err := lookPath("sudo"); err != nil {
			return fmt.Errorf("privilegi root richiesti e 'sudo' non disponibile")
		}
		bin = "sudo"
		prefix = []string{"apt-get"}
	}

	updateArgs := append(append([]string{}, prefix...), "update")
	if err := runCmd(bin, updateArgs, in, out, errOut); err != nil {
		return fmt.Errorf("apt-get update fallito: %w", err)
	}

	installArgs := append(append([]string{}, prefix...), "install", "-y")
	installArgs = append(installArgs, missing...)
	if err := runCmd(bin, installArgs, in, out, errOut); err != nil {
		return fmt.Errorf("apt-get install fallito: %w", err)
	}
	return nil
}

func defaultRunCmd(name string, args []string, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut
	if slices.Contains(args, "install") && os.Geteuid() == 0 {
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	}
	return cmd.Run()
}
