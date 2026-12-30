package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/tasks"
	"github.com/pieroproietti/penguins-lab/internal/tlscert"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func setupTestDaemon(t *testing.T) (*RunningInstance, config.Paths) {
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
	_ = os.WriteFile(filepath.Join(paths.ISODir, "egg-debian-amd64.iso"), []byte("iso"), 0o644)

	kvmDev := filepath.Join(root, "kvm")
	_ = os.WriteFile(kvmDev, []byte{}, 0o660)

	pamHash, _ := auth.HashSHA512Crypt("fabrica-pass")
	shadowFile := filepath.Join(root, "shadow")
	_ = os.WriteFile(shadowFile, []byte("artisan:"+pamHash+":20000:0:99999:7:::\n"), 0o600)

	inst, err := Start(paths, Options{
		Addr:        "127.0.0.1:0",
		SocketPath:  filepath.Join(paths.RunDir, "labdaemon.sock"),
		RequireRoot: false,
		AppVersion:  "v2026-12-30-1700",
		NodeName:    "fabrica",
		HostArch:    "amd64",
		KVMPath:     kvmDev,
		PAM:         auth.PAMOptions{ShadowFile: shadowFile},
		DiskCreator: func(diskPath, _ string, _ io.Writer) error {
			return os.WriteFile(diskPath, []byte("qcow2"), 0o644)
		},
	})
	if err != nil {
		t.Fatalf("daemon.Start failed: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
	})
	return inst, paths
}

func TestDaemonLoopbackGuardAuthAndUnixPeerCredUPIDFlow(t *testing.T) {
	// 1. labdaemon must refuse non-loopback TCP bindings (0.0.0.0 or LAN IPs)
	if _, err := ResolveLoopbackAddr("0.0.0.0:7085"); err == nil {
		t.Fatalf("labdaemon must reject 0.0.0.0 binding")
	}

	inst, paths := setupTestDaemon(t)

	// Verify labdaemon bootstrap created ssl/ (0750) and self-signed ECDSA P-256 labproxy-ssl.{pem,key} (0644 / 0640)
	sslSt, err := os.Stat(paths.SSLDirPath())
	if err != nil || !sslSt.IsDir() || sslSt.Mode().Perm() != 0o750 {
		t.Fatalf("ssl dir stat = (%v, %v), want dir mode 0750", sslSt, err)
	}
	certSt, err := os.Stat(tlscert.CertFilePath(paths))
	if err != nil || certSt.Mode().Perm() != 0o644 {
		t.Fatalf("labproxy-ssl.pem stat = (%v, %v), want mode 0644", certSt, err)
	}
	keySt, err := os.Stat(tlscert.KeyFilePath(paths))
	if err != nil || keySt.Mode().Perm() != 0o640 {
		t.Fatalf("labproxy-ssl.key stat = (%v, %v), want mode 0640", keySt, err)
	}
	if _, fp, loadErr := tlscert.LoadTLSConfig(paths); loadErr != nil || fp == "" {
		t.Fatalf("LoadTLSConfig after labdaemon bootstrap failed: fp=%q err=%v", fp, loadErr)
	}
	tcpClient := &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	baseTCP := "http://" + inst.TCPAddr

	// 2. TCP 127.0.0.1:<port> rejects unauthenticated calls to protected endpoints, while /access/domains is public
	respUnauth, err := tcpClient.Get(baseTCP + "/api2/json/nodes")
	if err != nil {
		t.Fatalf("GET /nodes over TCP: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated TCP GET /api2/json/nodes status = %d, want 401", respUnauth.StatusCode)
	}

	respDom, err := tcpClient.Get(baseTCP + "/api2/json/access/domains")
	if err != nil {
		t.Fatal(err)
	}
	var domEnv struct {
		Data []auth.DomainInfo `json:"data"`
	}
	_ = json.NewDecoder(respDom.Body).Decode(&domEnv)
	_ = respDom.Body.Close()
	if respDom.StatusCode != http.StatusOK || len(domEnv.Data) != 2 {
		t.Fatalf("unexpected /access/domains response: code=%d data=%+v", respDom.StatusCode, domEnv.Data)
	}

	// 3. POST /api2/json/access/ticket (form-encoded, Proxmox curl style!) mints ticket + CSRF
	form := url.Values{"username": {"artisan"}, "realm": {"pam"}, "password": {"fabrica-pass"}}
	respTicket, err := tcpClient.PostForm(baseTCP+"/api2/json/access/ticket", form)
	if err != nil {
		t.Fatalf("POST /access/ticket: %v", err)
	}
	var ticketEnv struct {
		Data api2.TicketResponse `json:"data"`
	}
	_ = json.NewDecoder(respTicket.Body).Decode(&ticketEnv)
	_ = respTicket.Body.Close()
	if respTicket.StatusCode != http.StatusOK || ticketEnv.Data.Username != "artisan@pam" || ticketEnv.Data.Ticket == "" {
		t.Fatalf("unexpected ticket response: code=%d body=%+v", respTicket.StatusCode, ticketEnv.Data)
	}

	// 4. Unix domain socket authenticates automatically via Linux SO_PEERCRED (same UID / root)
	unixClient := &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", inst.SocketPath)
			},
		},
	}

	// Create VM via Unix socket (`POST /api2/json/nodes/fabrica/qemu`) -> returns 9-field UPID!
	createPayload := `{"arch":"amd64","name":"eggs","disk_size":"24G","iso":"egg-debian-amd64.iso"}`
	respCreate, err := unixClient.Post("http://unix/api2/json/nodes/fabrica/qemu", "application/json", strings.NewReader(createPayload))
	if err != nil {
		t.Fatalf("POST /qemu over unix socket: %v", err)
	}
	var createEnv struct {
		Data string `json:"data"`
	}
	_ = json.NewDecoder(respCreate.Body).Decode(&createEnv)
	_ = respCreate.Body.Close()
	if respCreate.StatusCode != http.StatusOK || !strings.HasPrefix(createEnv.Data, "UPID:fabrica:") {
		t.Fatalf("expected UPID from POST /qemu, got status=%d upid=%q", respCreate.StatusCode, createEnv.Data)
	}

	// Poll /tasks/{upid}/status until stopped + OK
	upid := createEnv.Data
	var taskSt tasks.Status
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rSt, stErr := unixClient.Get("http://unix/api2/json/nodes/fabrica/tasks/" + url.PathEscape(upid) + "/status")
		if stErr != nil {
			t.Fatal(stErr)
		}
		var stEnv struct {
			Data tasks.Status `json:"data"`
		}
		_ = json.NewDecoder(rSt.Body).Decode(&stEnv)
		_ = rSt.Body.Close()
		taskSt = stEnv.Data
		if taskSt.Status == "stopped" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if taskSt.Status != "stopped" || taskSt.ExitStatus != "OK" {
		t.Fatalf("qmcreate task did not complete OK: %+v", taskSt)
	}

	// Verify VM 10 appears in GET /api2/json/nodes/fabrica/qemu when queried over TCP with PVEAuthCookie
	reqList, _ := http.NewRequest(http.MethodGet, baseTCP+"/api2/json/nodes/fabrica/qemu", bytes.NewReader(nil))
	reqList.Header.Set("Cookie", "PVEAuthCookie="+url.QueryEscape(ticketEnv.Data.Ticket))
	respList, err := tcpClient.Do(reqList)
	if err != nil {
		t.Fatal(err)
	}
	var listEnv struct {
		Data []vm.VMStatus `json:"data"`
	}
	_ = json.NewDecoder(respList.Body).Decode(&listEnv)
	_ = respList.Body.Close()
	if respList.StatusCode != http.StatusOK || len(listEnv.Data) != 1 || listEnv.Data[0].VMID != 10 || listEnv.Data[0].Name != "eggs" {
		t.Fatalf("unexpected VM list: code=%d data=%+v", respList.StatusCode, listEnv.Data)
	}
}
