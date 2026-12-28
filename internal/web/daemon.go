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
	"github.com/pieroproietti/penguins-lab/internal/i18n"
)

// DaemonOptions configures background startup of the Web server (`lab start`).
type DaemonOptions struct {
	Addr         string
	Host         string
	Port         string
	Executable   string
	ExtraArgs    []string
	ExtraEnv     []string
	ReadyTimeout time.Duration
}

// PIDFilePath returns the Web daemon PID file path (run/web.pid).
func PIDFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "web.pid")
}

// LogFilePath returns the Web daemon log file path (run/web.log).
func LogFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "web.log")
}

// GetDaemonStatus checks whether run/web.pid exists and points to a running Web process.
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
	} else if norm, normErr := NormalizeListenAddr(detectedAddr); normErr == nil {
		detectedAddr = norm
	}
	return n, detectedAddr, true
}

// StartDaemon starts the Web server in the background (setsid), recording PID and logs in run/.
// If the daemon is already running, it reports the URL on out and returns without error.
func StartDaemon(paths config.Paths, opts DaemonOptions, out io.Writer) error {
	addr, err := ResolveListenAddr(opts.Addr, opts.Host, opts.Port)
	if err != nil {
		return err
	}

	if pid, activeAddr, running := GetDaemonStatus(paths); running {
		fmt.Fprintln(out, i18n.T("cli.web.already_running", "addr", displayHTTPAddr(activeAddr), "pid", pid))
		return nil
	}

	pidPath := PIDFilePath(paths)
	logPath := LogFilePath(paths)
	_ = os.Remove(pidPath)

	if err := os.MkdirAll(paths.RunDir, 0o700); err != nil {
		return fmt.Errorf("create run directory %s: %w", paths.RunDir, err)
	}
	if paths.LabDir != "" {
		if err := os.MkdirAll(paths.LabDir, 0o775); err != nil {
			return fmt.Errorf("create data directory %s: %w", paths.LabDir, err)
		}
	}

	exe := strings.TrimSpace(opts.Executable)
	if exe == "" {
		resolvedExe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("determine current executable: %w", err)
		}
		exe = resolvedExe
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log %s: %w", logPath, err)
	}
	_ = logFile.Chmod(0o600)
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
		i18n.EnvLang+"="+i18n.Current(),
	)
	if len(opts.ExtraEnv) > 0 {
		cmd.Env = append(cmd.Env, opts.ExtraEnv...)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start Web UI daemon: %w", err)
	}

	pid := cmd.Process.Pid
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("write %s: %w", pidPath, err)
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
			fmt.Fprintln(out, i18n.T("cli.web.started", "addr", displayHTTPAddr(addr), "pid", pid, "log", logPath))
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
	return fmt.Errorf("timed out starting Web UI on %s (check %s)", addr, logPath)
}

// StopDaemon stops the active Web daemon using run/web.pid (SIGTERM up to timeout, then SIGKILL).
// If the daemon is not running or the PID file is stale, it cleans up run/web.pid without error.
func StopDaemon(paths config.Paths, timeout time.Duration, out io.Writer) error {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	pidPath := PIDFilePath(paths)
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(out, i18n.T("cli.web.not_running"))
			return nil
		}
		return fmt.Errorf("read %s: %w", pidPath, err)
	}

	pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil || pid <= 0 {
		_ = os.Remove(pidPath)
		fmt.Fprintf(out, "==> Penguins Lab Web UI is not running (removed invalid PID file %s).\n", pidPath)
		return nil
	}

	if alive, _ := inspectWebProcess(pid); !alive {
		_ = os.Remove(pidPath)
		fmt.Fprintf(out, "==> Penguins Lab Web UI is not running (removed stale PID file %s, PID %d).\n", pidPath, pid)
		return nil
	}

	_ = syscall.Kill(pid, syscall.SIGTERM)
	if !waitForWebExit(pid, timeout) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_ = waitForWebExit(pid, 500*time.Millisecond)
	}
	_ = os.Remove(pidPath)
	fmt.Fprintln(out, i18n.T("cli.web.stopped", "pid", pid))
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

	// Avoid false positives on zombie processes in /proc/<pid>/stat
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
		if (tok == "--addr" || tok == "--bind") && i+1 < len(parts) && parts[i+1] != "" {
			addr = parts[i+1]
		} else if strings.HasPrefix(tok, "--addr=") {
			addr = strings.TrimPrefix(tok, "--addr=")
		} else if strings.HasPrefix(tok, "--bind=") {
			addr = strings.TrimPrefix(tok, "--bind=")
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
		return fmt.Errorf("Web UI daemon on %s exited immediately (%v): %s", addr, waitErr, tail)
	}
	return fmt.Errorf("Web UI daemon on %s exited immediately: %w", addr, waitErr)
}
