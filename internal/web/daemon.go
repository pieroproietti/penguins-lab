package web

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// DaemonOptions configura l'avvio in background del server Web (`lab start`).
type DaemonOptions struct {
	Addr         string
	Executable   string
	ExtraArgs    []string
	ExtraEnv     []string
	ReadyTimeout time.Duration
}

// PIDFilePath restituisce il percorso del PID file del demone Web (run/web.pid).
func PIDFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "web.pid")
}

// LogFilePath restituisce il percorso del file di log del demone Web (run/web.log).
func LogFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "web.log")
}

// GetDaemonStatus verifica se run/web.pid esiste e punta a un processo Web attivo.
func GetDaemonStatus(paths config.Paths) (pid int, addr string, running bool) {
	raw, err := os.ReadFile(PIDFilePath(paths))
	if err != nil {
		return 0, "", false
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil || n <= 0 {
		return 0, "", false
	}
	alive, detectedAddr := inspectWebProcess(n)
	if !alive {
		return 0, "", false
	}
	if detectedAddr == "" {
		detectedAddr = DefaultAddr
	}
	return n, detectedAddr, true
}

// StartDaemon avvia il server Web in background (setsid) registrando PID e log in run/.
// Se il demone è già attivo, lo segnala su out e termina senza errore.
func StartDaemon(paths config.Paths, opts DaemonOptions, out io.Writer) error {
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = DefaultAddr
	}

	if pid, activeAddr, running := GetDaemonStatus(paths); running {
		fmt.Fprintf(out, "==> Penguins Lab Web UI già attiva su http://%s (PID %d)\n",
			displayHTTPAddr(activeAddr), pid)
		return nil
	}

	pidPath := PIDFilePath(paths)
	logPath := LogFilePath(paths)
	_ = os.Remove(pidPath)

	if err := os.MkdirAll(paths.RunDir, 0o775); err != nil {
		return fmt.Errorf("creazione directory run %s: %w", paths.RunDir, err)
	}
	if paths.LabDir != "" {
		if err := os.MkdirAll(paths.LabDir, 0o775); err != nil {
			return fmt.Errorf("creazione directory dati %s: %w", paths.LabDir, err)
		}
	}

	exe := strings.TrimSpace(opts.Executable)
	if exe == "" {
		resolvedExe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("determinazione eseguibile corrente: %w", err)
		}
		exe = resolvedExe
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o664)
	if err != nil {
		return fmt.Errorf("apertura log %s: %w", logPath, err)
	}
	defer logFile.Close()

	cmdArgs := make([]string, 0, len(opts.ExtraArgs)+3)
	cmdArgs = append(cmdArgs, opts.ExtraArgs...)
	cmdArgs = append(cmdArgs, "web", "--addr", addr)

	cmd := exec.Command(exe, cmdArgs...)
	cmd.Dir = paths.LabDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(),
		config.EnvLabHome+"="+paths.LabDir,
		config.EnvLabISODir+"="+paths.ISODir,
	)
	if len(opts.ExtraEnv) > 0 {
		cmd.Env = append(cmd.Env, opts.ExtraEnv...)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("avvio demone Web UI fallito: %w", err)
	}

	pid := cmd.Process.Pid
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("scrittura %s: %w", pidPath, err)
	}

	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()

	readyTimeout := opts.ReadyTimeout
	if readyTimeout <= 0 {
		readyTimeout = 3 * time.Second
	}
	dialTarget := dialableAddr(addr)
	deadline := time.Now().Add(readyTimeout)

	for time.Now().Before(deadline) {
		select {
		case waitErr := <-exitCh:
			_ = os.Remove(pidPath)
			return formatDaemonExitError(addr, logPath, waitErr)
		default:
		}

		conn, dialErr := net.DialTimeout("tcp", dialTarget, 150*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			select {
			case waitErr := <-exitCh:
				_ = os.Remove(pidPath)
				return formatDaemonExitError(addr, logPath, waitErr)
			default:
			}
			fmt.Fprintf(out, "==> Penguins Lab Web UI avviata su http://%s (PID %d, log: %s)\n",
				displayHTTPAddr(addr), pid, logPath)
			return nil
		}

		select {
		case waitErr := <-exitCh:
			_ = os.Remove(pidPath)
			return formatDaemonExitError(addr, logPath, waitErr)
		case <-time.After(40 * time.Millisecond):
		}
	}

	_ = syscall.Kill(pid, syscall.SIGKILL)
	_ = os.Remove(pidPath)
	return fmt.Errorf("timeout avvio Web UI su %s (controlla %s)", addr, logPath)
}

// StopDaemon arresta il demone Web attivo leggendo run/web.pid (SIGTERM con attesa fino a timeout, poi SIGKILL).
// Se il demone non è attivo o il PID file è stantio, ripulisce run/web.pid senza restituire errore.
func StopDaemon(paths config.Paths, timeout time.Duration, out io.Writer) error {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	pidPath := PIDFilePath(paths)
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(out, "==> Penguins Lab Web UI non è attiva.")
			return nil
		}
		return fmt.Errorf("lettura %s: %w", pidPath, err)
	}

	pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil || pid <= 0 {
		_ = os.Remove(pidPath)
		fmt.Fprintf(out, "==> Penguins Lab Web UI non attiva (rimosso PID file non valido %s).\n", pidPath)
		return nil
	}

	if alive, _ := inspectWebProcess(pid); !alive {
		_ = os.Remove(pidPath)
		fmt.Fprintf(out, "==> Penguins Lab Web UI non attiva (rimosso PID file stantio %s, PID %d).\n", pidPath, pid)
		return nil
	}

	_ = syscall.Kill(pid, syscall.SIGTERM)
	if !waitForWebExit(pid, timeout) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_ = waitForWebExit(pid, 500*time.Millisecond)
	}
	_ = os.Remove(pidPath)
	fmt.Fprintf(out, "==> Penguins Lab Web UI arrestata (PID %d).\n", pid)
	return nil
}

func waitForWebExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if alive, _ := inspectWebProcess(pid); !alive {
			return true
		}
		time.Sleep(40 * time.Millisecond)
	}
	alive, _ := inspectWebProcess(pid)
	return !alive
}

func inspectWebProcess(pid int) (alive bool, addr string) {
	if pid <= 0 {
		return false, ""
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false, ""
	}

	// Evita falsi positivi su processi zombie in /proc/<pid>/stat
	if statRaw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat")); err == nil {
		s := string(statRaw)
		if idx := strings.LastIndexByte(s, ')'); idx >= 0 && idx+2 < len(s) {
			if s[idx+2] == 'Z' {
				return false, ""
			}
		}
	}

	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil || len(cmdline) == 0 {
		return err != nil, ""
	}

	parts := strings.Split(string(cmdline), "\x00")
	hasWebSubcmd := false
	for i := 0; i < len(parts); i++ {
		tok := parts[i]
		if tok == "web" {
			hasWebSubcmd = true
		}
		if tok == "--addr" && i+1 < len(parts) && parts[i+1] != "" {
			addr = parts[i+1]
		} else if strings.HasPrefix(tok, "--addr=") {
			addr = strings.TrimPrefix(tok, "--addr=")
		}
	}
	if !hasWebSubcmd {
		return false, ""
	}
	return true, addr
}

func dialableAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	switch strings.TrimSpace(host) {
	case "", "0.0.0.0", "::":
		return net.JoinHostPort("127.0.0.1", port)
	default:
		return net.JoinHostPort(host, port)
	}
}

func displayHTTPAddr(addr string) string {
	return dialableAddr(addr)
}

func removeOwnPIDFile(paths config.Paths) {
	pidPath := PIDFilePath(paths)
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return
	}
	if n, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && n == os.Getpid() {
		_ = os.Remove(pidPath)
	}
}

func formatDaemonExitError(addr, logPath string, waitErr error) error {
	tail := ""
	if raw, err := os.ReadFile(logPath); err == nil && len(raw) > 0 {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		tail = strings.TrimSpace(strings.Join(lines, " | "))
	}
	if tail != "" {
		return fmt.Errorf("demone Web UI su %s terminato subito (%v): %s", addr, waitErr, tail)
	}
	return fmt.Errorf("demone Web UI su %s terminato subito: %w", addr, waitErr)
}
