package proxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/webui"
)

const (
	// DefaultHost binds labproxy to all interfaces on HTTPS :7006 (matching Proxmox VE pveproxy on *:8006).
	DefaultHost = "0.0.0.0"
	// DefaultPort is the HTTPS listen port for labproxy (Proxmox VE uses 8006).
	DefaultPort = "7006"
	// DefaultAddr is the default HTTPS listen address (`0.0.0.0:7006`), overridable via --bind (e.g. `127.0.0.1:7006`).
	DefaultAddr = DefaultHost + ":" + DefaultPort
	// EnvBindAddr overrides the HTTPS listen address when no CLI flag is set.
	EnvBindAddr = "PENGUINS_LAB_BIND"

	// HeaderDisableProxy prevents proxy loops across nodes (`PVE::APIServer::AnyEvent`).
	HeaderDisableProxy = "PVEDisableProxy"
	// HeaderClientIP forwards the originating client IP (`PVE::APIServer::AnyEvent`).
	HeaderClientIP = "PVEClientIP"
)

// Options configures `labproxy`.
type Options struct {
	Addr            string
	Host            string
	Port            string
	DaemonAddr      string // local labdaemon HTTP address (default: 127.0.0.1:7085)
	NodeName        string
	ProxyUser       string // unprivileged user for privilege drop when started as root (default: "www-data")
	DropPrivileges  bool
	PlainHTTP       bool          // test-only option; false (HTTPS) in production
	CertWaitTimeout time.Duration // optional wait for labdaemon TLS certs when unprivileged (<0 disables wait)
	Peers           []api2.PeerNode
}

// ResolveListenAddr normalizes an HTTPS listen address from optional addr/bind, host, and port overrides,
// defaulting to `0.0.0.0:7006` (matching `pveproxy` on `*:8006`) while allowing `--bind 127.0.0.1:7006`.
func ResolveListenAddr(addr, host, port string) (string, error) {
	resolvedHost := DefaultHost
	resolvedPort := DefaultPort

	if s := strings.TrimSpace(addr); s != "" {
		switch {
		case strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"):
			inner := strings.TrimSpace(s[1 : len(s)-1])
			if inner == "" {
				return "", fmt.Errorf("invalid listen address %q", addr)
			}
			resolvedHost = inner
		case net.ParseIP(s) != nil:
			resolvedHost = s
		default:
			if h, p, err := net.SplitHostPort(s); err == nil {
				h = strings.TrimSpace(h)
				p = strings.TrimSpace(p)
				if p == "" {
					return "", fmt.Errorf("missing port in listen address %q", addr)
				}
				n, convErr := strconv.Atoi(p)
				if convErr != nil || n < 0 || n > 65535 {
					return "", fmt.Errorf("invalid port %q in listen address %q", p, addr)
				}
				if h != "" {
					resolvedHost = h
				} else {
					resolvedHost = DefaultHost
				}
				resolvedPort = strconv.Itoa(n)
			} else if !strings.Contains(s, ":") {
				resolvedHost = s
			} else {
				return "", fmt.Errorf("invalid listen address %q", addr)
			}
		}
	}

	if h := strings.TrimSpace(host); h != "" {
		if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
			h = strings.TrimSpace(h[1 : len(h)-1])
		}
		if h == "" || (strings.Contains(h, ":") && net.ParseIP(h) == nil) {
			return "", fmt.Errorf("invalid listen host %q", host)
		}
		resolvedHost = h
	}

	if p := strings.TrimSpace(port); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 65535 {
			return "", fmt.Errorf("invalid listen port %q (expected 1-65535)", port)
		}
		resolvedPort = strconv.Itoa(n)
	}

	return net.JoinHostPort(resolvedHost, resolvedPort), nil
}

// Server implements `labproxy` (`trusted_env = false`): serves embedded static UI, validates
// `PVEAuthCookie` + `CSRFPreventionToken` (or `PVEAPIToken`), and proxies API calls to `labdaemon` or remote peers.
type Server struct {
	paths      config.Paths
	daemonAddr string
	nodeName   string
	indexHTML  string
	staticHTTP http.Handler
	localHTTP  *http.Client
	peers      []api2.PeerNode

	keysMu sync.RWMutex
	keys   auth.KeyRing
}

// NewServer constructs a `labproxy` HTTP handler.
func NewServer(paths config.Paths, opts Options) (*Server, error) {
	staticSub, err := webui.StaticFS()
	if err != nil {
		return nil, fmt.Errorf("load embedded webui: %w", err)
	}
	indexRaw, err := webui.IndexHTML()
	if err != nil {
		return nil, fmt.Errorf("load embedded index.html: %w", err)
	}

	daemonAddr := strings.TrimSpace(opts.DaemonAddr)
	if daemonAddr == "" {
		daemonAddr = strings.TrimSpace(os.Getenv(daemon.EnvDaemonAddr))
	}
	if daemonAddr == "" {
		daemonAddr = daemon.DefaultAddr
	}

	node := strings.TrimSpace(opts.NodeName)
	if node == "" {
		if hn, hnErr := os.Hostname(); hnErr == nil && strings.TrimSpace(hn) != "" {
			node = strings.TrimSpace(hn)
			if dot := strings.IndexByte(node, '.'); dot > 0 {
				node = node[:dot]
			}
		}
		if node == "" {
			node = "localhost"
		}
	}

	srv := &Server{
		paths:      paths,
		daemonAddr: daemonAddr,
		nodeName:   node,
		indexHTML:  string(indexRaw),
		staticHTTP: http.FileServer(http.FS(staticSub)),
		localHTTP: &http.Client{
			Timeout: 60 * time.Second,
			Transport: &http.Transport{
				Proxy:             nil,
				DisableKeepAlives: true, // matches AnyEvent.pm: connection reuse on localhost is unnecessary
			},
		},
		peers: opts.Peers,
	}
	_, _ = srv.verifierKeys()
	return srv, nil
}

func (s *Server) verifierKeys() (auth.KeyRing, error) {
	s.keysMu.RLock()
	k := s.keys
	s.keysMu.RUnlock()
	if len(k.PublicKey) > 0 && len(k.CSRFSecret) > 0 {
		return k, nil
	}
	loaded, err := auth.LoadVerifierKeys(s.paths)
	if err != nil {
		return auth.KeyRing{}, err
	}
	s.keysMu.Lock()
	s.keys = loaded
	s.keysMu.Unlock()
	return loaded, nil
}

// ServeHTTP handles both unauthenticated static/bootstrap pages and `/api2/` API traffic.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	// 1. Static UI & index bootstrap (never requires prior API auth; injects UserName/CSRF if cookie is valid)
	if !strings.HasPrefix(path, "/api2/") && path != "/api2" {
		if r.Method == http.MethodGet && (path == "/" || path == "/index.html") {
			s.handleIndex(w, r)
			return
		}
		s.staticHTTP.ServeHTTP(w, r)
		return
	}

	// 2. Public `/api2/` endpoints served directly by labproxy
	switch {
	case r.Method == http.MethodGet && path == "/api2/json/access/domains":
		api2.WriteData(w, http.StatusOK, auth.SupportedDomains())
		return
	case r.Method == http.MethodGet && path == "/api2/json/access/ticket":
		api2.WriteData(w, http.StatusOK, nil)
		return
	case r.Method == http.MethodGet && (path == "/api2/json/i18n" || strings.HasPrefix(path, "/api2/json/i18n/")):
		lang := strings.TrimPrefix(path, "/api2/json/i18n")
		lang = strings.TrimPrefix(lang, "/")
		api2.WriteData(w, http.StatusOK, i18n.Catalog(lang))
		return
	case r.Method == http.MethodPost && path == "/api2/json/access/ticket":
		// Public login endpoint (`protected => 1`, `allowtoken => 0`): forward to labdaemon to verify PAM/lab credentials & sign ticket
		_, _, apiTok := auth.ExtractCredentials(r)
		if apiTok != "" {
			api2.WriteError(w, http.StatusForbidden, "URI '/access/ticket' not available with API token", nil)
			return
		}
		s.proxyCreateTicket(w, r)
		return
	}

	// 3. Enforce `PVEAuthCookie` + `CSRFPreventionToken` (on non-GET) OR `PVEAPIToken` (stateless)
	keys, keyErr := s.verifierKeys()
	if keyErr != nil {
		api2.WriteError(w, http.StatusServiceUnavailable, "labdaemon authentication keys unavailable", nil)
		return
	}
	principal, authErr := auth.AuthenticateRequest(s.paths, keys, r, true)
	if authErr != nil {
		api2.WriteError(w, http.StatusUnauthorized, "authentication failure", nil)
		return
	}

	// 4. Multi-node routing check (`/api2/{format}/nodes/{node}/...`)
	if targetNode, ok := extractTargetNode(path); ok {
		if !strings.EqualFold(targetNode, "localhost") && !strings.EqualFold(targetNode, s.nodeName) {
			if strings.EqualFold(strings.TrimSpace(r.Header.Get(HeaderDisableProxy)), "true") {
				api2.WriteError(w, http.StatusInternalServerError, "proxy loop detected", nil)
				return
			}
			peer, found := LookupPeer(s.paths, targetNode, s.peers)
			if !found {
				api2.WriteError(w, http.StatusNotFound, fmt.Sprintf("unknown node %q", targetNode), nil)
				return
			}
			s.forwardRequest(w, r, principal, "https://"+peer.Address, buildPeerHTTPClient(peer))
			return
		}
	}

	// 5. Local privileged forwarding to `labdaemon` (`http://127.0.0.1:7085`)
	s.forwardRequest(w, r, principal, "http://"+s.daemonAddr, s.localHTTP)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	title := html.EscapeString(s.nodeName + ": lab")
	page := s.indexHTML
	if start := strings.Index(page, "<title>"); start >= 0 {
		if end := strings.Index(page[start:], "</title>"); end >= 0 {
			page = page[:start] + "<title>" + title + "</title>" + page[start+end+len("</title>"):]
		}
	}

	// Replicate `pveproxy.pm::get_index`: if browser already sends a valid LABAuthCookie (or PVEAuthCookie fallback),
	// inject UserName and a fresh CSRFPreventionToken into window.Proxmox so page reloads stay logged in
	// without colliding with a co-hosted Proxmox VE session on :8006.
	var userName, csrfTok string
	if keys, err := s.verifierKeys(); err == nil {
		if _, uid, _, vErr := auth.VerifyRequestTicket(keys, r); vErr == nil {
			userName = uid
			csrfTok, _ = keys.AssembleCSRFToken(uid)
		}
	}

	bootPayload, _ := json.Marshal(struct {
		UserName            string `json:"UserName"`
		CSRFPreventionToken string `json:"CSRFPreventionToken"`
		NodeName            string `json:"NodeName"`
	}{
		UserName:            userName,
		CSRFPreventionToken: csrfTok,
		NodeName:            s.nodeName,
	})
	bootScript := "<script>window.Proxmox = " + string(bootPayload) + ";</script>"
	page = strings.Replace(page, "<!-- __LABPROXY_BOOTSTRAP__ -->", bootScript, 1)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, page)
}

func (s *Server) proxyCreateTicket(w http.ResponseWriter, r *http.Request) {
	targetURL := "http://" + s.daemonAddr + r.URL.RequestURI()
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		api2.WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	_ = r.Body.Close()

	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		api2.WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		upReq.Header.Set("Content-Type", ct)
	}
	upReq.Header.Set(HeaderDisableProxy, "true")
	upReq.Header.Set(HeaderClientIP, clientIPFromAddr(r.RemoteAddr))

	resp, err := s.localHTTP.Do(upReq)
	if err != nil {
		api2.WriteError(w, http.StatusBadGateway, "unable to reach labdaemon: "+err.Error(), nil)
		return
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(resp.Body)

	// Refresh cached public keys in case labdaemon just initialized them, and emit Set-Cookie on 200 OK.
	if resp.StatusCode == http.StatusOK {
		if loaded, loadErr := auth.LoadVerifierKeys(s.paths); loadErr == nil {
			s.keysMu.Lock()
			s.keys = loaded
			s.keysMu.Unlock()
		}

		var parsed struct {
			Data api2.TicketResponse `json:"data"`
		}
		if json.Unmarshal(rawResp, &parsed) == nil && parsed.Data.Ticket != "" {
			w.Header().Add("Set-Cookie", auth.FormatAuthCookie(parsed.Data.Ticket, r.TLS != nil))
		}
	}

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(rawResp)
}

func (s *Server) forwardRequest(w http.ResponseWriter, r *http.Request, p auth.Principal, baseURL string, client *http.Client) {
	targetURL := strings.TrimRight(baseURL, "/") + r.URL.RequestURI()

	var bodyReader io.Reader
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		_ = r.Body.Close()
		if err != nil {
			api2.WriteError(w, http.StatusBadRequest, err.Error(), nil)
			return
		}
		if len(raw) > 0 {
			bodyReader = bytes.NewReader(raw)
		}
	}

	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, bodyReader)
	if err != nil {
		api2.WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}

	upReq.Header.Set(HeaderDisableProxy, "true")
	upReq.Header.Set(HeaderClientIP, clientIPFromAddr(r.RemoteAddr))
	if r.Host != "" {
		upReq.Host = r.Host
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		upReq.Header.Set("Content-Type", ct)
	}
	if p.Ticket != "" {
		upReq.Header.Set("Cookie", auth.FormatAuthCookie(p.Ticket, true))
	}
	if p.RawAPIToken != "" {
		upReq.Header.Set("Authorization", auth.APITokenPrefix+"="+p.RawAPIToken)
	}
	if p.CSRFToken != "" {
		upReq.Header.Set(auth.CSRFHeaderName, p.CSRFToken)
	}

	resp, err := client.Do(upReq)
	if err != nil {
		api2.WriteError(w, http.StatusBadGateway, "upstream node/daemon unreachable: "+err.Error(), nil)
		return
	}
	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// RunningProxy holds an active in-process HTTPS (or HTTP test) `labproxy` listener.
type RunningProxy struct {
	Server      *Server
	Addr        string
	Fingerprint string
	TLS         bool
	ln          net.Listener
	httpSrv     *http.Server
	errCh       chan error
}

// Start binds the TLS listener on `:7006` (default `0.0.0.0:7006`), drops privileges to `www-data` if requested,
// and begins serving HTTPS requests.
func Start(paths config.Paths, opts Options) (*RunningProxy, error) {
	rawAddr := opts.Addr
	if strings.TrimSpace(rawAddr) == "" && strings.TrimSpace(opts.Host) == "" && strings.TrimSpace(opts.Port) == "" {
		rawAddr = strings.TrimSpace(os.Getenv(EnvBindAddr))
	}
	addr, err := ResolveListenAddr(rawAddr, opts.Host, opts.Port)
	if err != nil {
		return nil, err
	}

	proxyUser := strings.TrimSpace(opts.ProxyUser)
	if proxyUser == "" {
		proxyUser = "www-data"
	}

	var tlsCfg *tls.Config
	var fp string
	if !opts.PlainHTTP {
		tlsCfg, fp, err = prepareProxyTLS(paths, opts.NodeName, proxyUser, opts.CertWaitTimeout)
		if err != nil {
			return nil, err
		}
	}

	srv, err := NewServer(paths, opts)
	if err != nil {
		return nil, err
	}

	var ln net.Listener
	if opts.PlainHTTP {
		ln, err = net.Listen("tcp", addr)
	} else {
		ln, err = tls.Listen("tcp", addr, tlsCfg)
	}
	if err != nil {
		return nil, fmt.Errorf("labproxy listen on %s failed: %w", addr, err)
	}

	if opts.DropPrivileges && os.Geteuid() == 0 {
		if dropErr := dropPrivileges(proxyUser); dropErr != nil {
			_ = ln.Close()
			return nil, dropErr
		}
	}

	rp := &RunningProxy{
		Server:      srv,
		Addr:        ln.Addr().String(),
		Fingerprint: fp,
		TLS:         !opts.PlainHTTP,
		ln:          ln,
		httpSrv: &http.Server{
			Handler:           srv,
			ReadHeaderTimeout: 10 * time.Second,
		},
		errCh: make(chan error, 1),
	}

	go func() {
		if serveErr := rp.httpSrv.Serve(rp.ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			rp.errCh <- serveErr
		}
	}()

	return rp, nil
}

// Shutdown gracefully stops the proxy listener.
func (rp *RunningProxy) Shutdown(ctx context.Context) error {
	return rp.httpSrv.Shutdown(ctx)
}

// ListenAndServe runs `labproxy` in the foreground until SIGINT or SIGTERM.
func ListenAndServe(paths config.Paths, opts Options, out io.Writer) error {
	rp, err := Start(paths, opts)
	if err != nil {
		return err
	}
	defer removeOwnPIDFile(PIDFilePath(paths))

	scheme := "https"
	if !rp.TLS {
		scheme = "http"
	}
	if out != nil {
		fmt.Fprintf(out, "==> Penguins Lab Web UI (labproxy) listening on %s://%s (daemon: http://%s)\n",
			scheme, rp.Addr, rp.Server.daemonAddr)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case serveErr := <-rp.errCh:
		return serveErr
	case sig := <-sigCh:
		if out != nil {
			fmt.Fprintf(out, "\n%s\n", i18n.T("cli.web.shutting_down", "sig", sig))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return rp.Shutdown(ctx)
	}
}

func dropPrivileges(username string) error {
	u, err := user.Lookup(username)
	if err != nil {
		// If www-data does not exist on a minimal non-Debian container, skip drop rather than failing startup.
		return nil
	}
	uid, uErr := strconv.Atoi(u.Uid)
	gid, gErr := strconv.Atoi(u.Gid)
	if uErr != nil || gErr != nil || uid <= 0 || gid <= 0 {
		return nil
	}
	_ = syscall.Setgroups([]int{gid})
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid(%d) for %s: %w", gid, username, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid(%d) for %s: %w", uid, username, err)
	}
	return nil
}

func extractTargetNode(path string) (string, bool) {
	// Matches `/api2/json/nodes/<node>` or `/api2/spiceconfig/nodes/<node>/...`
	trimmed := strings.TrimPrefix(path, "/api2/")
	slash := strings.IndexByte(trimmed, '/')
	if slash <= 0 {
		return "", false
	}
	rel := trimmed[slash:] // e.g. `/nodes/fabrica/qemu`
	if !strings.HasPrefix(rel, "/nodes/") {
		return "", false
	}
	rest := strings.TrimPrefix(rel, "/nodes/")
	if rest == "" {
		return "", false
	}
	if next := strings.IndexByte(rest, '/'); next >= 0 {
		rest = rest[:next]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", false
	}
	return rest, true
}

func copyResponseHeaders(dst, src http.Header) {
	for k, vals := range src {
		switch strings.ToLower(k) {
		case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailers", "transfer-encoding", "upgrade":
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func clientIPFromAddr(remoteAddr string) string {
	if h, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr)); err == nil {
		return h
	}
	return strings.TrimSpace(remoteAddr)
}
