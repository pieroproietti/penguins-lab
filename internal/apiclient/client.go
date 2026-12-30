package apiclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/tasks"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

const (
	// EnvAPIURL optionally points `lab` at a remote `labproxy` HTTPS endpoint (e.g. "https://192.168.1.20:7006").
	EnvAPIURL = "PENGUINS_LAB_API_URL"
	// EnvAPIToken supplies `<user>@<realm>!<tokenid>=<secret>` for stateless API authentication.
	EnvAPIToken = "PENGUINS_LAB_API_TOKEN"
)

// Options configures the lightweight `lab` client (`qm` / `pvesh` equivalent).
type Options struct {
	Paths      config.Paths
	APIURL     string
	APIToken   string
	AppVersion string
	Insecure   bool
}

// Client communicates with `labdaemon` (via local Unix socket `labdaemon.sock` or embedded fallback when
// `labdaemon` is not running) or with a remote `labproxy` (via HTTPS + `PVEAPIToken`).
type Client struct {
	baseURL    string
	apiToken   string
	nodeName   string
	httpClient *http.Client
}

type inProcessTransport struct {
	handler http.Handler
}

func (t inProcessTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := auth.WithPrincipal(req.Context(), auth.Principal{
		AuthID: "root@pam",
		UserID: "root@pam",
		Method: auth.MethodPeerCred,
	})
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, req.WithContext(ctx))
	return rec.Result(), nil
}

// New creates an API Client connected to:
//  1. `opts.APIURL` (HTTPS/HTTP with `PVEAPIToken`), if specified;
//  2. `unix://<RunDir>/labdaemon.sock` (`SO_PEERCRED`), if `labdaemon` is running and accessible;
//  3. An in-process `api2.Service` transport (zero duplicated logic: still executes 100% through `/api2/json/...` and `UPID` tasks)
//     when `labdaemon` is not running (e.g. isolated `--home` tests or standalone unprivileged `lab list`/`lab config`).
func New(opts Options) (*Client, error) {
	apiURL := strings.TrimRight(strings.TrimSpace(opts.APIURL), "/")
	apiTok := strings.TrimSpace(opts.APIToken)
	apiTok = strings.TrimPrefix(apiTok, auth.APITokenPrefix+"=")
	apiTok = strings.TrimPrefix(apiTok, auth.AltAPITokenPrefix+"=")

	if apiURL != "" {
		return &Client{
			baseURL:  apiURL,
			apiToken: apiTok,
			httpClient: &http.Client{
				Timeout: 120 * time.Second,
				Transport: &http.Transport{
					Proxy:           nil,
					TLSClientConfig: &tls.Config{InsecureSkipVerify: opts.Insecure, MinVersion: tls.VersionTLS12},
				},
			},
		}, nil
	}

	sockPath := opts.Paths.DaemonSocketPath()
	if canConnectUnixSocket(sockPath) {
		return &Client{
			baseURL:  "http://unix",
			apiToken: apiTok,
			httpClient: &http.Client{
				Timeout: 120 * time.Second,
				Transport: &http.Transport{
					DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
						var d net.Dialer
						return d.DialContext(ctx, "unix", sockPath)
					},
				},
			},
		}, nil
	}

	// Fallback when labdaemon is not actively listening on labdaemon.sock: route HTTP calls directly into api2.Service.
	var keys auth.KeyRing
	if os.Geteuid() == 0 || isWritableOrCreatable(opts.Paths.LabDir) {
		keys, _ = auth.EnsureKeys(opts.Paths, "")
	}
	var taskMgr *tasks.Manager
	if tasksDir := opts.Paths.TasksDirPath(); isWritableOrCreatable(opts.Paths.LabDir) {
		taskMgr, _ = tasks.NewManager(tasks.Options{TasksDir: tasksDir})
	} else if tmpTasks, err := os.MkdirTemp("", "penguins-lab-tasks-*"); err == nil {
		taskMgr, _ = tasks.NewManager(tasks.Options{TasksDir: tmpTasks})
	}

	svc, err := api2.NewService(api2.ServiceOptions{
		Paths:      opts.Paths,
		Keys:       keys,
		Tasks:      taskMgr,
		AppVersion: opts.AppVersion,
	})
	if err != nil {
		return nil, err
	}

	return &Client{
		baseURL:  "http://inproc",
		apiToken: apiTok,
		nodeName: svc.NodeName(),
		httpClient: &http.Client{
			Timeout:   120 * time.Second,
			Transport: inProcessTransport{handler: svc},
		},
	}, nil
}

// LocalNode resolves and caches the target node name via `GET /api2/json/nodes`.
func (c *Client) LocalNode(ctx context.Context) (string, error) {
	if c.nodeName != "" {
		return c.nodeName, nil
	}
	var nodes []api2.NodeSummary
	if err := c.DoJSON(ctx, http.MethodGet, "/api2/json/nodes", nil, &nodes); err != nil {
		return "", err
	}
	for _, n := range nodes {
		if n.Local && n.Node != "" {
			c.nodeName = n.Node
			return c.nodeName, nil
		}
	}
	if len(nodes) > 0 && nodes[0].Node != "" {
		c.nodeName = nodes[0].Node
		return c.nodeName, nil
	}
	c.nodeName = "localhost"
	return c.nodeName, nil
}

// DoJSON sends an `/api2/json/...` request and unmarshals `envelope.data` into dst (when dst != nil).
func (c *Client) DoJSON(ctx context.Context, method, relPath string, reqBody any, dst any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+relPath, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiToken != "" {
		req.Header.Set("Authorization", auth.APITokenPrefix+"="+c.apiToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	var env struct {
		Data    json.RawMessage   `json:"data"`
		Message string            `json:"message"`
		Errors  map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(respBytes, &env)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("API HTTP %d on %s %s", resp.StatusCode, method, relPath)
		}
		return errors.New(msg)
	}

	if dst != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, dst); err != nil {
			return fmt.Errorf("decode %s response: %w", relPath, err)
		}
	}
	return nil
}

// WaitTask tails `/api2/json/nodes/{node}/tasks/{upid}/log` to out in real time and returns once
// `/tasks/{upid}/status` transitions to `"stopped"`.
func (c *Client) WaitTask(ctx context.Context, node, upid string, out io.Writer) error {
	if strings.TrimSpace(upid) == "" {
		return nil
	}
	if strings.TrimSpace(node) == "" {
		var err error
		node, err = c.LocalNode(ctx)
		if err != nil {
			return err
		}
	}

	encNode := url.PathEscape(node)
	encUPID := url.PathEscape(upid)
	nextLine := 0

	flushLogs := func() {
		var lines []tasks.LogLine
		logPath := fmt.Sprintf("/api2/json/nodes/%s/tasks/%s/log?start=%d&limit=200", encNode, encUPID, nextLine)
		if err := c.DoJSON(ctx, http.MethodGet, logPath, nil, &lines); err != nil {
			return
		}
		for _, l := range lines {
			if l.N > nextLine {
				nextLine = l.N
			}
			if l.T == "TASK OK" || strings.HasPrefix(l.T, "TASK ERROR:") {
				continue
			}
			if out != nil && l.T != "" {
				fmt.Fprintln(out, l.T)
			}
		}
	}

	for {
		var st tasks.Status
		statusPath := fmt.Sprintf("/api2/json/nodes/%s/tasks/%s/status", encNode, encUPID)
		if err := c.DoJSON(ctx, http.MethodGet, statusPath, nil, &st); err != nil {
			return err
		}
		flushLogs()
		if st.Status == "stopped" {
			flushLogs()
			if st.ExitStatus != "" && st.ExitStatus != "OK" {
				return errors.New(st.ExitStatus)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(35 * time.Millisecond):
		}
	}
}

// ListVMs calls `GET /api2/json/nodes/{node}/qemu`.
func (c *Client) ListVMs(ctx context.Context) ([]vm.VMStatus, error) {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return nil, err
	}
	var rows []vm.VMStatus
	if err := c.DoJSON(ctx, http.MethodGet, "/api2/json/nodes/"+url.PathEscape(node)+"/qemu", nil, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// GetVMConfig calls `GET /api2/json/nodes/{node}/qemu/{vmid}/config`.
func (c *Client) GetVMConfig(ctx context.Context, vmid int) (api2.VMConfigResponse, error) {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return api2.VMConfigResponse{}, err
	}
	var cfg api2.VMConfigResponse
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%s/config", url.PathEscape(node), config.FormatVMID(vmid))
	if err := c.DoJSON(ctx, http.MethodGet, path, nil, &cfg); err != nil {
		return api2.VMConfigResponse{}, err
	}
	return cfg, nil
}

// CreateVM calls `POST /api2/json/nodes/{node}/qemu` and streams its UPID task log until completion.
func (c *Client) CreateVM(ctx context.Context, req api2.CreateVMRequest, out io.Writer) error {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return err
	}
	var upid string
	if err := c.DoJSON(ctx, http.MethodPost, "/api2/json/nodes/"+url.PathEscape(node)+"/qemu", req, &upid); err != nil {
		return err
	}
	return c.WaitTask(ctx, node, upid, out)
}

// UpdateVMConfig calls `PUT /api2/json/nodes/{node}/qemu/{vmid}/config`.
func (c *Client) UpdateVMConfig(ctx context.Context, vmid int, req api2.UpdateVMConfigRequest) error {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%s/config", url.PathEscape(node), config.FormatVMID(vmid))
	return c.DoJSON(ctx, http.MethodPut, path, req, nil)
}

// StartVM calls `POST /api2/json/nodes/{node}/qemu/{vmid}/status/start` and waits for the UPID task.
func (c *Client) StartVM(ctx context.Context, vmid int, req api2.StartVMRequest, out io.Writer) error {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return err
	}
	var upid string
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%s/status/start", url.PathEscape(node), config.FormatVMID(vmid))
	if err := c.DoJSON(ctx, http.MethodPost, path, req, &upid); err != nil {
		return err
	}
	return c.WaitTask(ctx, node, upid, out)
}

// StopVM calls `POST .../status/stop` (when force) or `POST .../status/shutdown` (when graceful) and waits for the UPID task.
func (c *Client) StopVM(ctx context.Context, vmid int, force bool, timeoutSec int, out io.Writer) error {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return err
	}
	action := "shutdown"
	if force {
		action = "stop"
	}
	var upid string
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%s/status/%s", url.PathEscape(node), config.FormatVMID(vmid), action)
	req := api2.StopVMRequest{
		Force:          &force,
		TimeoutSeconds: timeoutSec,
	}
	if err := c.DoJSON(ctx, http.MethodPost, path, req, &upid); err != nil {
		return err
	}
	return c.WaitTask(ctx, node, upid, out)
}

// RebootVM calls `POST /api2/json/nodes/{node}/qemu/{vmid}/status/reboot` and waits for the UPID task.
func (c *Client) RebootVM(ctx context.Context, vmid int, out io.Writer) error {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return err
	}
	var upid string
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%s/status/reboot", url.PathEscape(node), config.FormatVMID(vmid))
	if err := c.DoJSON(ctx, http.MethodPost, path, map[string]any{}, &upid); err != nil {
		return err
	}
	return c.WaitTask(ctx, node, upid, out)
}

// DestroyVM calls `DELETE /api2/json/nodes/{node}/qemu/{vmid}` and waits for the UPID task.
func (c *Client) DestroyVM(ctx context.Context, vmid int, force bool, out io.Writer) error {
	node, err := c.LocalNode(ctx)
	if err != nil {
		return err
	}
	suffix := ""
	if force {
		suffix = "?force=1"
	}
	var upid string
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%s%s", url.PathEscape(node), config.FormatVMID(vmid), suffix)
	if err := c.DoJSON(ctx, http.MethodDelete, path, nil, &upid); err != nil {
		return err
	}
	return c.WaitTask(ctx, node, upid, out)
}

func canConnectUnixSocket(sockPath string) bool {
	if strings.TrimSpace(sockPath) == "" {
		return false
	}
	conn, err := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func isWritableOrCreatable(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	probe, err := os.CreateTemp(dir, ".lab-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}
