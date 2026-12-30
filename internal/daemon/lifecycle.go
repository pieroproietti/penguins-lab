package daemon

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

// BackgroundOptions configures background daemon startup of `labdaemon`.
type BackgroundOptions struct {
	Addr         string
	SocketPath   string
	Executable   string // optional path to `labdaemon`; falls back to sibling `labdaemon` or `<self> __daemon`
	ExtraArgs    []string
	ExtraEnv     []string
	ReadyTimeout time.Duration
}

// PIDFilePath returns `<RunDir>/labdaemon.pid`.
func PIDFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "labdaemon.pid")
}

// LogFilePath returns `<RunDir>/labdaemon.log`.
func LogFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "labdaemon.log")
}

// GetStatus reports whether `labdaemon` is alive according to `run/labdaemon.pid`.
func GetStatus(paths config.Paths) (pid int, addr string, running bool) {
	raw, err := os.ReadFile(PIDFilePath(paths))
	if err != nil {
		return 0, "", false
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil || n <= 0 {
		return 0, "", false
	}
	alive, detectedAddr := inspectDaemonProcess(n)
	if !alive {
		return 0, "", false
	}
	if detectedAddr == "" {
		detectedAddr = DefaultAddr
	}
	return n, detectedAddr, true
}

// StartBackground spawns `labdaemon` in a detached session (`setsid`) and waits until its TCP listener accepts connections.
func StartBackground(paths config.Paths, opts BackgroundOptions, out io.Writer) error {
	addr, err := ResolveLoopbackAddr(opts.Addr)
	if err != nil {
		return err
	}
	sockPath := strings.TrimSpace(opts.SocketPath)
	if sockPath == "" {
		sockPath = paths.DaemonSocketPath()
	}

	if pid, activeAddr, running := GetStatus(paths); running {
		if out != nil {
			fmt.Fprintf(out, "==> labdaemon already running on http://%s (PID %d)\n", activeAddr, pid)
		}
		return nil
	}

	pidPath := PIDFilePath(paths)
	logPath := LogFilePath(paths)
	_ = os.Remove(pidPath)

	if err := os.MkdirAll(paths.RunDir, 0o755); err != nil {
		return fmt.Errorf("create run dir %s: %w", paths.RunDir, err)
	}
	if paths.LabDir != "" {
		if err := os.MkdirAll(paths.LabDir, 0o755); err != nil {
			return fmt.Errorf("create data dir %s: %w", paths.LabDir, err)
		}
	}

	exe, baseArgs, err := resolveDaemonCommand(opts.Executable, opts.ExtraArgs)
	if err != nil {
		return err
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", logPath, err)
	}
	_ = logFile.Chmod(0o600)
	defer logFile.Close()

	cmdArgs := append([]string(nil), baseArgs...)
	cmdArgs = append(cmdArgs, "--addr", addr, "--socket", sockPath)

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
		return fmt.Errorf("start labdaemon: %w", err)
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
		readyTimeout = 4 * time.Second
	}
	deadline := time.Now().Add(readyTimeout)

	for time.Now().Before(deadline) {
		select {
		case waitErr := <-exitCh:
			_ = os.Remove(pidPath)
			return fmt.Errorf("labdaemon exited immediately (%v)", waitErr)
		default:
		}
		conn, dialErr := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			if out != nil {
				fmt.Fprintf(out, "==> labdaemon started on http://%s (socket: %s, PID %d)\n", addr, sockPath, pid)
			}
			return nil
		}
		time.Sleep(40 * time.Millisecond)
	}

	_ = syscall.Kill(pid, syscall.SIGKILL)
	_ = os.Remove(pidPath)
	return fmt.Errorf("timed out starting labdaemon on %s (check %s)", addr, logPath)
}

// StopBackground stops a running `labdaemon` via `run/labdaemon.pid`.
func StopBackground(paths config.Paths, timeout time.Duration, out io.Writer) error {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	pidPath := PIDFilePath(paths)
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil || pid <= 0 {
		_ = os.Remove(pidPath)
		return nil
	}
	if alive, _ := inspectDaemonProcess(pid); !alive {
		_ = os.Remove(pidPath)
		_ = os.Remove(paths.DaemonSocketPath())
		return nil
	}

	_ = syscall.Kill(pid, syscall.SIGTERM)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if alive, _ := inspectDaemonProcess(pid); !alive {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if alive, _ := inspectDaemonProcess(pid); alive {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	_ = os.Remove(pidPath)
	_ = os.Remove(paths.DaemonSocketPath())
	if out != nil {
		fmt.Fprintf(out, "==> labdaemon stopped (PID %d).\n", pid)
	}
	return nil
}

func resolveDaemonCommand(explicitExe string, extraArgs []string) (string, []string, error) {
	if strings.TrimSpace(explicitExe) != "" {
		return strings.TrimSpace(explicitExe), extraArgs, nil
	}
	selfExe, err := os.Executable()
	if err == nil {
		sibling := filepath.Join(filepath.Dir(selfExe), "labdaemon")
		if st, sErr := os.Stat(sibling); sErr == nil && !st.IsDir() {
			return sibling, extraArgs, nil
		}
	}
	if found, lErr := exec.LookPath("labdaemon"); lErr == nil {
		return found, extraArgs, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("locate labdaemon binary: %w", err)
	}
	// Fallback: `lab __daemon` internal entrypoint so single-binary test environments work seamlessly too.
	args := append([]string(nil), extraArgs...)
	args = append(args, "__daemon")
	return selfExe, args, nil
}

func inspectDaemonProcess(pid int) (alive bool, addr string) {
	if pid <= 0 {
		return false, ""
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false, ""
	}
	if statRaw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat")); err == nil {
		s := string(statRaw)
		if idx := strings.LastIndexByte(s, ')'); idx >= 0 && idx+2 < len(s) && s[idx+2] == 'Z' {
			return false, ""
		}
	}
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil || len(cmdline) == 0 {
		return err != nil, ""
	}
	parts := strings.Split(string(cmdline), "\x00")
	matched := false
	for i := 0; i < len(parts); i++ {
		tok := parts[i]
		base := filepath.Base(tok)
		if base == "labdaemon" || tok == "__daemon" || strings.HasSuffix(base, ".test") {
			matched = true
		}
		if tok == "--addr" && i+1 < len(parts) {
			addr = parts[i+1]
		} else if strings.HasPrefix(tok, "--addr=") {
			addr = strings.TrimPrefix(tok, "--addr=")
		}
	}
	if !matched {
		return false, ""
	}
	return true, addr
}

func removeOwnPIDFile(pidPath string) {
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return
	}
	if n, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && n == os.Getpid() {
		_ = os.Remove(pidPath)
	}
}
