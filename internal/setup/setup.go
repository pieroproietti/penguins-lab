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

// PackageRequirement descrive un pacchetto Debian richiesto dal laboratorio.
type PackageRequirement struct {
	Name        string
	Scope       string
	Description string
	Installed   bool
}

// KVMStatus raccoglie l'esito dei controlli su /dev/kvm e sul gruppo 'kvm'.
type KVMStatus struct {
	DevicePath  string
	Exists      bool
	ReadWrite   bool
	GroupExists bool
	TargetUser  string
	InKVMGroup  bool
}

// Report sintetizza il controllo dei prerequisiti su un sistema Debian.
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

// Options configura il comportamento di `lab setup` / `lab deps`.
type Options struct {
	Archs     []string
	CheckOnly bool
	AssumeYes bool
	NoGUI     bool

	// Hook opzionali per i test unitari
	HostArch   string
	PkgChecker func(pkg string) bool
	KVMPath    string
	OSRelease  string
	EUID       *int
	LookPath   func(file string) (string, error)
	RunCmd     func(name string, args []string, in io.Reader, out, errOut io.Writer) error
}

type basePkgSpec struct {
	Name        string
	Description string
	GUIOnly     bool
}

var baseDebianPackages = []basePkgSpec{
	{Name: "qemu-utils", Description: "qemu-img per creazione e gestione dischi qcow2"},
	{Name: "qemu-system-data", Description: "dati condivisi, keymap e firmware ROM per QEMU"},
	{Name: "qemu-system-modules-spice", Description: "moduli grafici SPICE e clipboard vdagent"},
	{Name: "openssh-client", Description: "client ssh per connessione guest e tunnel SPICE"},
	{Name: "virt-viewer", Description: "client grafico remote-viewer per console SPICE", GUIOnly: true},
}

var archPkgDescriptions = map[string]string{
	"qemu-system-x86":      "emulatore QEMU x86_64 / amd64",
	"ovmf":                 "firmware UEFI EDK2 (OVMF) per macchine virtuali amd64",
	"qemu-system-arm":      "emulatore QEMU AArch64 / arm64",
	"qemu-efi-aarch64":     "firmware UEFI EDK2 (AAVMF) per arm64",
	"qemu-system-riscv":    "emulatore QEMU RISC-V 64-bit",
	"qemu-efi-riscv64":     "firmware UEFI EDK2 per riscv64",
	"opensbi":              "firmware OpenSBI per catena di boot riscv64",
	"qemu-system-misc":     "emulatori QEMU aggiuntivi (include qemu-system-loongarch64)",
	"qemu-efi-loongarch64": "firmware UEFI EDK2 per loong64 (loongarch64)",
}

func describeArchPkg(pkg string, archCfg config.ArchConfig, hostArch string) string {
	desc := archPkgDescriptions[pkg]
	if desc == "" {
		desc = fmt.Sprintf("dipendenza per architettura %s", archCfg.Name)
	}
	if strings.HasPrefix(pkg, "qemu-system-") {
		if archCfg.HostArch != "" && config.NormalizeArch(archCfg.HostArch) == hostArch {
			desc += fmt.Sprintf(" (KVM nativo su host %s)", hostArch)
		} else {
			desc += " (emulazione TCG)"
		}
	}
	return desc
}

// Inspect esegue la verifica non distruttiva di sistema operativo, pacchetti Debian e /dev/kvm.
func Inspect(paths config.Paths, opts Options) (Report, error) {
	pkgCheck := opts.PkgChecker
	if pkgCheck == nil {
		pkgCheck = IsDebInstalled
	}
	kvmPath := opts.KVMPath
	if kvmPath == "" {
		kvmPath = "/dev/kvm"
	}
	osRelPath := opts.OSRelease
	if osRelPath == "" {
		osRelPath = "/etc/os-release"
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

	pretty, isDeb := parseOSRelease(osRelPath)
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

	for _, archName := range targetArchs {
		archCfg, err := config.LoadArch(paths, archName)
		if err != nil {
			return Report{}, err
		}
		for _, pkg := range archCfg.DebPackages {
			addReq(pkg, archCfg.Name, describeArchPkg(pkg, archCfg, hostArch))
		}
	}

	var missing []string
	for _, r := range reqs {
		if !r.Installed {
			missing = append(missing, r.Name)
		}
	}

	kvmStatus := inspectKVM(kvmPath)

	return Report{
		OSPrettyName: pretty,
		IsDebianLike: isDeb,
		IsProxmox:    isPVE,
		HostArch:     hostArch,
		Archs:        targetArchs,
		Packages:     reqs,
		MissingPkgs:  missing,
		KVM:          kvmStatus,
	}, nil
}

// Run stampa il report dei prerequisiti e, se necessario, propone o esegue l'installazione via apt-get.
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
		fmt.Fprintln(out, "\n==> Avviso: sistema non riconosciuto come Debian/derivata; verifica manualmente i pacchetti equivalenti.")
		return nil
	}

	if rep.IsProxmox {
		fmt.Fprintln(out, "\nATTENZIONE: rilevato ambiente Proxmox VE (pve-qemu-kvm / qemu-server).")
		fmt.Fprintln(out, "Su Proxmox i pacchetti Debian 'qemu-system-*' e 'qemu-utils' vanno in conflitto con lo stack PVE.")
		fmt.Fprintln(out, "Non usare apt-get qui: esegui invece './lab bootstrap all' per il runtime isolato in ./runtime/.")
		return nil
	}

	// Suggerimento comandi per KVM se /dev/kvm esiste ma non è scrivibile dall'utente
	needsKVMGroupFix := rep.KVM.Exists && !rep.KVM.ReadWrite && rep.KVM.GroupExists && !rep.KVM.InKVMGroup && rep.KVM.TargetUser != "" && rep.KVM.TargetUser != "root"

	if len(rep.MissingPkgs) == 0 {
		fmt.Fprintln(out, "\n==> Tutti i pacchetti Debian richiesti sono già installati.")
		if needsKVMGroupFix && !opts.CheckOnly {
			return maybeFixKVMGroup(rep.KVM.TargetUser, euid, opts.AssumeYes, lookPath, runCmd, in, out, errOut)
		}
		return nil
	}

	installPreview := formatAptCommandPreview(rep.MissingPkgs, euid, lookPath)
	fmt.Fprintf(out, "\n==> Pacchetti mancanti (%d): %s\n", len(rep.MissingPkgs), strings.Join(rep.MissingPkgs, " "))
	fmt.Fprintf(out, "    Comando previsto: %s\n", installPreview)

	if opts.CheckOnly {
		if needsKVMGroupFix {
			fmt.Fprintf(out, "    Permessi KVM:     sudo usermod -aG kvm %s  (poi riesegui il login o 'newgrp kvm')\n", rep.KVM.TargetUser)
		}
		return nil
	}

	proceed := opts.AssumeYes
	if !proceed {
		fmt.Fprintf(out, "\nVuoi installare ora i %d pacchetti mancanti tramite apt-get? [y/N] ", len(rep.MissingPkgs))
		proceed = readConfirmation(in)
	}
	if !proceed {
		fmt.Fprintln(out, "==> Installazione saltata.")
		return nil
	}

	if err := runAptInstall(rep.MissingPkgs, euid, opts.AssumeYes, lookPath, runCmd, in, out, errOut); err != nil {
		return err
	}
	fmt.Fprintln(out, "==> Pacchetti installati con successo!")

	if needsKVMGroupFix {
		return maybeFixKVMGroup(rep.KVM.TargetUser, euid, opts.AssumeYes, lookPath, runCmd, in, out, errOut)
	}
	return nil
}

func printReport(rep Report, out io.Writer) {
	osLabel := rep.OSPrettyName
	if osLabel == "" {
		osLabel = "Linux (sconosciuto)"
	}
	fmt.Fprintln(out, "============================================================")
	fmt.Fprintf(out, "==> Verifica prerequisiti Penguins Lab (%s, host %s)\n", osLabel, rep.HostArch)
	fmt.Fprintf(out, "==> Architetture controllate: %s\n", strings.Join(rep.Archs, ", "))
	fmt.Fprintln(out, "============================================================")

	fmt.Fprintln(out, "\n[1/2] Pacchetti Debian:")
	for _, p := range rep.Packages {
		status := "[OK]"
		if !p.Installed {
			status = "[MANCANTE]"
		}
		fmt.Fprintf(out, "  %-10s %-26s (%-11s) %s\n", status, p.Name, p.Scope, p.Description)
	}

	fmt.Fprintln(out, "\n[2/2] Accelerazione hardware KVM:")
	kvm := rep.KVM
	activeNote := kvmActiveNote(rep)
	switch {
	case !kvm.Exists:
		fmt.Fprintf(out, "  %-10s %s non presente (%s).\n",
			"[AVVISO]", kvm.DevicePath, kvmMissingHint(rep.HostArch))
	case kvm.ReadWrite && kvm.InKVMGroup:
		fmt.Fprintf(out, "  %-10s %s accessibile in R/W e utente '%s' membro del gruppo 'kvm' (%s).\n",
			"[OK]", kvm.DevicePath, kvm.TargetUser, activeNote)
	case kvm.ReadWrite && !kvm.InKVMGroup:
		fmt.Fprintf(out, "  %-10s %s accessibile in R/W per la sessione corrente (%s).\n",
			"[OK]", kvm.DevicePath, activeNote)
		if kvm.TargetUser != "" && kvm.TargetUser != "root" && kvm.GroupExists {
			fmt.Fprintf(out, "             Nota: '%s' non figura nel gruppo 'kvm' (consigliato per sessioni SSH: sudo usermod -aG kvm %s).\n",
				kvm.TargetUser, kvm.TargetUser)
		}
	default:
		fmt.Fprintf(out, "  %-10s %s presente ma non accessibile in R/W per '%s'.\n",
			"[MANCANTE]", kvm.DevicePath, kvm.TargetUser)
		if kvm.TargetUser != "" && kvm.GroupExists {
			fmt.Fprintf(out, "             Aggiungi l'utente al gruppo 'kvm': sudo usermod -aG kvm %s (poi riesegui il login o 'newgrp kvm').\n",
				kvm.TargetUser)
		}
	}
}

func kvmMissingHint(hostArch string) string {
	switch config.NormalizeArch(hostArch) {
	case "amd64":
		return "abilita VT-x/AMD-V nel BIOS/UEFI e verifica i moduli kvm_intel/kvm_amd; fallback TCG attivo"
	case "arm64":
		return "verifica il boot del kernel in EL2/VHE e il supporto KVM ARM64 nel kernel; fallback TCG attivo"
	case "riscv64":
		return "verifica l'estensione Hypervisor (H) RISC-V e il supporto/modulo kvm nel kernel; fallback TCG attivo"
	case "loong64":
		return "verifica l'estensione LVZ (LoongArch Virtualization) e il supporto/modulo kvm nel kernel; fallback TCG attivo"
	default:
		return fmt.Sprintf("verifica la virtualizzazione hardware per '%s' e il modulo kvm; fallback TCG attivo", hostArch)
	}
}

func kvmActiveNote(rep Report) string {
	if slices.Contains(rep.Archs, rep.HostArch) {
		return fmt.Sprintf("-enable-kvm -cpu host attivo per guest nativi '%s'; TCG per le altre architetture", rep.HostArch)
	}
	return fmt.Sprintf("KVM pronto per guest nativi '%s'; emulazione TCG per [%s]", rep.HostArch, strings.Join(rep.Archs, ", "))
}

func resolveTargetArchs(paths config.Paths, requested []string, hostArch string) ([]string, error) {
	if len(requested) == 0 {
		return config.ListArchs(paths)
	}
	var out []string
	seen := make(map[string]bool)
	for _, a := range requested {
		switch strings.ToLower(strings.TrimSpace(a)) {
		case "all":
			return config.ListArchs(paths)
		case "host", "native":
			a = hostArch
		}
		cfg, err := config.LoadArch(paths, a)
		if err != nil {
			return nil, err
		}
		if !seen[cfg.Name] {
			seen[cfg.Name] = true
			out = append(out, cfg.Name)
		}
	}
	return out, nil
}

// IsDebInstalled verifica tramite dpkg-query se un pacchetto Debian risulta effettivamente installato ("installed").
func IsDebInstalled(pkg string) bool {
	cmd := exec.Command("dpkg-query", "-W", "-f=${db:Status-Status}\n", pkg)
	out, err := cmd.Output()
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

func parseOSRelease(path string) (pretty string, isDebianLike bool) {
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
	isDebianLike = id == "debian" || id == "ubuntu" || strings.Contains(idLike, "debian")
	return pretty, isDebianLike
}

func inspectKVM(kvmPath string) KVMStatus {
	st := KVMStatus{
		DevicePath: kvmPath,
	}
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
		// Se eseguito con sudo per conto di SUDO_USER, os.OpenFile girerebbe come root:
		// in quel caso valutiamo l'accesso dell'utente reale tramite appartenenza al gruppo kvm.
		if os.Geteuid() == 0 && targetName != "" && targetName != "root" {
			st.ReadWrite = st.InKVMGroup
		} else {
			st.ReadWrite = vm.IsDeviceReadWrite(kvmPath)
		}
	}
	return st
}

func formatAptCommandPreview(missing []string, euid int, lookPath func(string) (string, error)) string {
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
	nonInteractive bool,
	lookPath func(string) (string, error),
	runCmd func(name string, args []string, in io.Reader, out, errOut io.Writer) error,
	in io.Reader,
	out, errOut io.Writer,
) error {
	if _, err := lookPath("apt-get"); err != nil {
		return fmt.Errorf("'apt-get' non trovato nel PATH: %w", err)
	}

	prefix := []string{}
	bin := "apt-get"
	if euid != 0 {
		if _, err := lookPath("sudo"); err != nil {
			return fmt.Errorf("privilegi di root richiesti e 'sudo' non trovato: esegui il comando come root (%s)",
				formatAptCommandPreview(missing, 0, lookPath))
		}
		bin = "sudo"
		prefix = []string{"apt-get"}
	}

	updateArgs := append(append([]string{}, prefix...), "update")
	fmt.Fprintln(out, "==> Aggiornamento indici APT (apt-get update)...")
	if err := runCmd(bin, updateArgs, in, out, errOut); err != nil {
		return fmt.Errorf("apt-get update fallito: %w", err)
	}

	installArgs := append(append([]string{}, prefix...), "install", "-y")
	installArgs = append(installArgs, missing...)
	fmt.Fprintf(out, "==> Installazione pacchetti mancanti (%s)...\n", strings.Join(missing, " "))
	if err := runCmd(bin, installArgs, in, out, errOut); err != nil {
		return fmt.Errorf("apt-get install fallito: %w", err)
	}
	return nil
}

func maybeFixKVMGroup(
	targetUser string,
	euid int,
	assumeYes bool,
	lookPath func(string) (string, error),
	runCmd func(name string, args []string, in io.Reader, out, errOut io.Writer) error,
	in io.Reader,
	out, errOut io.Writer,
) error {
	proceed := assumeYes
	if !proceed {
		fmt.Fprintf(out, "\nVuoi aggiungere l'utente '%s' al gruppo 'kvm' per abilitare /dev/kvm? [y/N] ", targetUser)
		proceed = readConfirmation(in)
	}
	if !proceed {
		return nil
	}

	bin := "usermod"
	args := []string{"-aG", "kvm", targetUser}
	if euid != 0 {
		if _, err := lookPath("sudo"); err != nil {
			fmt.Fprintf(out, "==> Esegui come root: usermod -aG kvm %s\n", targetUser)
			return nil
		}
		bin = "sudo"
		args = []string{"usermod", "-aG", "kvm", targetUser}
	}

	if err := runCmd(bin, args, in, out, errOut); err != nil {
		return fmt.Errorf("aggiunta utente '%s' al gruppo 'kvm' fallita: %w", targetUser, err)
	}
	fmt.Fprintf(out, "==> Utente '%s' aggiunto al gruppo 'kvm' (riesegui il login oppure usa 'newgrp kvm' nella shell corrente).\n", targetUser)
	return nil
}

func readConfirmation(in io.Reader) bool {
	if in == nil {
		return false
	}
	reader := bufio.NewReader(in)
	ans, _ := reader.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(ans)) {
	case "y", "yes", "s", "si", "sì":
		return true
	default:
		return false
	}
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
