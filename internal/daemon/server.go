package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/tlscert"
)

const (
	// DefaultHost is the strict loopback interface for labdaemon (matching pvedaemon on 127.0.0.1).
	DefaultHost = "127.0.0.1"
	// DefaultPort is the local TCP port for labdaemon (Proxmox VE pvedaemon uses 85).
	DefaultPort = "7085"
	// DefaultAddr is the default TCP listen address for labdaemon (`127.0.0.1:7085`).
	DefaultAddr = DefaultHost + ":" + DefaultPort
	// EnvDaemonAddr overrides the local TCP listen address of labdaemon.
	EnvDaemonAddr = "PENGUINS_LAB_DAEMON_ADDR"
	// EnvDaemonSocket overrides the local Unix domain socket path of labdaemon.
	EnvDaemonSocket = "PENGUINS_LAB_DAEMON_SOCK"
)

// Options configures `labdaemon`.
type Options struct {
	Addr        string
	SocketPath  string
	DisableUnix bool
	RequireRoot bool
	AppVersion  string
	NodeName    string
	HostArch    string
	KVMPath     string
	ProxyGroup  string
	PAM         auth.PAMOptions
	DiskCreator func(diskPath, size string, out io.Writer) error
}

// RunningInstance holds active listeners and shutdown hooks for an in-process `labdaemon` (used in tests and foreground mode).
type RunningInstance struct {
	Service    *api2.Service
	Keys       auth.KeyRing
	TCPAddr    string
	SocketPath string
	tcpLn      net.Listener
	unixLn     net.Listener
	tcpSrv     *http.Server
	unixSrv    *http.Server
	errCh      chan error
}

// ResolveLoopbackAddr normalizes addr and guarantees `labdaemon` binds strictly to a loopback IP (127.0.0.0/8 or ::1).
func ResolveLoopbackAddr(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultAddr, nil
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return "", fmt.Errorf("invalid labdaemon listen address %q: %w", raw, err)
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.EqualFold(host, "localhost") {
		host = DefaultHost
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("labdaemon must bind to a loopback address (got %q)", host)
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(port))
	if convErr != nil || n < 0 || n > 65535 {
		return "", fmt.Errorf("invalid labdaemon port %q", port)
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(n)), nil
}

// Start initializes keys, tasks, TCP loopback listener (`127.0.0.1:7085`), and Unix socket (`labdaemon.sock`).
func Start(paths config.Paths, opts Options) (*RunningInstance, error) {
	if opts.RequireRoot && os.Geteuid() != 0 {
		return nil, errors.New("labdaemon requires root privileges")
	}

	tcpTarget := strings.TrimSpace(opts.Addr)
	if tcpTarget == "" {
		tcpTarget = strings.TrimSpace(os.Getenv(EnvDaemonAddr))
	}
	resolvedTCP, err := ResolveLoopbackAddr(tcpTarget)
	if err != nil {
		return nil, err
	}

	proxyGroup := strings.TrimSpace(opts.ProxyGroup)
	if proxyGroup == "" {
		proxyGroup = "www-data"
	}

	keys, err := auth.EnsureKeys(paths, proxyGroup)
	if err != nil {
		return nil, err
	}
	if _, _, err := tlscert.EnsureTLSConfig(paths, opts.NodeName, proxyGroup); err != nil {
		return nil, err
	}

	svc, err := api2.NewService(api2.ServiceOptions{
		Paths:       paths,
		Keys:        keys,
		AppVersion:  opts.AppVersion,
		NodeName:    opts.NodeName,
		HostArch:    opts.HostArch,
		KVMPath:     opts.KVMPath,
		ProxyGroup:  proxyGroup,
		PAM:         opts.PAM,
		DiskCreator: opts.DiskCreator,
	})
	if err != nil {
		return nil, err
	}

	tcpLn, err := net.Listen("tcp", resolvedTCP)
	if err != nil {
		return nil, fmt.Errorf("labdaemon TCP listen on %s failed: %w", resolvedTCP, err)
	}

	inst := &RunningInstance{
		Service: svc,
		Keys:    keys,
		TCPAddr: tcpLn.Addr().String(),
		tcpLn:   tcpLn,
		tcpSrv: &http.Server{
			Handler:           svc,
			ReadHeaderTimeout: 10 * time.Second,
		},
		errCh: make(chan error, 2),
	}

	if !opts.DisableUnix {
		sockPath := strings.TrimSpace(opts.SocketPath)
		if sockPath == "" {
			sockPath = strings.TrimSpace(os.Getenv(EnvDaemonSocket))
		}
		if sockPath == "" {
			sockPath = paths.DaemonSocketPath()
		}
		if err := os.MkdirAll(filepath.Dir(sockPath), 0o755); err != nil {
			_ = tcpLn.Close()
			return nil, fmt.Errorf("create socket dir %s: %w", filepath.Dir(sockPath), err)
		}
		_ = os.Remove(sockPath)
		unixLn, uErr := net.Listen("unix", sockPath)
		if uErr != nil {
			_ = tcpLn.Close()
			return nil, fmt.Errorf("labdaemon Unix listen on %s failed: %w", sockPath, uErr)
		}
		_ = os.Chmod(sockPath, 0o600)

		allowedUID := uint32(os.Geteuid())
		inst.SocketPath = sockPath
		inst.unixLn = unixLn
		inst.unixSrv = &http.Server{
			Handler:           svc,
			ReadHeaderTimeout: 10 * time.Second,
			ConnContext: func(ctx context.Context, c net.Conn) context.Context {
				if uid, ok := extractUnixPeerUID(c); ok && (uid == 0 || uid == allowedUID) {
					return auth.WithPrincipal(ctx, auth.Principal{
						AuthID:  "root@pam",
						UserID:  "root@pam",
						Method:  auth.MethodPeerCred,
						PeerUID: int(uid),
					})
				}
				return ctx
			},
		}
	}

	go func() {
		if serveErr := inst.tcpSrv.Serve(inst.tcpLn); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			inst.errCh <- serveErr
		}
	}()
	if inst.unixSrv != nil {
		go func() {
			if serveErr := inst.unixSrv.Serve(inst.unixLn); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				inst.errCh <- serveErr
			}
		}()
	}

	return inst, nil
}

// Shutdown gracefully closes both Unix and TCP HTTP servers and removes the Unix socket file.
func (r *RunningInstance) Shutdown(ctx context.Context) error {
	var firstErr error
	if r.unixSrv != nil {
		if err := r.unixSrv.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.tcpSrv != nil {
		if err := r.tcpSrv.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.SocketPath != "" {
		_ = os.Remove(r.SocketPath)
	}
	return firstErr
}

// ListenAndServe runs `labdaemon` in the foreground until SIGINT or SIGTERM is received.
func ListenAndServe(paths config.Paths, opts Options, out io.Writer) error {
	inst, err := Start(paths, opts)
	if err != nil {
		return err
	}
	defer removeOwnPIDFile(PIDFilePath(paths))

	if out != nil {
		if inst.SocketPath != "" {
			fmt.Fprintf(out, "==> labdaemon listening on http://%s and unix://%s (node: %s)\n",
				inst.TCPAddr, inst.SocketPath, inst.Service.NodeName())
		} else {
			fmt.Fprintf(out, "==> labdaemon listening on http://%s (node: %s)\n",
				inst.TCPAddr, inst.Service.NodeName())
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case serveErr := <-inst.errCh:
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
		return serveErr
	case <-sigCh:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return inst.Shutdown(ctx)
	}
}

func extractUnixPeerUID(c net.Conn) (uint32, bool) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0, false
	}
	rawConn, err := uc.SyscallConn()
	if err != nil {
		return 0, false
	}
	var uid uint32
	var credOK bool
	_ = rawConn.Control(func(fd uintptr) {
		ucred, uErr := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if uErr == nil && ucred != nil {
			uid = ucred.Uid
			credOK = true
		}
	})
	return uid, credOK
}
