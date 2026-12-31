package proxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/tasks"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func setupDaemonAndHTTPSProxy(t *testing.T, nodeName string, peers []api2.PeerNode) (*daemon.RunningInstance, *RunningProxy, config.Paths) {
	t.Helper()
	root := t.TempDir()
	paths := config.NewPaths(root)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("read arch.yaml (%s): %v", arch, err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}
	_ = os.MkdirAll(paths.ISODir, 0o755)
	_ = os.WriteFile(filepath.Join(paths.ISODir, "penguin-eggs-amd64.iso"), []byte("iso"), 0o644)

	kvmDev := filepath.Join(root, "kvm")
	_ = os.WriteFile(kvmDev, []byte{}, 0o660)

	pamHash, _ := auth.HashSHA512Crypt("pve-secret")
	shadowFile := filepath.Join(root, "shadow")
	_ = os.WriteFile(shadowFile, []byte("artisan:"+pamHash+":20000:0:99999:7:::\n"), 0o600)

	dInst, err := daemon.Start(paths, daemon.Options{
		Addr:        "127.0.0.1:0",
		SocketPath:  filepath.Join(paths.RunDir, "labdaemon.sock"),
		RequireRoot: false,
		AppVersion:  "v2026-12-30-1700",
		NodeName:    nodeName,
		HostArch:    "amd64",
		KVMPath:     kvmDev,
		PAM:         auth.PAMOptions{ShadowFile: shadowFile},
		DiskCreator: func(diskPath, _ string, _ io.Writer) error {
			return os.WriteFile(diskPath, []byte("qcow2"), 0o644)
		},
	})
	if err != nil {
		t.Fatalf("daemon.Start(%s): %v", nodeName, err)
	}

	pInst, err := Start(paths, Options{
		Addr:       "127.0.0.1:0",
		DaemonAddr: dInst.TCPAddr,
		NodeName:   nodeName,
		Peers:      peers,
	})
	if err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = dInst.Shutdown(ctx)
		cancel()
		t.Fatalf("proxy.Start(%s): %v", nodeName, err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = pInst.Shutdown(ctx)
		_ = dInst.Shutdown(ctx)
	})
	return dInst, pInst, paths
}

func newHTTPSClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:           nil,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
}

func TestDefaultBindAddressAndOverrides(t *testing.T) {
	// Confirmed requirement 1: default bind of labproxy is 0.0.0.0:7006, with --bind override support.
	gotDefault, err := ResolveListenAddr("", "", "")
	if err != nil || gotDefault != "0.0.0.0:7006" {
		t.Fatalf("ResolveListenAddr(default) = (%q, %v), want 0.0.0.0:7006", gotDefault, err)
	}
	gotLoop, err := ResolveListenAddr("127.0.0.1:7006", "", "")
	if err != nil || gotLoop != "127.0.0.1:7006" {
		t.Fatalf("ResolveListenAddr(127.0.0.1:7006) = (%q, %v), want 127.0.0.1:7006", gotLoop, err)
	}
	gotPortOnly, err := ResolveListenAddr(":7443", "", "")
	if err != nil || gotPortOnly != "0.0.0.0:7443" {
		t.Fatalf("ResolveListenAddr(:7443) = (%q, %v), want 0.0.0.0:7443", gotPortOnly, err)
	}
}

func TestHTTPSProxyAuthCSRFTokensVMFlowAndMultiNodeForwarding(t *testing.T) {
	// Start primary node "fabrica" first so cluster authkey.pub / pve-www.key exist,
	// then start peer node "fornace" sharing the same public authkey (matching /etc/pve/authkey.pub in PVE),
	// and register "fornace" with its pinned SHA-256 TLS cert fingerprint on "fabrica".
	_, mainProxy, mainPaths := setupDaemonAndHTTPSProxy(t, "fabrica", nil)

	peerRoot := t.TempDir()
	peerPaths := config.NewPaths(peerRoot)
	_ = os.MkdirAll(peerPaths.PrivDirPath(), 0o700)
	_ = copyTestAuthFiles(mainPaths, peerPaths)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, _ := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		dst := filepath.Join(peerPaths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}
	peerDaemon, err := daemon.Start(peerPaths, daemon.Options{
		Addr:        "127.0.0.1:0",
		SocketPath:  filepath.Join(peerPaths.RunDir, "labdaemon.sock"),
		RequireRoot: false,
		NodeName:    "fornace",
		HostArch:    "amd64",
	})
	if err != nil {
		t.Fatalf("peerDaemon.Start: %v", err)
	}
	peerProxy, err := Start(peerPaths, Options{
		Addr:       "127.0.0.1:0",
		DaemonAddr: peerDaemon.TCPAddr,
		NodeName:   "fornace",
	})
	if err != nil {
		t.Fatalf("peerProxy.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = peerProxy.Shutdown(ctx)
		_ = peerDaemon.Shutdown(ctx)
	})
	mainProxy.Server.peers = []api2.PeerNode{
		{
			Node:        "fornace",
			Address:     peerProxy.Addr,
			Fingerprint: peerProxy.Fingerprint,
		},
	}

	client := newHTTPSClient()
	baseURL := "https://" + mainProxy.Addr

	// 1. Static UI & public /api2/json/access/domains + /api2/json/i18n/it work without auth
	respHTML, err := client.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET / over HTTPS: %v", err)
	}
	htmlBytes, _ := io.ReadAll(respHTML.Body)
	_ = respHTML.Body.Close()
	htmlStr := string(htmlBytes)
	if respHTML.StatusCode != http.StatusOK ||
		!strings.Contains(htmlStr, "<title>fabrica: lab</title>") ||
		!strings.Contains(htmlStr, "window.Proxmox") ||
		!strings.Contains(htmlStr, `id="pve-context-menu"`) ||
		!strings.Contains(htmlStr, `id="th-task-upid"`) {
		t.Fatalf("unexpected GET / HTML: code=%d", respHTML.StatusCode)
	}

	respCSS, err := client.Get(baseURL + "/style.css")
	if err != nil {
		t.Fatal(err)
	}
	cssBytes, _ := io.ReadAll(respCSS.Body)
	_ = respCSS.Body.Close()
	if respCSS.StatusCode != http.StatusOK || !strings.Contains(string(cssBytes), ".pve-ctx-menu") {
		t.Fatalf("unexpected GET /style.css: code=%d", respCSS.StatusCode)
	}

	// Verify app.js syntax balance, context menu / task viewer hooks, and i18n key parity
	respJS, err := client.Get(baseURL + "/app.js")
	if err != nil {
		t.Fatal(err)
	}
	jsBytes, _ := io.ReadAll(respJS.Body)
	_ = respJS.Body.Close()
	jsStr := string(jsBytes)
	assertBalancedJS(t, "webui/static/app.js", jsStr)
	for _, wantHook := range []string{"openVMContextMenu", "openNodeContextMenu", "openForceStopModal", "stopTaskViewerPolling", "LABAuthCookie", "renewAuthTicketIfNeeded"} {
		if !strings.Contains(jsStr, wantHook) {
			t.Fatalf("app.js missing expected PVE UI hook %q", wantHook)
		}
	}
	if strings.Contains(jsStr, "PVEAuthCookie=") {
		t.Fatalf("app.js must not write or clear PVEAuthCookie (would collide with Proxmox VE on :8006)")
	}

	enCatalog := i18n.Catalog("en")
	tCallRe := regexp.MustCompile(`\bt\(\s*"(web\.[a-zA-Z0-9_.]+)"`)
	for _, m := range tCallRe.FindAllStringSubmatch(jsStr, -1) {
		if _, exists := enCatalog[m[1]]; !exists {
			t.Errorf("app.js references missing i18n key %q", m[1])
		}
	}

	// 2. Protected /api2/json/nodes returns 401 without ticket/token
	resp401, err := client.Get(baseURL + "/api2/json/nodes")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp401.Body.Close()
	if resp401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api2/json/nodes = %d, want 401", resp401.StatusCode)
	}

	// 3. Login via POST /api2/json/access/ticket (forwarded by labproxy -> labdaemon)
	loginBody := `{"username":"artisan","realm":"pam","password":"pve-secret"}`
	respLogin, err := client.Post(baseURL+"/api2/json/access/ticket", "application/json", strings.NewReader(loginBody))
	if err != nil {
		t.Fatalf("POST /access/ticket: %v", err)
	}
	var loginEnv struct {
		Data api2.TicketResponse `json:"data"`
	}
	_ = json.NewDecoder(respLogin.Body).Decode(&loginEnv)
	_ = respLogin.Body.Close()
	if respLogin.StatusCode != http.StatusOK || loginEnv.Data.Ticket == "" || loginEnv.Data.CSRFPreventionToken == "" {
		t.Fatalf("login failed: status=%d body=%+v", respLogin.StatusCode, loginEnv.Data)
	}
	setCookies := respLogin.Header.Values("Set-Cookie")
	foundLabCookie := false
	for _, sc := range setCookies {
		if strings.HasPrefix(sc, "LABAuthCookie=") {
			foundLabCookie = true
		}
		if strings.HasPrefix(sc, "PVEAuthCookie=") {
			t.Fatalf("POST /access/ticket must not emit Set-Cookie: PVEAuthCookie=... (got %q)", sc)
		}
	}
	if !foundLabCookie {
		t.Fatalf("POST /access/ticket expected Set-Cookie: LABAuthCookie=..., got %v", setCookies)
	}

	// Verify ticket renewal via POST /api2/json/access/ticket with current ticket as password
	renewPayload, _ := json.Marshal(map[string]string{
		"username": loginEnv.Data.Username,
		"password": loginEnv.Data.Ticket,
	})
	respRenew, err := client.Post(baseURL+"/api2/json/access/ticket", "application/json", bytes.NewReader(renewPayload))
	if err != nil {
		t.Fatalf("POST /access/ticket (renew): %v", err)
	}
	var renewEnv struct {
		Data api2.TicketResponse `json:"data"`
	}
	_ = json.NewDecoder(respRenew.Body).Decode(&renewEnv)
	_ = respRenew.Body.Close()
	if respRenew.StatusCode != http.StatusOK || renewEnv.Data.Ticket == "" || renewEnv.Data.CSRFPreventionToken == "" {
		t.Fatalf("ticket renewal failed: status=%d body=%+v", respRenew.StatusCode, renewEnv.Data)
	}

	// Simulate co-hosted Proxmox VE (:8006) browser cookie jar sending foreign PVEAuthCookie alongside LABAuthCookie
	foreignPVE := "PVE:root@pam:6954A800::foreignProxmoxVETicketFromPort8006=="
	cookieVal := "PVEAuthCookie=" + url.QueryEscape(foreignPVE) + "; LABAuthCookie=" + url.QueryEscape(renewEnv.Data.Ticket)
	csrfVal := renewEnv.Data.CSRFPreventionToken

	// Verify GET / with foreign PVEAuthCookie + valid LABAuthCookie bootstraps UserName + CSRFPreventionToken into window.Proxmox
	reqBoot, _ := http.NewRequest(http.MethodGet, baseURL+"/", nil)
	reqBoot.Header.Set("Cookie", cookieVal)
	respBoot, err := client.Do(reqBoot)
	if err != nil {
		t.Fatal(err)
	}
	bootBytes, _ := io.ReadAll(respBoot.Body)
	_ = respBoot.Body.Close()
	if !strings.Contains(string(bootBytes), `"UserName":"artisan@pam"`) {
		t.Fatalf("expected authenticated window.Proxmox bootstrap in GET /")
	}

	// 4. POST with PVEAuthCookie WITHOUT CSRFPreventionToken MUST be rejected with 401 by labproxy!
	reqNoCSRF, _ := http.NewRequest(http.MethodPost, baseURL+"/api2/json/nodes/fabrica/qemu",
		strings.NewReader(`{"arch":"amd64","name":"nocsrf"}`))
	reqNoCSRF.Header.Set("Cookie", cookieVal)
	reqNoCSRF.Header.Set("Content-Type", "application/json")
	respNoCSRF, err := client.Do(reqNoCSRF)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoCSRF.Body.Close()
	if respNoCSRF.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST with cookie but no CSRF token returned %d, want 401", respNoCSRF.StatusCode)
	}

	// 5. POST with PVEAuthCookie + CSRFPreventionToken creates VM asynchronously and returns UPID
	reqCreate, _ := http.NewRequest(http.MethodPost, baseURL+"/api2/json/nodes/fabrica/qemu",
		strings.NewReader(`{"arch":"amd64","name":"eggs","iso":"penguin-eggs-amd64.iso"}`))
	reqCreate.Header.Set("Cookie", cookieVal)
	reqCreate.Header.Set("CSRFPreventionToken", csrfVal)
	reqCreate.Header.Set("Content-Type", "application/json")
	respCreate, err := client.Do(reqCreate)
	if err != nil {
		t.Fatal(err)
	}
	var createEnv struct {
		Data string `json:"data"`
	}
	_ = json.NewDecoder(respCreate.Body).Decode(&createEnv)
	_ = respCreate.Body.Close()
	if respCreate.StatusCode != http.StatusOK || !strings.HasPrefix(createEnv.Data, "UPID:fabrica:") {
		t.Fatalf("POST /qemu failed: code=%d upid=%q", respCreate.StatusCode, createEnv.Data)
	}
	waitProxyTaskOK(t, client, baseURL, cookieVal, "fabrica", createEnv.Data)

	// 6. Mint an API Token via POST /api2/json/access/users/artisan@pam/token/automation and use it WITHOUT CSRF!
	reqTokCreate, _ := http.NewRequest(http.MethodPost, baseURL+"/api2/json/access/users/artisan@pam/token/automation",
		strings.NewReader(`{"comment":"stateless test"}`))
	reqTokCreate.Header.Set("Cookie", cookieVal)
	reqTokCreate.Header.Set("CSRFPreventionToken", csrfVal)
	reqTokCreate.Header.Set("Content-Type", "application/json")
	respTokCreate, err := client.Do(reqTokCreate)
	if err != nil {
		t.Fatal(err)
	}
	var tokEnv struct {
		Data auth.CreatedToken `json:"data"`
	}
	_ = json.NewDecoder(respTokCreate.Body).Decode(&tokEnv)
	_ = respTokCreate.Body.Close()
	if respTokCreate.StatusCode != http.StatusOK || tokEnv.Data.Value == "" {
		t.Fatalf("POST /access/users/.../token failed: code=%d", respTokCreate.StatusCode)
	}
	apiTokenHeader := "PVEAPIToken=" + tokEnv.Data.FullTokenID + "=" + tokEnv.Data.Value

	// Stateless PUT /api2/json/nodes/fabrica/qemu/10/config with PVEAPIToken (no Cookie, no CSRF!)
	reqPutCfg, _ := http.NewRequest(http.MethodPut, baseURL+"/api2/json/nodes/fabrica/qemu/10/config",
		strings.NewReader(`{"name":"trixie-x64","smp":6}`))
	reqPutCfg.Header.Set("Authorization", apiTokenHeader)
	reqPutCfg.Header.Set("Content-Type", "application/json")
	respPutCfg, err := client.Do(reqPutCfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = respPutCfg.Body.Close()
	if respPutCfg.StatusCode != http.StatusOK {
		t.Fatalf("PUT /qemu/10/config with PVEAPIToken failed: code=%d", respPutCfg.StatusCode)
	}

	// Verify SPICE .vv download over /api2/spiceconfig/nodes/fabrica/qemu/10/spiceproxy when VM 10 is running
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	fakeQemu := filepath.Join(t.TempDir(), "qemu-system-x86_64")
	_ = os.Symlink(sleepBin, fakeQemu)
	proc := exec.Command(fakeQemu, "60")
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
	})
	_ = os.MkdirAll(mainPaths.RunDir, 0o755)
	_ = os.WriteFile(filepath.Join(mainPaths.RunDir, "10.pid"), []byte(strconv.Itoa(proc.Process.Pid)+"\n"), 0o644)

	reqSpice, _ := http.NewRequest(http.MethodGet, baseURL+"/api2/spiceconfig/nodes/fabrica/qemu/10/spiceproxy", nil)
	reqSpice.Header.Set("Cookie", cookieVal)
	respSpice, err := client.Do(reqSpice)
	if err != nil {
		t.Fatal(err)
	}
	vvBytes, _ := io.ReadAll(respSpice.Body)
	_ = respSpice.Body.Close()
	if respSpice.StatusCode != http.StatusOK || !strings.Contains(string(vvBytes), "[virt-viewer]\n") || !strings.Contains(string(vvBytes), "port=5910\n") {
		t.Fatalf("unexpected SPICE .vv response: code=%d body=%q", respSpice.StatusCode, string(vvBytes))
	}

	// 7. Multi-node forwarding: query `/api2/json/nodes/fornace/status` THROUGH `fabrica`'s labproxy!
	reqPeer, _ := http.NewRequest(http.MethodGet, baseURL+"/api2/json/nodes/fornace/status", nil)
	reqPeer.Header.Set("Cookie", cookieVal)
	respPeer, err := client.Do(reqPeer)
	if err != nil {
		t.Fatalf("multi-node GET /nodes/fornace/status: %v", err)
	}
	var peerStatusEnv struct {
		Data api2.NodeStatus `json:"data"`
	}
	_ = json.NewDecoder(respPeer.Body).Decode(&peerStatusEnv)
	_ = respPeer.Body.Close()
	if respPeer.StatusCode != http.StatusOK || peerStatusEnv.Data.Node != "fornace" {
		t.Fatalf("multi-node forwarding failed: code=%d node=%q", respPeer.StatusCode, peerStatusEnv.Data.Node)
	}

	// Verify PVEDisableProxy anti-loop guard returns 500
	reqLoop, _ := http.NewRequest(http.MethodGet, baseURL+"/api2/json/nodes/fornace/status", nil)
	reqLoop.Header.Set("Cookie", cookieVal)
	reqLoop.Header.Set(HeaderDisableProxy, "true")
	respLoop, err := client.Do(reqLoop)
	if err != nil {
		t.Fatal(err)
	}
	_ = respLoop.Body.Close()
	if respLoop.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 on PVEDisableProxy loop, got %d", respLoop.StatusCode)
	}

	// Stop fake QEMU and destroy VM 10 via DELETE /api2/json/nodes/fabrica/qemu/10?force=1
	_ = proc.Process.Kill()
	_, _ = proc.Process.Wait()
	_ = os.Remove(filepath.Join(mainPaths.RunDir, "10.pid"))

	reqDel, _ := http.NewRequest(http.MethodDelete, baseURL+"/api2/json/nodes/fabrica/qemu/10?force=1", bytes.NewReader(nil))
	reqDel.Header.Set("Authorization", apiTokenHeader)
	respDel, err := client.Do(reqDel)
	if err != nil {
		t.Fatal(err)
	}
	var delEnv struct {
		Data string `json:"data"`
	}
	_ = json.NewDecoder(respDel.Body).Decode(&delEnv)
	_ = respDel.Body.Close()
	if respDel.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /qemu/10 failed: code=%d", respDel.StatusCode)
	}
	waitProxyTaskOK(t, client, baseURL, cookieVal, "fabrica", delEnv.Data)

	reqListEmpty, _ := http.NewRequest(http.MethodGet, baseURL+"/api2/json/nodes/fabrica/qemu", nil)
	reqListEmpty.Header.Set("Authorization", apiTokenHeader)
	respEmpty, err := client.Do(reqListEmpty)
	if err != nil {
		t.Fatal(err)
	}
	var emptyEnv struct {
		Data []vm.VMStatus `json:"data"`
	}
	_ = json.NewDecoder(respEmpty.Body).Decode(&emptyEnv)
	_ = respEmpty.Body.Close()
	if len(emptyEnv.Data) != 0 {
		t.Fatalf("expected 0 VMs after destroy, got %d", len(emptyEnv.Data))
	}
}

func TestProxyStartsAndServesWithReadOnlyStateAndSSLDirs(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("DAC read-only directory test requires non-root euid")
	}

	root := t.TempDir()
	paths := config.NewPaths(root)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("read arch.yaml (%s): %v", arch, err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}
	_ = os.MkdirAll(paths.ISODir, 0o755)

	pamHash, _ := auth.HashSHA512Crypt("ro-secret")
	shadowFile := filepath.Join(root, "shadow")
	_ = os.WriteFile(shadowFile, []byte("artisan:"+pamHash+":20000:0:99999:7:::\n"), 0o600)

	// 1. Bootstrap labdaemon first (generates authkey.pub, pve-www.key, ssl/labproxy-ssl.{pem,key}, tasks/)
	dInst, err := daemon.Start(paths, daemon.Options{
		Addr:        "127.0.0.1:0",
		SocketPath:  filepath.Join(paths.RunDir, "labdaemon.sock"),
		RequireRoot: false,
		NodeName:    "pve-ro",
		HostArch:    "amd64",
		PAM:         auth.PAMOptions{ShadowFile: shadowFile},
	})
	if err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = dInst.Shutdown(ctx)
	}()

	tok, err := auth.CreateAPIToken(paths, "artisan@pam", "ci", "read-only proxy test", 0, "www-data")
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}

	// 2. Simulate www-data having NO write permissions on /var/lib/penguins-lab (0555) or ssl/ (0550)
	if err := os.Chmod(paths.SSLDirPath(), 0o550); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(paths.LabDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(paths.LabDir, 0o755)
		_ = os.Chmod(paths.SSLDirPath(), 0o750)
	})

	// EnsureTLSConfig must load existing certs without calling os.MkdirAll on non-writable ssl/
	if _, fp, tlsErr := EnsureTLSConfig(paths, "pve-ro", "www-data"); tlsErr != nil || fp == "" {
		t.Fatalf("EnsureTLSConfig on read-only ssl/ failed: fp=%q err=%v", fp, tlsErr)
	}

	// Start labproxy on the read-only state directory
	pInst, err := Start(paths, Options{
		Addr:            "127.0.0.1:0",
		DaemonAddr:      dInst.TCPAddr,
		NodeName:        "pve-ro",
		CertWaitTimeout: -1,
	})
	if err != nil {
		t.Fatalf("proxy.Start on read-only state/ssl dirs failed: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = pInst.Shutdown(ctx)
	}()

	client := newHTTPSClient()
	baseURL := "https://" + pInst.Addr

	// Verify HTTPS UI, ticket login, and PVEAPIToken auth all work without any write access to LabDir
	respIndex, err := client.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	_ = respIndex.Body.Close()
	if respIndex.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", respIndex.StatusCode)
	}

	respLogin, err := client.Post(baseURL+"/api2/json/access/ticket", "application/json",
		strings.NewReader(`{"username":"artisan","realm":"pam","password":"ro-secret"}`))
	if err != nil {
		t.Fatalf("POST /access/ticket: %v", err)
	}
	_ = respLogin.Body.Close()
	if respLogin.StatusCode != http.StatusOK {
		t.Fatalf("POST /access/ticket = %d, want 200", respLogin.StatusCode)
	}

	reqNodes, _ := http.NewRequest(http.MethodGet, baseURL+"/api2/json/nodes", nil)
	reqNodes.Header.Set("Authorization", "PVEAPIToken="+tok.FullTokenID+"="+tok.Value)
	respNodes, err := client.Do(reqNodes)
	if err != nil {
		t.Fatalf("GET /nodes with PVEAPIToken: %v", err)
	}
	_ = respNodes.Body.Close()
	if respNodes.StatusCode != http.StatusOK {
		t.Fatalf("GET /nodes = %d, want 200", respNodes.StatusCode)
	}
}

func TestProxyDoesNotMkdirReadOnlyStateDirWhenCertsMissing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("DAC read-only directory test requires non-root euid")
	}

	roRoot := t.TempDir()
	paths := config.NewPaths(roRoot)
	if err := os.Chmod(roRoot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(roRoot, 0o755)
	})

	_, err := Start(paths, Options{
		Addr:            "127.0.0.1:0",
		DaemonAddr:      "127.0.0.1:7085",
		CertWaitTimeout: -1,
	})
	if err == nil {
		t.Fatalf("expected error when TLS certs are missing on read-only LabDir")
	}
	if strings.Contains(err.Error(), "mkdir ") {
		t.Fatalf("unprivileged labproxy must not attempt mkdir on non-writable SSL dir, got: %v", err)
	}
	if !strings.Contains(err.Error(), "start labdaemon as root") {
		t.Fatalf("expected actionable labdaemon error, got: %v", err)
	}
}

func waitProxyTaskOK(t *testing.T, client *http.Client, baseURL, cookieVal, node, upid string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest(http.MethodGet, baseURL+"/api2/json/nodes/"+node+"/tasks/"+url.PathEscape(upid)+"/status", nil)
		req.Header.Set("Cookie", cookieVal)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var env struct {
			Data tasks.Status `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		_ = resp.Body.Close()
		if env.Data.Status == "stopped" {
			if env.Data.ExitStatus != "OK" {
				t.Fatalf("task %s failed with exitstatus=%q", upid, env.Data.ExitStatus)
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for task %s", upid)
}

func copyTestAuthFiles(src, dst config.Paths) error {
	for _, fn := range []func(config.Paths) string{auth.AuthPrivKeyPath, auth.AuthPubKeyPath, auth.CSRFKeyPath} {
		data, err := os.ReadFile(fn(src))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(fn(dst)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(fn(dst), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func assertBalancedJS(t *testing.T, name, src string) {
	t.Helper()
	type bracket struct {
		ch   byte
		line int
	}
	var stack []bracket
	line := 1
	prevSig := byte(0)

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if ch == '\n' {
			line++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i+1 < len(src) && src[i+1] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) {
				if src[i] == '\n' {
					line++
				}
				if src[i] == '*' && src[i+1] == '/' {
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote := ch
			i++
			for i < len(src) {
				c := src[i]
				if c == '\\' {
					i += 2
					continue
				}
				if c == '\n' {
					line++
				}
				if c == quote {
					break
				}
				i++
			}
			prevSig = 'S'
			continue
		}
		if ch == '/' && strings.ContainsRune("(,=:!&|?{;", rune(prevSig)) {
			i++
			inClass := false
			for i < len(src) {
				c := src[i]
				if c == '\\' {
					i += 2
					continue
				}
				if c == '[' {
					inClass = true
				} else if c == ']' {
					inClass = false
				} else if c == '/' && !inClass {
					break
				}
				i++
			}
			prevSig = 'R'
			continue
		}
		switch ch {
		case '(', '[', '{':
			stack = append(stack, bracket{ch: ch, line: line})
		case ')', ']', '}':
			want := byte('(')
			if ch == ']' {
				want = '['
			} else if ch == '}' {
				want = '{'
			}
			if len(stack) == 0 || stack[len(stack)-1].ch != want {
				t.Fatalf("%s:%d unbalanced %q", name, line, ch)
			}
			stack = stack[:len(stack)-1]
		}
		prevSig = ch
	}
	if len(stack) > 0 {
		top := stack[len(stack)-1]
		t.Fatalf("%s:%d unclosed %q", name, top.line, top.ch)
	}
}
