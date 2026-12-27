package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

// DefaultAddr is the default Web UI listen address (Proxmox VE uses :8006).
const DefaultAddr = "127.0.0.1:7006"

//go:embed static/*
var embeddedStatic embed.FS

// Options configures the Web UI HTTP server.
type Options struct {
	Addr        string
	HostArch    string
	KVMPath     string
	DiskCreator func(diskPath, size string, out io.Writer) error
}

// HostArchInfo describes a single QEMU architecture exposed in GET /api/host.
type HostArchInfo struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	QemuBin       string `json:"qemu_bin"`
	Machine       string `json:"machine"`
	CPU           string `json:"cpu"`
	Accel         string `json:"accel"`
	NativeHost    bool   `json:"native_host"`
	RuntimeReady  bool   `json:"runtime_ready"`
	RuntimeSource string `json:"runtime_source,omitempty"`
	VMIDMin       int    `json:"vmid_min"`
	VMIDMax       int    `json:"vmid_max"`
	NextFreeVMID  int    `json:"next_free_vmid,omitempty"`
}

// HostResponse is the JSON payload for GET /api/host.
type HostResponse struct {
	Hostname       string         `json:"hostname"`
	HostArch       string         `json:"host_arch"`
	GOARCH         string         `json:"goarch"`
	CPUs           int            `json:"cpus"`
	KVMDevice      string         `json:"kvm_device"`
	KVMAvailable   bool           `json:"kvm_available"`
	LabDir         string         `json:"lab_dir"`
	DefaultSSHUser string         `json:"default_ssh_user"`
	Archs          []HostArchInfo `json:"archs"`
}

// ActionResponse is the standard JSON response for VM lifecycle actions.
type ActionResponse struct {
	OK      bool         `json:"ok"`
	VMID    int          `json:"vmid,omitempty"`
	Arch    string       `json:"arch,omitempty"`
	Profile string       `json:"profile,omitempty"`
	Action  string       `json:"action,omitempty"`
	Output  string       `json:"output,omitempty"`
	Error   string       `json:"error,omitempty"`
	VM      *vm.VMStatus `json:"vm,omitempty"`
}

// LogsResponse holds the serial/console log of a VM.
type LogsResponse struct {
	VMID    int    `json:"vmid"`
	Arch    string `json:"arch"`
	Profile string `json:"profile"`
	LogFile string `json:"log_file"`
	Exists  bool   `json:"exists"`
	Content string `json:"content"`
}

type createVMRequest struct {
	Arch             string `json:"arch"`
	Profile          string `json:"profile"`
	VMID             int    `json:"vmid"`
	DiskSize         string `json:"disk_size"`
	RAM              string `json:"ram"`
	SMP              int    `json:"smp"`
	ISO              string `json:"iso"`
	StartAfterCreate bool   `json:"start_after_create"`
}

type startVMRequest struct {
	ISO *string `json:"iso"`
	RAM string  `json:"ram"`
	SMP int     `json:"smp"`
}

type updateVMRequest struct {
	ISO *string `json:"iso"`
}

type stopVMRequest struct {
	Force          bool `json:"force"`
	TimeoutSeconds int  `json:"timeout_seconds"`
}

// Server exposes the REST API and Proxmox-style Web UI embedded in the `lab` binary.
type Server struct {
	paths       config.Paths
	hostArch    string
	goArch      string
	kvmPath     string
	diskCreator func(diskPath, size string, out io.Writer) error
	opMu        sync.Mutex
	handler     http.Handler
}

// NewServer builds a Server ready to serve the REST API and embedded static assets.
func NewServer(paths config.Paths, opts Options) (*Server, error) {
	rawArch := opts.HostArch
	if rawArch == "" {
		rawArch = runtime.GOARCH
	}
	kvmPath := opts.KVMPath
	if kvmPath == "" {
		kvmPath = vm.DefaultKVMDevice
	}

	staticSub, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		return nil, fmt.Errorf("embedded static assets: %w", err)
	}

	s := &Server{
		paths:       paths,
		hostArch:    config.NormalizeArch(rawArch),
		goArch:      rawArch,
		kvmPath:     kvmPath,
		diskCreator: opts.DiskCreator,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/i18n/{lang}", s.handleI18n)
	mux.HandleFunc("GET /api/i18n", s.handleI18n)
	mux.HandleFunc("GET /api/host", s.handleHost)
	mux.HandleFunc("GET /api/vms", s.handleListVMs)
	mux.HandleFunc("GET /api/isos", s.handleListISOs)
	mux.HandleFunc("POST /api/vms", s.handleCreateVM)
	mux.HandleFunc("PATCH /api/vms/{vmid}", s.handleUpdateVM)
	mux.HandleFunc("PUT /api/vms/{vmid}", s.handleUpdateVM)
	mux.HandleFunc("POST /api/vms/{vmid}/start", s.handleStartVM)
	mux.HandleFunc("POST /api/vms/{vmid}/stop", s.handleStopVM)
	mux.HandleFunc("POST /api/vms/{vmid}/reboot", s.handleRebootVM)
	mux.HandleFunc("DELETE /api/vms/{vmid}", s.handleDestroyVM)
	mux.HandleFunc("GET /api/vms/{vmid}/logs", s.handleVMLogs)
	mux.HandleFunc("GET /api/vms/{vmid}/spice", s.handleVMSpice)
	mux.HandleFunc("/api/", s.handleNotFoundAPI)
	mux.Handle("/", http.FileServer(http.FS(staticSub)))

	s.handler = mux
	return s, nil
}

// Handler returns the main http.Handler (also used in tests with httptest).
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ListenAndServe starts the HTTP server and waits for SIGINT/SIGTERM for graceful shutdown.
func ListenAndServe(paths config.Paths, opts Options, out io.Writer) error {
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = DefaultAddr
	}
	srv, err := NewServer(paths, opts)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("TCP listen on %s failed: %w", addr, err)
	}
	defer removeOwnPIDFile(paths)

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Fprintln(out, i18n.T("cli.web.listening", "addr", ln.Addr().String()))
	fmt.Fprintln(out, i18n.T("cli.web.listening_sub", "arch", srv.hostArch, "dir", paths.LabDir))

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpSrv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case serveErr := <-errCh:
		return serveErr
	case sig := <-sigCh:
		fmt.Fprintf(out, "\n%s\n", i18n.T("cli.web.shutting_down", "sig", sig))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		return <-errCh
	}
}

func (s *Server) handleNotFoundAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: "API endpoint not found"})
}

func (s *Server) handleI18n(w http.ResponseWriter, r *http.Request) {
	lang := r.PathValue("lang")
	writeJSON(w, http.StatusOK, i18n.Catalog(lang))
}

func (s *Server) handleHost(w http.ResponseWriter, _ *http.Request) {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "penguins-host"
	}

	archNames, err := config.ListArchs(s.paths)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	usedIDs := make(map[int]bool)
	if instances, lErr := config.LoadAllVMs(s.paths); lErr == nil {
		for _, inst := range instances {
			usedIDs[inst.VMID] = true
		}
	}

	kvmAvail := vm.IsDeviceReadWrite(s.kvmPath)
	archInfos := make([]HostArchInfo, 0, len(archNames))
	for _, name := range archNames {
		archCfg, lErr := config.LoadArch(s.paths, name)
		if lErr != nil {
			continue
		}
		rt, rtOK := vm.ResolveRuntime(s.paths, archCfg)
		useKVM := vm.CanUseKVMOn(archCfg, s.hostArch, s.kvmPath)
		effMachine, effCPU, accel := vm.EffectiveSpec(archCfg, useKVM)
		minID, maxID := config.ArchVMIDRange(archCfg.Name)
		nextFree := 0
		for id := minID; id <= maxID; id++ {
			if !usedIDs[id] {
				nextFree = id
				break
			}
		}

		archInfos = append(archInfos, HostArchInfo{
			Name:          archCfg.Name,
			Description:   archCfg.Description,
			QemuBin:       archCfg.QemuBin,
			Machine:       effMachine,
			CPU:           effCPU,
			Accel:         accel,
			NativeHost:    config.NormalizeArch(archCfg.HostArch) == s.hostArch,
			RuntimeReady:  rtOK,
			RuntimeSource: rt.Source,
			VMIDMin:       minID,
			VMIDMax:       maxID,
			NextFreeVMID:  nextFree,
		})
	}

	writeJSON(w, http.StatusOK, HostResponse{
		Hostname:       hostname,
		HostArch:       s.hostArch,
		GOARCH:         s.goArch,
		CPUs:           runtime.NumCPU(),
		KVMDevice:      s.kvmPath,
		KVMAvailable:   kvmAvail,
		LabDir:         s.paths.LabDir,
		DefaultSSHUser: config.DefaultSSHUser,
		Archs:          archInfos,
	})
}

func (s *Server) handleListVMs(w http.ResponseWriter, _ *http.Request) {
	items, err := vm.List(s.paths, vm.ListOptions{
		HostArch: s.hostArch,
		KVMPath:  s.kvmPath,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleListISOs(w http.ResponseWriter, _ *http.Request) {
	isos, err := vm.ListISOs(s.paths)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, isos)
}

func (s *Server) handleCreateVM(w http.ResponseWriter, r *http.Request) {
	var req createVMRequest
	if err := decodeJSON(r.Body, &req, false); err != nil {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	var outBuf bytes.Buffer
	inst, err := vm.Create(s.paths, vm.CreateOptions{
		Arch:        req.Arch,
		Profile:     req.Profile,
		VMID:        req.VMID,
		DiskSize:    req.DiskSize,
		RAM:         req.RAM,
		SMP:         req.SMP,
		ISO:         req.ISO,
		CallerPWD:   s.paths.LabDir,
		DiskCreator: s.diskCreator,
	}, &outBuf)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, ActionResponse{
			OK:     false,
			Error:  err.Error(),
			Output: strings.TrimSpace(outBuf.String()),
		})
		return
	}

	action := "create"
	if req.StartAfterCreate {
		if startErr := vm.Start(s.paths, vm.StartOptions{
			Instance:  inst,
			ISOArg:    req.ISO,
			CallerPWD: s.paths.LabDir,
			HostArch:  s.hostArch,
			KVMPath:   s.kvmPath,
		}, &outBuf, &outBuf); startErr != nil {
			writeJSON(w, http.StatusConflict, ActionResponse{
				OK:      false,
				VMID:    inst.VMID,
				Arch:    inst.Arch,
				Profile: inst.Profile,
				Action:  "create+start",
				Error:   startErr.Error(),
				Output:  strings.TrimSpace(outBuf.String()),
			})
			return
		}
		action = "create+start"
	}

	var createdStatus *vm.VMStatus
	if list, lErr := vm.List(s.paths, vm.ListOptions{HostArch: s.hostArch, KVMPath: s.kvmPath}); lErr == nil {
		for i := range list {
			if list[i].VMID == inst.VMID {
				createdStatus = &list[i]
				break
			}
		}
	}

	writeJSON(w, http.StatusCreated, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  action,
		Output:  strings.TrimSpace(outBuf.String()),
		VM:      createdStatus,
	})
}

func (s *Server) lookupVMStatus(vmid int) *vm.VMStatus {
	list, err := vm.List(s.paths, vm.ListOptions{HostArch: s.hostArch, KVMPath: s.kvmPath})
	if err != nil {
		return nil
	}
	for i := range list {
		if list[i].VMID == vmid {
			return &list[i]
		}
	}
	return nil
}

func (s *Server) handleUpdateVM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	var req updateVMRequest
	if err := decodeJSON(r.Body, &req, false); err != nil {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	if req.ISO != nil {
		updated, setErr := vm.SetISO(s.paths, inst, *req.ISO, s.paths.LabDir)
		if setErr != nil {
			writeJSON(w, http.StatusBadRequest, ActionResponse{
				OK:    false,
				VMID:  inst.VMID,
				Error: setErr.Error(),
			})
			return
		}
		inst = updated
	}

	msg := fmt.Sprintf("VM %s updated", config.FormatVMID(inst.VMID))
	if req.ISO != nil {
		if inst.ISO == "" {
			msg = fmt.Sprintf("VM %s: ISO cleared (UEFI disk boot)", config.FormatVMID(inst.VMID))
		} else {
			msg = fmt.Sprintf("VM %s: ISO set to %s", config.FormatVMID(inst.VMID), inst.ISO)
		}
	}

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "update",
		Output:  msg,
		VM:      s.lookupVMStatus(inst.VMID),
	})
}

func (s *Server) handleStartVM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	var req startVMRequest
	if err := decodeJSON(r.Body, &req, true); err != nil {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	isoArg := ""
	if req.ISO != nil {
		updated, setErr := vm.SetISO(s.paths, inst, *req.ISO, s.paths.LabDir)
		if setErr != nil {
			writeJSON(w, http.StatusBadRequest, ActionResponse{
				OK:    false,
				VMID:  inst.VMID,
				Error: setErr.Error(),
			})
			return
		}
		inst = updated
		isoArg = inst.ISO
	}

	var outBuf bytes.Buffer
	if err := vm.Start(s.paths, vm.StartOptions{
		Instance:    inst,
		ISOArg:      isoArg,
		CallerPWD:   s.paths.LabDir,
		RAMOverride: req.RAM,
		SMPOverride: req.SMP,
		HostArch:    s.hostArch,
		KVMPath:     s.kvmPath,
	}, &outBuf, &outBuf); err != nil {
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: strings.TrimSpace(outBuf.String()),
		})
		return
	}

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "start",
		Output:  strings.TrimSpace(outBuf.String()),
		VM:      s.lookupVMStatus(inst.VMID),
	})
}

func (s *Server) handleStopVM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	var req stopVMRequest
	if err := decodeJSON(r.Body, &req, true); err != nil {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	var outBuf bytes.Buffer
	if err := vm.Stop(s.paths, inst, vm.StopOptions{
		Force:   req.Force,
		Timeout: time.Duration(req.TimeoutSeconds) * time.Second,
	}, &outBuf); err != nil {
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: strings.TrimSpace(outBuf.String()),
		})
		return
	}

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "stop",
		Output:  strings.TrimSpace(outBuf.String()),
	})
}

func (s *Server) handleRebootVM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	var outBuf bytes.Buffer
	if err := vm.Reboot(s.paths, inst, &outBuf); err != nil {
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: strings.TrimSpace(outBuf.String()),
		})
		return
	}

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "reboot",
		Output:  strings.TrimSpace(outBuf.String()),
	})
}

func (s *Server) handleDestroyVM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	forceStop := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"

	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	var outBuf bytes.Buffer
	if forceStop {
		_ = vm.Stop(s.paths, inst, vm.StopOptions{Force: true, Timeout: 3 * time.Second}, &outBuf)
	}

	if err := vm.Destroy(s.paths, inst, &outBuf); err != nil {
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: strings.TrimSpace(outBuf.String()),
		})
		return
	}

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "destroy",
		Output:  strings.TrimSpace(outBuf.String()),
	})
}

func (s *Server) handleVMLogs(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	lines := 250
	if raw := strings.TrimSpace(r.URL.Query().Get("lines")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n >= 0 && n <= 5000 {
			lines = n
		}
	}

	logFile, exists, content, err := vm.ReadLogs(s.paths, inst, lines)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, LogsResponse{
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		LogFile: logFile,
		Exists:  exists,
		Content: content,
	})
}

func (s *Server) handleVMSpice(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	config.ApplyVMDefaults(&inst.VMConfig)

	archCfg, err := config.LoadArch(s.paths, inst.Arch)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	_, st, running := vm.GetRunningState(s.paths, inst, archCfg)
	if !running {
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:    false,
			VMID:  inst.VMID,
			Error: fmt.Sprintf("VM %s (%s/%s) is not running", config.FormatVMID(inst.VMID), inst.Arch, inst.Profile),
		})
		return
	}

	spiceHost := resolveSpiceConnectHost(inst.SpiceHost, r.Host)
	spicePort := inst.SpicePort
	if st.SpicePort > 0 {
		spicePort = st.SpicePort
	}
	vmidFormatted := config.FormatVMID(inst.VMID)
	body := vm.FormatVirtViewerVV(inst, spiceHost, spicePort)

	w.Header().Set("Content-Type", "application/x-virt-viewer; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"vm-%s.vv\"", vmidFormatted))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

func resolveSpiceConnectHost(configuredHost, reqHost string) string {
	h := strings.TrimSpace(configuredHost)
	if h != "" && h != "0.0.0.0" && h != "::" {
		return h
	}
	candidate := strings.TrimSpace(reqHost)
	if hostOnly, _, err := net.SplitHostPort(candidate); err == nil {
		candidate = hostOnly
	}
	candidate = strings.Trim(candidate, "[]")
	if candidate != "" && candidate != "0.0.0.0" && candidate != "::" && candidate != "example.com" {
		return candidate
	}
	return config.DefaultSpiceHost
}

func parsePathVMID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, isVMID, err := config.ParseVMIDArg(r.PathValue("vmid"))
	if err != nil || !isVMID {
		msg := "invalid vmid (expected 01–99)"
		if err != nil {
			msg = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: msg})
		return 0, false
	}
	return id, true
}

func decodeJSON(body io.ReadCloser, dst any, optional bool) error {
	if body == nil {
		if optional {
			return nil
		}
		return fmt.Errorf("missing JSON body")
	}
	defer body.Close()

	raw, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if optional {
			return nil
		}
		return fmt.Errorf("empty JSON body")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}
