package vm

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/qmp"
)

// State descrive lo stato runtime persistito in run/<arch>.yaml per una VM attiva.
type State struct {
	Arch      string    `yaml:"arch"`
	Profile   string    `yaml:"profile"`
	PID       int       `yaml:"pid,omitempty"`
	SSHPort   int       `yaml:"ssh_port"`
	VNCPort   int       `yaml:"vnc_port"`
	ISO       string    `yaml:"iso,omitempty"`
	Daemon    bool      `yaml:"daemon"`
	QMPSocket string    `yaml:"qmp_socket,omitempty"`
	LogFile   string    `yaml:"log_file,omitempty"`
	StartedAt time.Time `yaml:"started_at"`
}

// StatusRow sintetizza lo stato di un'architettura per `lab status`.
type StatusRow struct {
	Arch         string
	RuntimeReady bool
	SSHPort      int
	VNCPort      int
	Running      bool
	PID          int
	ActiveProf   string
	Daemon       bool
	QMPStatus    string
	Disks        []string
}

// InitOptions configura `lab init`.
type InitOptions struct {
	Arch       string
	Profile    string
	CustomSize string
}

// StartOptions configura `lab start`.
type StartOptions struct {
	Arch          string
	Profile       string
	ISOArg        string
	CallerPWD     string
	Daemon        bool
	RAMOverride   string
	SMPOverride   int
	DisplayDevice string
	SSHPort       int
	VNCDisplay    int
	HasVNCDisplay bool
}

// StopOptions configura `lab stop`.
type StopOptions struct {
	Force   bool
	Timeout time.Duration
}

// IsRuntimeReady verifica la presenza di binario QEMU, moduli SPICE e template firmware UEFI per l'architettura.
func IsRuntimeReady(paths config.Paths, archCfg config.ArchConfig) bool {
	binPath := filepath.Join(paths.RuntimeDir, "bin", archCfg.QemuBin)
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return false
	}
	for _, mod := range []string{"ui-spice-core.so", "chardev-spice.so"} {
		modPath := filepath.Join(paths.RuntimeDir, "lib", "qemu", mod)
		if st, err := os.Stat(modPath); err != nil || st.IsDir() {
			return false
		}
	}
	for _, fw := range []string{archCfg.UEFICode, archCfg.UEFIVarsTemplate} {
		fwPath := filepath.Join(paths.RuntimeDir, "firmware", fw)
		if st, err := os.Stat(fwPath); err != nil || st.IsDir() {
			return false
		}
	}
	return true
}

func pidFilePath(paths config.Paths, arch string) string {
	return filepath.Join(paths.RunDir, arch+".pid")
}

func stateYAMLPath(paths config.Paths, arch string) string {
	return filepath.Join(paths.RunDir, arch+".yaml")
}

func legacyStatePath(paths config.Paths, arch string) string {
	return filepath.Join(paths.RunDir, arch+".state")
}

func qmpSocketPath(paths config.Paths, arch string) string {
	return filepath.Join(paths.RunDir, arch+".qmp.sock")
}

// LogFilePath restituisce il percorso del file di log console/QEMU per l'architettura.
func LogFilePath(paths config.Paths, arch string) string {
	return filepath.Join(paths.RunDir, arch+".log")
}

func cleanupRunFiles(paths config.Paths, arch string) {
	_ = os.Remove(pidFilePath(paths, arch))
	_ = os.Remove(stateYAMLPath(paths, arch))
	_ = os.Remove(legacyStatePath(paths, arch))
	_ = os.Remove(qmpSocketPath(paths, arch))
}

// LoadState legge lo stato attivo da run/<arch>.yaml (con fallback al formato legacy run/<arch>.state).
func LoadState(paths config.Paths, arch string) (State, error) {
	yPath := stateYAMLPath(paths, arch)
	if data, err := os.ReadFile(yPath); err == nil {
		var st State
		if err := yaml.Unmarshal(data, &st); err == nil {
			return st, nil
		}
	}

	lPath := legacyStatePath(paths, arch)
	data, err := os.ReadFile(lPath)
	if err != nil {
		return State{}, err
	}
	st := State{Arch: arch}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "PROFILE":
			st.Profile = v
		case "SSH_PORT":
			st.SSHPort, _ = strconv.Atoi(v)
		case "VNC_PORT":
			st.VNCPort, _ = strconv.Atoi(v)
		case "ISO":
			st.ISO = v
		}
	}
	return st, nil
}

func saveState(paths config.Paths, st State) error {
	if err := os.MkdirAll(paths.RunDir, 0o775); err != nil {
		return err
	}
	data, err := yaml.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(stateYAMLPath(paths, st.Arch), data, 0o664)
}

// GetRunningPID restituisce il PID e lo State se l'istanza QEMU per archCfg è attiva.
func GetRunningPID(paths config.Paths, archCfg config.ArchConfig) (int, State, bool) {
	st, _ := LoadState(paths, archCfg.Name)

	// 1. Controlla il PID file
	if raw, err := os.ReadFile(pidFilePath(paths, archCfg.Name)); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			if isQemuProcessAlive(pid, archCfg.QemuBin) {
				st.PID = pid
				return pid, st, true
			}
		}
		cleanupRunFiles(paths, archCfg.Name)
	}

	// 2. Controlla eventuale PID salvato nello state YAML
	if st.PID > 0 && isQemuProcessAlive(st.PID, archCfg.QemuBin) {
		return st.PID, st, true
	}

	// 3. Fallback: scansione /proc per processi QEMU avviati da questo laboratorio
	if pid := findLabQemuProc(archCfg.QemuBin, paths.LabDir); pid > 0 {
		st.PID = pid
		return pid, st, true
	}

	return 0, State{}, false
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func isQemuProcessAlive(pid int, expectedBin string) bool {
	if !isProcessAlive(pid) {
		return false
	}
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil || len(cmdline) == 0 {
		// Se /proc non è leggibile ma kill(pid, 0) ha avuto successo, consideriamo vivo il PID
		return err != nil
	}
	args := strings.Split(string(cmdline), "\x00")
	if len(args) == 0 || args[0] == "" {
		return false
	}
	return filepath.Base(args[0]) == expectedBin
}

func findLabQemuProc(qemuBin, labDir string) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	selfPID := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == selfPID {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(cmdline) == 0 {
			continue
		}
		parts := bytes.Split(cmdline, []byte{0})
		if len(parts) == 0 || filepath.Base(string(parts[0])) != qemuBin {
			continue
		}
		if bytes.Contains(cmdline, []byte(labDir)) && isProcessAlive(pid) {
			return pid
		}
	}
	return 0
}

// ResolveISOPath risolve il percorso di un file ISO rispetto a callerPWD, labDir o labDir/iso.
func ResolveISOPath(paths config.Paths, isoArg, callerPWD string) (string, error) {
	var candidates []string
	if filepath.IsAbs(isoArg) {
		candidates = []string{isoArg}
	} else {
		if callerPWD != "" {
			candidates = append(candidates, filepath.Join(callerPWD, isoArg))
		}
		candidates = append(candidates,
			isoArg,
			filepath.Join(paths.LabDir, isoArg),
			filepath.Join(paths.LabDir, "iso", isoArg),
		)
	}

	for _, c := range candidates {
		info, err := os.Stat(c)
		if err == nil && !info.IsDir() {
			if resolved, err := filepath.EvalSymlinks(c); err == nil {
				return filepath.Abs(resolved)
			}
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("ISO non trovata: %s", isoArg)
}

// Init crea il disco qcow2 e la NVRAM dedicata per <arch>/<profilo>.
func Init(paths config.Paths, opts InitOptions, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, opts.Arch)
	if err != nil {
		return err
	}
	profileName := opts.Profile
	if profileName == "" {
		profileName = "furnace"
	}
	profCfg, err := config.LoadProfile(paths, profileName)
	if err != nil {
		return err
	}

	size := profCfg.DiskSize
	if opts.CustomSize != "" {
		size = opts.CustomSize
	}

	vmDir := filepath.Join(paths.VMsDir, archCfg.Name, profCfg.Name)
	diskPath := filepath.Join(vmDir, "disk.qcow2")
	varsPath := filepath.Join(vmDir, "vars.fd")

	if err := os.MkdirAll(vmDir, 0o775); err != nil {
		return err
	}

	if _, err := os.Stat(diskPath); err == nil {
		fmt.Fprintf(out, "==> Disco già presente: %s\n", diskPath)
	} else {
		fmt.Fprintf(out, "==> Creazione disco %s (%s)...\n", diskPath, size)
		if err := createQcow2(diskPath, size, out); err != nil {
			return err
		}
	}

	varsTemplate := filepath.Join(paths.RuntimeDir, "firmware", archCfg.UEFIVarsTemplate)
	if _, err := os.Stat(varsPath); err == nil {
		fmt.Fprintf(out, "==> NVRAM già presente: %s\n", varsPath)
	} else if _, err := os.Stat(varsTemplate); err == nil {
		fmt.Fprintf(out, "==> Copia NVRAM dedicata da template (%s)...\n", archCfg.UEFIVarsTemplate)
		if err := copyFile(varsTemplate, varsPath, 0o664); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(out, "==> Nota: template firmware non ancora presente; vars.fd verrà copiato al primo start dopo './lab bootstrap %s'.\n", archCfg.Name)
	}

	return nil
}

// BuildQemuArgs costruisce la lista completa di argomenti da passare a qemu-system-<arch>.
func BuildQemuArgs(
	paths config.Paths,
	archCfg config.ArchConfig,
	profCfg config.ProfileConfig,
	diskPath, varsPath, isoPath, pidFile, qmpSock, logFile string,
	daemon bool,
) []string {
	xres, yres := splitResolution(profCfg.DisplayRes)
	displayDev := profCfg.DisplayDevice
	if archCfg.DisplayDevice != "" {
		displayDev = archCfg.DisplayDevice
	}
	if displayDev == "" {
		displayDev = "bochs-display"
	}

	args := []string{
		"-name", fmt.Sprintf("%s-%s", archCfg.Name, profCfg.Name),
		"-pidfile", pidFile,
		"-qmp", fmt.Sprintf("unix:%s,server=on,wait=off", qmpSock),
		"-L", filepath.Join(paths.RuntimeDir, "share", "qemu"),
		"-machine", archCfg.Machine,
		"-cpu", archCfg.CPU,
		"-m", profCfg.RAM,
		"-smp", strconv.Itoa(profCfg.SMP),
		"-spice", fmt.Sprintf("port=%d,addr=%s,disable-ticketing=on", archCfg.VNCPort(), profCfg.VNCHost),
		"-device", "virtio-serial-pci",
		"-chardev", "spicevmc,id=vdagent,name=vdagent",
		"-device", "virtserialport,chardev=vdagent,name=com.redhat.spice.0",
		"-k", profCfg.Keymap,
	}

	switch displayDev {
	case "none":
		args = append(args, "-display", "none")
	case "bochs-display", "virtio-gpu-pci":
		args = append(args, "-device", fmt.Sprintf("%s,xres=%s,yres=%s", displayDev, xres, yres))
	default:
		args = append(args, "-device", displayDev)
	}

	args = append(args,
		"-device", "qemu-xhci",
		"-device", "usb-kbd",
		"-device", "usb-tablet",
		"-drive", fmt.Sprintf("if=pflash,format=raw,unit=0,readonly=on,file=%s", filepath.Join(paths.RuntimeDir, "firmware", archCfg.UEFICode)),
		"-drive", fmt.Sprintf("if=pflash,format=raw,unit=1,file=%s", varsPath),
		"-drive", fmt.Sprintf("file=%s,format=qcow2,if=none,id=hd0", diskPath),
		"-device", "virtio-blk-pci,drive=hd0,bootindex=1",
	)

	if isoPath != "" {
		switch archCfg.CDROMBus {
		case "virtio-blk":
			args = append(args,
				"-drive", fmt.Sprintf("file=%s,if=none,id=cd0,media=cdrom,readonly=on", isoPath),
				"-device", "virtio-blk-pci,drive=cd0,bootindex=0",
			)
		default:
			args = append(args,
				"-device", "virtio-scsi-pci,id=scsi0",
				"-drive", fmt.Sprintf("file=%s,if=none,id=cd0,media=cdrom,readonly=on", isoPath),
				"-device", "scsi-cd,bus=scsi0.0,drive=cd0,bootindex=0",
			)
		}
	}

	args = append(args,
		"-netdev", fmt.Sprintf("user,id=net0,hostfwd=tcp:%s:%d-:22", profCfg.SSHBind, archCfg.SSHPort),
		"-device", "virtio-net-pci,netdev=net0",
		"-device", "virtio-rng-pci",
	)

	if daemon {
		args = append(args,
			"-serial", fmt.Sprintf("file:%s", logFile),
			"-daemonize",
		)
	}

	args = append(args, archCfg.ExtraQemuArgs...)
	return args
}

// Start avvia una VM in foreground oppure in background (-d/--daemon) con socket QMP e file di log.
func Start(paths config.Paths, opts StartOptions, out, errOut io.Writer) error {
	if strings.HasSuffix(strings.ToLower(opts.Profile), ".iso") {
		return fmt.Errorf("specifica il profilo prima della ISO.\nEsempio: ./lab start %s test %s", opts.Arch, opts.Profile)
	}

	archCfg, err := config.LoadArch(paths, opts.Arch)
	if err != nil {
		return err
	}

	profileName := opts.Profile
	if profileName == "" {
		profileName = "furnace"
	}
	profCfg, err := config.LoadProfile(paths, profileName)
	if err != nil {
		return err
	}

	// Applica eventuali override da flag CLI
	if opts.RAMOverride != "" {
		profCfg.RAM = opts.RAMOverride
	}
	if opts.SMPOverride > 0 {
		profCfg.SMP = opts.SMPOverride
	}
	if opts.DisplayDevice != "" {
		archCfg.DisplayDevice = opts.DisplayDevice
		profCfg.DisplayDevice = opts.DisplayDevice
	}
	if opts.SSHPort > 0 {
		archCfg.SSHPort = opts.SSHPort
	}
	if opts.HasVNCDisplay {
		archCfg.VNCDisplay = opts.VNCDisplay
	}

	if !IsRuntimeReady(paths, archCfg) {
		return fmt.Errorf("runtime o firmware UEFI mancanti per '%s'.\nEsegui prima: ./lab bootstrap %s", archCfg.Name, archCfg.Name)
	}

	if pid, activeState, running := GetRunningPID(paths, archCfg); running {
		profNote := ""
		if activeState.Profile != "" {
			profNote = fmt.Sprintf(", profilo '%s'", activeState.Profile)
		}
		return fmt.Errorf("%s è già in esecuzione (PID %d%s).\nFerma prima l'istanza attiva con: ./lab stop %s", archCfg.QemuBin, pid, profNote, archCfg.Name)
	}

	var isoPath string
	if opts.ISOArg != "" {
		isoPath, err = ResolveISOPath(paths, opts.ISOArg, opts.CallerPWD)
		if err != nil {
			return err
		}
	}

	vmDir := filepath.Join(paths.VMsDir, archCfg.Name, profCfg.Name)
	diskPath := filepath.Join(vmDir, "disk.qcow2")
	varsPath := filepath.Join(vmDir, "vars.fd")

	if err := os.MkdirAll(vmDir, 0o775); err != nil {
		return err
	}
	if err := os.MkdirAll(paths.RunDir, 0o775); err != nil {
		return err
	}

	if _, err := os.Stat(diskPath); os.IsNotExist(err) {
		if profCfg.AutoCreate {
			fmt.Fprintf(out, "==> Creazione disco vuoto %s (%s)...\n", diskPath, profCfg.DiskSize)
			if err := createQcow2(diskPath, profCfg.DiskSize, out); err != nil {
				return err
			}
		} else {
			return fmt.Errorf("disco non trovato per '%s/%s': %s\nCrea il disco con './lab init %s %s' oppure usa il profilo 'test'",
				archCfg.Name, profCfg.Name, diskPath, archCfg.Name, profCfg.Name)
		}
	}

	if _, err := os.Stat(varsPath); os.IsNotExist(err) {
		varsTemplate := filepath.Join(paths.RuntimeDir, "firmware", archCfg.UEFIVarsTemplate)
		fmt.Fprintf(out, "==> Inizializzazione NVRAM dedicata %s da %s...\n", varsPath, archCfg.UEFIVarsTemplate)
		if err := copyFile(varsTemplate, varsPath, 0o664); err != nil {
			return err
		}
	}

	pidFile := pidFilePath(paths, archCfg.Name)
	qmpSock := qmpSocketPath(paths, archCfg.Name)
	logFile := LogFilePath(paths, archCfg.Name)
	_ = os.Remove(qmpSock)

	vncPort := archCfg.VNCPort()
	qemuBinPath := filepath.Join(paths.RuntimeDir, "bin", archCfg.QemuBin)
	qemuArgs := BuildQemuArgs(paths, archCfg, profCfg, diskPath, varsPath, isoPath, pidFile, qmpSock, logFile, opts.Daemon)

	st := State{
		Arch:      archCfg.Name,
		Profile:   profCfg.Name,
		SSHPort:   archCfg.SSHPort,
		VNCPort:   vncPort,
		ISO:       isoPath,
		Daemon:    opts.Daemon,
		QMPSocket: qmpSock,
		StartedAt: time.Now(),
	}
	if opts.Daemon {
		st.LogFile = logFile
		// Tronca/crea il file di log seriale prima del nuovo avvio daemon
		_ = os.WriteFile(logFile, nil, 0o664)
	}

	if err := saveState(paths, st); err != nil {
		return fmt.Errorf("salvataggio stato VM: %w", err)
	}

	modeLabel := "foreground"
	if opts.Daemon {
		modeLabel = "daemon"
	}
	fmt.Fprintf(out, "==> Avvio %s/%s [%s] (%d vCPU, %s RAM, SSH %s:%d, SPICE %s:%d)...\n",
		archCfg.Name, profCfg.Name, modeLabel, profCfg.SMP, profCfg.RAM, profCfg.SSHBind, archCfg.SSHPort, profCfg.VNCHost, vncPort)
	if isoPath != "" {
		fmt.Fprintf(out, "==> Boot da ISO (%s): %s\n", archCfg.CDROMBus, isoPath)
	}

	libDir := filepath.Join(paths.RuntimeDir, "lib")
	cmd := exec.Command(qemuBinPath, qemuArgs...)
	cmd.Env = append(os.Environ(),
		"LD_LIBRARY_PATH="+libDir,
		"QEMU_MODULE_DIR="+filepath.Join(libDir, "qemu"),
	)
	cmd.Stdout = out
	cmd.Stderr = errOut

	if opts.Daemon {
		if err := cmd.Run(); err != nil {
			cleanupRunFiles(paths, archCfg.Name)
			return fmt.Errorf("avvio QEMU in background fallito: %w", err)
		}
		if rawPID, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID))); err == nil {
				st.PID = pid
				_ = saveState(paths, st)
			}
		}
		fmt.Fprintf(out, "==> VM '%s/%s' attiva in background (PID %d).\n", archCfg.Name, profCfg.Name, st.PID)
		fmt.Fprintf(out, "    - Log seriale: ./lab logs %s -f\n", archCfg.Name)
		fmt.Fprintf(out, "    - Connessione: ./lab connect %s\n", archCfg.Name)
		fmt.Fprintf(out, "    - Arresto:     ./lab stop %s\n", archCfg.Name)
		return nil
	}

	// Modalità foreground: inoltra segnali e pulisce i file in run/ alla chiusura di QEMU
	cmd.Stdin = os.Stdin
	if err := cmd.Start(); err != nil {
		cleanupRunFiles(paths, archCfg.Name)
		return fmt.Errorf("avvio QEMU fallito: %w", err)
	}
	st.PID = cmd.Process.Pid
	_ = saveState(paths, st)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- cmd.Wait()
	}()

	var runErr error
	select {
	case runErr = <-doneCh:
	case sig := <-sigCh:
		_ = cmd.Process.Signal(sig)
		runErr = <-doneCh
	}
	signal.Stop(sigCh)
	cleanupRunFiles(paths, archCfg.Name)
	return runErr
}

// StopOne arresta in modo pulito una singola architettura (QMP system_powerdown -> SIGTERM -> SIGKILL).
func StopOne(paths config.Paths, arch string, opts StopOptions, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, arch)
	if err != nil {
		return err
	}

	pid, st, running := GetRunningPID(paths, archCfg)
	if !running {
		fmt.Fprintf(out, "==> [%s] Nessun processo %s in esecuzione.\n", archCfg.Name, archCfg.QemuBin)
		cleanupRunFiles(paths, archCfg.Name)
		return nil
	}

	profNote := ""
	if st.Profile != "" {
		profNote = fmt.Sprintf(", profilo '%s'", st.Profile)
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	// 1. Tentativo di spegnimento pulito del guest tramite socket QMP (se non è stato richiesto --force)
	qmpSock := st.QMPSocket
	if qmpSock == "" {
		qmpSock = qmpSocketPath(paths, archCfg.Name)
	}
	if !opts.Force {
		if _, err := os.Stat(qmpSock); err == nil {
			if err := qmp.SystemPowerdown(qmpSock, 1500*time.Millisecond); err == nil {
				fmt.Fprintf(out, "==> [%s] Inviato spegnimento ACPI/QMP a %s (PID %d%s)...\n", archCfg.Name, archCfg.QemuBin, pid, profNote)
				if waitForExit(pid, timeout) {
					cleanupRunFiles(paths, archCfg.Name)
					fmt.Fprintf(out, "==> [%s] Istanza spenta in modo pulito via QMP.\n", archCfg.Name)
					return nil
				}
			}
		}
	}

	// 2. Invio SIGTERM a QEMU (flush cache dischi qcow2 e chiusura immediata)
	fmt.Fprintf(out, "==> [%s] Invio SIGTERM a %s (PID %d%s)...\n", archCfg.Name, archCfg.QemuBin, pid, profNote)
	_ = syscall.Kill(pid, syscall.SIGTERM)

	if waitForExit(pid, timeout) {
		cleanupRunFiles(paths, archCfg.Name)
		fmt.Fprintf(out, "==> [%s] Istanza fermata in modo pulito.\n", archCfg.Name)
		return nil
	}

	// 3. Fallback SIGKILL
	fmt.Fprintf(out, "==> [%s] Processo ancora attivo, invio SIGKILL...\n", archCfg.Name)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	_ = waitForExit(pid, 2*time.Second)
	cleanupRunFiles(paths, archCfg.Name)
	fmt.Fprintf(out, "==> [%s] Terminato forzatamente.\n", archCfg.Name)
	return nil
}

func waitForExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !isProcessAlive(pid) {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return !isProcessAlive(pid)
}

// Reset elimina disco qcow2 e NVRAM della VM <arch>/<profilo>.
func Reset(paths config.Paths, arch, profile string, force bool, in io.Reader, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, arch)
	if err != nil {
		return err
	}
	if profile == "" {
		profile = "test"
	}
	profCfg, err := config.LoadProfile(paths, profile)
	if err != nil {
		return err
	}

	if pid, activeState, running := GetRunningPID(paths, archCfg); running {
		if activeState.Profile == "" || activeState.Profile == profCfg.Name {
			return fmt.Errorf("la VM '%s/%s' è in esecuzione (PID %d). Fermala prima con './lab stop %s'",
				archCfg.Name, profCfg.Name, pid, archCfg.Name)
		}
	}

	vmDir := filepath.Join(paths.VMsDir, archCfg.Name, profCfg.Name)
	if _, err := os.Stat(vmDir); os.IsNotExist(err) {
		fmt.Fprintf(out, "==> Nessuno stato da rimuovere per '%s/%s'.\n", archCfg.Name, profCfg.Name)
		return nil
	}

	if profCfg.ProtectReset && !force {
		fmt.Fprintf(out, "ATTENZIONE: il profilo '%s' è protetto. Eliminare definitivamente %s? [y/N] ", profCfg.Name, vmDir)
		reader := bufio.NewReader(in)
		ans, _ := reader.ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(ans)) {
		case "y", "yes":
		default:
			return fmt.Errorf("operazione annullata")
		}
	}

	if err := os.RemoveAll(vmDir); err != nil {
		return fmt.Errorf("rimozione %s: %w", vmDir, err)
	}
	fmt.Fprintf(out, "==> Reset completato per '%s/%s' (%s rimosso).\n", archCfg.Name, profCfg.Name, vmDir)
	return nil
}

// CollectStatus raccoglie lo stato completo di tutte le architetture configurate.
func CollectStatus(paths config.Paths) ([]StatusRow, error) {
	archs, err := config.ListArchs(paths)
	if err != nil {
		return nil, err
	}
	profiles, err := config.ListProfiles(paths)
	if err != nil {
		return nil, err
	}

	rows := make([]StatusRow, 0, len(archs))
	for _, a := range archs {
		archCfg, err := config.LoadArch(paths, a)
		if err != nil {
			return nil, err
		}

		row := StatusRow{
			Arch:         a,
			RuntimeReady: IsRuntimeReady(paths, archCfg),
			SSHPort:      archCfg.SSHPort,
			VNCPort:      archCfg.VNCPort(),
		}

		if pid, st, running := GetRunningPID(paths, archCfg); running {
			row.Running = true
			row.PID = pid
			row.ActiveProf = st.Profile
			row.Daemon = st.Daemon
			if st.SSHPort > 0 {
				row.SSHPort = st.SSHPort
			}
			if st.VNCPort > 0 {
				row.VNCPort = st.VNCPort
			}
			qmpSock := st.QMPSocket
			if qmpSock == "" {
				qmpSock = qmpSocketPath(paths, a)
			}
			if qst, err := qmp.QueryStatus(qmpSock, 400*time.Millisecond); err == nil {
				row.QMPStatus = qst
			}
		}

		for _, p := range profiles {
			disk := filepath.Join(paths.VMsDir, a, p, "disk.qcow2")
			if st, err := os.Stat(disk); err == nil && !st.IsDir() {
				row.Disks = append(row.Disks, p)
			}
		}

		rows = append(rows, row)
	}
	return rows, nil
}

// Connect sostituisce il processo corrente (exec) con il client richiesto (ssh, remote-viewer o tunnel).
func Connect(paths config.Paths, arch string, extraArgs []string, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, arch)
	if err != nil {
		return err
	}
	defaults, err := config.LoadDefaults(paths)
	if err != nil {
		return err
	}

	_, activeState, running := GetRunningPID(paths, archCfg)
	profile := activeState.Profile
	if profile == "" {
		profile = "furnace"
	}

	args := extraArgs
	if len(args) > 0 && config.IsKnownProfile(paths, args[0]) {
		profile = args[0]
		args = args[1:]
	}

	profCfg, err := config.LoadProfile(paths, profile)
	if err != nil {
		return err
	}

	mode := "ssh"
	sshUser := defaults.DefaultSSHUser
	tunnelTarget := fmt.Sprintf("%s@%s", defaults.DefaultSSHUser, defaults.RemoteTunnelHost)

	if len(args) > 0 {
		switch args[0] {
		case "ssh":
			mode = "ssh"
			if len(args) > 1 {
				sshUser = args[1]
			}
		case "viewer", "remote-viewer":
			mode = "viewer"
		case "tunnel":
			mode = "tunnel"
			if len(args) > 1 {
				tunnelTarget = args[1]
			}
		default:
			mode = "ssh"
			sshUser = args[0]
		}
	}

	sshPort := archCfg.SSHPort
	vncPort := archCfg.VNCPort()
	if running {
		if activeState.SSHPort > 0 {
			sshPort = activeState.SSHPort
		}
		if activeState.VNCPort > 0 {
			vncPort = activeState.VNCPort
		}
	}

	var bin string
	var argv []string

	switch mode {
	case "viewer":
		url := fmt.Sprintf("spice://%s:%d", profCfg.VNCHost, vncPort)
		fmt.Fprintf(out, "==> Apertura remote-viewer (%s/%s) su %s...\n", archCfg.Name, profCfg.Name, url)
		bin = "remote-viewer"
		argv = []string{"remote-viewer", url}
	case "tunnel":
		fmt.Fprintf(out, "==> Apertura tunnel SSH SPICE locale %d -> %s:127.0.0.1:%d\n", vncPort, tunnelTarget, vncPort)
		fmt.Fprintf(out, "    (In un altro terminale apri: remote-viewer spice://127.0.0.1:%d)\n", vncPort)
		bin = "ssh"
		argv = []string{"ssh", "-N", "-L", fmt.Sprintf("%d:127.0.0.1:%d", vncPort, vncPort), tunnelTarget}
	default:
		fmt.Fprintf(out, "==> SSH (%s/%s): %s@127.0.0.1:%d...\n", archCfg.Name, profCfg.Name, sshUser, sshPort)
		bin = "ssh"
		argv = []string{
			"ssh",
			"-o", "StrictHostKeyChecking=no",
			"-o", "UserKnownHostsFile=/dev/null",
			"-o", "LogLevel=ERROR",
			"-p", strconv.Itoa(sshPort),
			fmt.Sprintf("%s@127.0.0.1", sshUser),
		}
	}

	binPath, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("comando '%s' non trovato nel PATH: %w", bin, err)
	}
	return syscall.Exec(binPath, argv, os.Environ())
}

// TailLogs mostra le ultime righe del log seriale di una VM e, se follow=true, rimane in ascolto.
func TailLogs(paths config.Paths, arch string, lines int, follow bool, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, arch)
	if err != nil {
		return err
	}
	logPath := LogFilePath(paths, archCfg.Name)
	f, err := os.Open(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("nessun file di log presente per '%s' (%s).\nAvvia la VM con './lab start %s -d' per registrare la console seriale", arch, logPath, arch)
		}
		return err
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if lines > 0 && len(data) > 0 {
		allLines := bytes.Split(data, []byte("\n"))
		// Se termina con \n, l'ultimo elemento è vuoto
		end := len(allLines)
		hasTrailingNL := len(data) > 0 && data[len(data)-1] == '\n'
		if hasTrailingNL && end > 0 {
			end--
		}
		start := 0
		if end > lines {
			start = end - lines
		}
		if start < end {
			chunk := bytes.Join(allLines[start:end], []byte("\n"))
			_, _ = out.Write(chunk)
			if hasTrailingNL {
				_, _ = out.Write([]byte("\n"))
			}
		}
	} else if len(data) > 0 {
		_, _ = out.Write(data)
	}

	if !follow {
		return nil
	}

	offset := int64(len(data))
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	buf := make([]byte, 4096)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-sigCh:
			return nil
		case <-ticker.C:
			st, err := os.Stat(logPath)
			if err != nil {
				continue
			}
			if st.Size() < offset {
				// File troncato (nuovo avvio VM)
				_ = f.Close()
				nf, err := os.Open(logPath)
				if err != nil {
					continue
				}
				f = nf
				offset = 0
			}
			for {
				n, err := f.ReadAt(buf, offset)
				if n > 0 {
					_, _ = out.Write(buf[:n])
					offset += int64(n)
				}
				if err != nil || n == 0 {
					break
				}
			}
		}
	}
}

func splitResolution(res string) (string, string) {
	x, y, ok := strings.Cut(res, "x")
	if !ok || x == "" || y == "" {
		return "1280", "720"
	}
	return x, y
}

func createQcow2(diskPath, size string, out io.Writer) error {
	cmd := exec.Command("qemu-img", "create", "-f", "qcow2", diskPath, size)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("qemu-img create fallito: %w", err)
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Chmod(mode)
}
