package proxy

import (
	"crypto/tls"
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

	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
)

// StackOptions configures background startup of the `labdaemon` + `labproxy` pair (`sudo lab web start`).
type StackOptions struct {
	BindAddr         string
	Host             string
	Port             string
	DaemonAddr       string
	ProxyUser        string
	DropPrivileges   bool
	DaemonExecutable string
	ProxyExecutable  string
	ExtraArgs        []string
	ExtraEnv         []string
	ReadyTimeout     time.Duration
}

// PIDFilePath returns `<RunDir>/labproxy.pid` (with legacy `run/web.pid` cleanup in StopStack).
func PIDFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "labproxy.pid")
}

// LogFilePath returns `<RunDir>/labproxy.log`.
func LogFilePath(paths config.Paths) string {
	return filepath.Join(paths.RunDir, "labproxy.log")
}

// GetStatus reports whether `labproxy` is alive according to `run/labproxy.pid`.
func GetStatus(paths config.Paths) (pid int, addr string, running bool) {
	raw, err := os.ReadFile(PIDFilePath(paths))
	if err != nil {
		return 0, "", false
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil || n <= 0 {
		return 0, "", false
	}
	alive, detectedAddr := inspectProxyProcess(n)
	if !alive {
		return 0, "", false
	}
	if detectedAddr == "" {
		detectedAddr = DefaultAddr
	}
	return n, detectedAddr, true
}

// StartStack starts `labdaemon` (on `127.0.0.1:7085` + `labdaemon.sock`) followed by `labproxy` (HTTPS `:7006`),
// replicating Proxmox VE's `pvedaemon` + `pveproxy` architecture even on non-systemd environments.
func StartStack(paths config.Paths, opts StackOptions, out io.Writer) error {
	proxyAddr, err := ResolveListenAddr(opts.BindAddr, opts.Host, opts.Port)
	if err != nil {
		return err
	}
	daemonAddr := strings.TrimSpace(opts.DaemonAddr)
	if daemonAddr == "" {
		daemonAddr = strings.TrimSpace(os.Getenv(daemon.EnvDaemonAddr))
	}
	if daemonAddr == "" {
		daemonAddr = daemon.DefaultAddr
	}

	proxyUser := strings.TrimSpace(opts.ProxyUser)
	if proxyUser == "" {
		proxyUser = "www-data"
	}

	// Pre-create Ed25519/CSRF keys and TLS cert as root before starting unprivileged labproxy.
	if _, err := auth.EnsureKeys(paths, proxyUser); err != nil {
		return err
	}
	if _, _, err := EnsureTLSConfig(paths, "", proxyUser); err != nil {
		return err
	}

	// 1. Ensure labdaemon is running first (`After=labdaemon.service` equivalent).
	if err := daemon.StartBackground(paths, daemon.BackgroundOptions{
		Addr:         daemonAddr,
		Executable:   opts.DaemonExecutable,
		ExtraArgs:    opts.ExtraArgs,
		ExtraEnv:     opts.ExtraEnv,
		ReadyTimeout: opts.ReadyTimeout,
	}, out); err != nil {
		return err
	}

	// 2. Start labproxy if not already running.
	if pid, activeAddr, running := GetStatus(paths); running {
		if out != nil {
			fmt.Fprintln(out, i18n.T("cli.web.already_running", "addr", displayProxyAddr(activeAddr), "pid", pid))
		}
		return nil
	}

	pidPath := PIDFilePath(paths)
	logPath := LogFilePath(paths)
	_ = os.Remove(pidPath)

	exe, baseArgs, err := resolveProxyCommand(opts.ProxyExecutable, opts.ExtraArgs)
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
	cmdArgs = append(cmdArgs, "--bind", proxyAddr, "--daemon-addr", daemonAddr)
	if opts.DropPrivileges {
		cmdArgs = append(cmdArgs, "--drop-privileges")
	}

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
		return fmt.Errorf("start labproxy: %w", err)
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
	dialAddr := dialableAddr(proxyAddr)
	deadline := time.Now().Add(readyTimeout)
	tlsDialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 200 * time.Millisecond},
		Config:    &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12},
	}

	for time.Now().Before(deadline) {
		select {
		case waitErr := <-exitCh:
			_ = os.Remove(pidPath)
			return fmt.Errorf("labproxy on %s exited immediately: %w", proxyAddr, waitErr)
		default:
		}
		conn, dialErr := tlsDialer.Dial("tcp", dialAddr)
		if dialErr == nil {
			_ = conn.Close()
			if out != nil {
				fmt.Fprintf(out, "==> Penguins Lab Web UI (labproxy) started on https://%s (PID %d, log: %s)\n",
					displayProxyAddr(proxyAddr), pid, logPath)
			}
			return nil
		}
		time.Sleep(40 * time.Millisecond)
	}

	_ = syscall.Kill(pid, syscall.SIGKILL)
	_ = os.Remove(pidPath)
	return fmt.Errorf("timed out starting labproxy on %s (check %s)", proxyAddr, logPath)
}

// StopStack stops `labproxy` and `labdaemon` (and cleans up any stale `web.pid`, `labproxy.pid`, `labdaemon.pid`).
func StopStack(paths config.Paths, timeout time.Duration, out io.Writer) error {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	stoppedAny := false

	// Clean up legacy run/web.pid if present (stale or running).
	legacyPID := filepath.Join(paths.RunDir, "web.pid")
	if raw, err := os.ReadFile(legacyPID); err == nil {
		if pid, cErr := strconv.Atoi(strings.TrimSpace(string(raw))); cErr == nil && pid > 0 {
			if alive, _ := inspectProxyProcess(pid); alive {
				terminatePID(pid, timeout)
				stoppedAny = true
			}
		}
		_ = os.Remove(legacyPID)
	}

	proxyPIDPath := PIDFilePath(paths)
	if raw, err := os.ReadFile(proxyPIDPath); err == nil {
		if pid, cErr := strconv.Atoi(strings.TrimSpace(string(raw))); cErr == nil && pid > 0 {
			if alive, _ := inspectProxyProcess(pid); alive {
				terminatePID(pid, timeout)
				stoppedAny = true
				if out != nil {
					fmt.Fprintf(out, "==> labproxy stopped (PID %d).\n", pid)
				}
			}
		}
		_ = os.Remove(proxyPIDPath)
	}

	if _, _, dRunning := daemon.GetStatus(paths); dRunning {
		stoppedAny = true
	}
	if err := daemon.StopBackground(paths, timeout, out); err != nil {
		return err
	}

	if !stoppedAny && out != nil {
		fmt.Fprintln(out, i18n.T("cli.web.not_running"))
	}
	return nil
}

func terminatePID(pid int, timeout time.Duration) {
	_ = syscall.Kill(pid, syscall.SIGTERM)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

func resolveProxyCommand(explicitExe string, extraArgs []string) (string, []string, error) {
	if strings.TrimSpace(explicitExe) != "" {
		return strings.TrimSpace(explicitExe), extraArgs, nil
	}
	selfExe, err := os.Executable()
	if err == nil {
		sibling := filepath.Join(filepath.Dir(selfExe), "labproxy")
		if st, sErr := os.Stat(sibling); sErr == nil && !st.IsDir() {
			return sibling, extraArgs, nil
		}
	}
	if found, lErr := exec.LookPath("labproxy"); lErr == nil {
		return found, extraArgs, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("locate labproxy binary: %w", err)
	}
	args := append([]string(nil), extraArgs...)
	args = append(args, "__proxy")
	return selfExe, args, nil
}

func inspectProxyProcess(pid int) (alive bool, addr string) {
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
		if base == "labproxy" || tok == "__proxy" || tok == "web" || strings.HasSuffix(base, ".test") {
			matched = true
		}
		if (tok == "--bind" || tok == "--addr") && i+1 < len(parts) {
			addr = parts[i+1]
		} else if strings.HasPrefix(tok, "--bind=") {
			addr = strings.TrimPrefix(tok, "--bind=")
		} else if strings.HasPrefix(tok, "--addr=") {
			addr = strings.TrimPrefix(tok, "--addr=")
		}
	}
	if !matched {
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

func displayProxyAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" {
		host = DefaultHost
	}
	return net.JoinHostPort(host, port)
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
