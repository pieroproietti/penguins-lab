package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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

const (
	// DefaultHost is the default loopback interface for the Web UI HTTP server.
	DefaultHost = "127.0.0.1"
	// DefaultPort is the default TCP port for the Web UI HTTP server (Proxmox VE uses 8006).
	DefaultPort = "7006"
	// DefaultAddr is the default Web UI listen address, bound strictly to 127.0.0.1.
	DefaultAddr = DefaultHost + ":" + DefaultPort
	// EnvBindAddr optionally overrides the Web UI bind address when no CLI bind flag is set.
	EnvBindAddr = "PENGUINS_LAB_BIND"
)

//go:embed static/*
var embeddedStatic embed.FS

// Options configures the Web UI HTTP server.
type Options struct {
	Addr        string
	Host        string
	Port        string
	HostArch    string
	KVMPath     string
	DiskCreator func(diskPath, size string, out io.Writer) error
}

// ResolveListenAddr normalizes an HTTP listen address from optional addr/bind, host, and port
// overrides, always defaulting an omitted host (including ":<port>") strictly to 127.0.0.1
// so the Web UI never listens on all interfaces unless explicitly requested (e.g. 0.0.0.0 or ::).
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

// NormalizeListenAddr normalizes a single listen address string, defaulting an empty string or
// omitted host (":<port>") to 127.0.0.1.
func NormalizeListenAddr(addr string) (string, error) {
	return ResolveListenAddr(addr, "", "")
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
	Status         string         `json:"status"`
	HostArch       string         `json:"host_arch"`
	GOARCH         string         `json:"goarch"`
	CPUs           int            `json:"cpus"`
	CPU            float64        `json:"cpu"`
	Mem            int64          `json:"mem"`
	MaxMem         int64          `json:"maxmem"`
	Uptime         int64          `json:"uptime"`
	KVMDevice      string         `json:"kvm_device"`
	KVMAvailable   bool           `json:"kvm_available"`
	LabDir         string         `json:"lab_dir"`
	DefaultSSHUser string         `json:"default_ssh_user"`
	Archs          []HostArchInfo `json:"archs"`
}

// TaskEntry records a recent VM action for the Proxmox-style bottom task panel (`GET /api/tasks`).
type TaskEntry struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Action      string `json:"action"`
	VMID        int    `json:"vmid,omitempty"`
	VMIDText    string `json:"vmid_formatted,omitempty"`
	Node        string `json:"node"`
	Description string `json:"description"`
	StartTime   int64  `json:"starttime"`
	EndTime     int64  `json:"endtime"`
	Status      string `json:"status"`
	OK          bool   `json:"ok"`
	Output      string `json:"output,omitempty"`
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
	Task    *TaskEntry   `json:"task,omitempty"`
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
	Name             string `json:"name"`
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
	Name     *string `json:"name,omitempty"`
	Profile  *string `json:"profile,omitempty"`
	Delete   string  `json:"delete,omitempty"`
	SMP      *int    `json:"smp,omitempty"`
	Cores    *int    `json:"cores,omitempty"`
	RAM      *string `json:"ram,omitempty"`
	DiskSize *string `json:"disk_size,omitempty"`
	ISO      *string `json:"iso,omitempty"`
	SSHPort  *int    `json:"ssh_port,omitempty"`
	Boot     *string `json:"boot,omitempty"`
}

type stopVMRequest struct {
	Force          bool `json:"force"`
	TimeoutSeconds int  `json:"timeout_seconds"`
}

type cdromVMRequest struct {
	ISO   string `json:"iso"`
	Eject bool   `json:"eject"`
}

const maxRecordedTasks = 100

// Server exposes the REST API and Proxmox-style Web UI embedded in the `lab` binary.
type Server struct {
	paths       config.Paths
	hostArch    string
	goArch      string
	kvmPath     string
	diskCreator func(diskPath, size string, out io.Writer) error
	indexHTML   []byte
	opMu        sync.Mutex
	tasksMu     sync.Mutex
	taskSeq     uint64
	tasks       []TaskEntry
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
	indexRaw, err := fs.ReadFile(staticSub, "index.html")
	if err != nil {
		return nil, fmt.Errorf("embedded index.html: %w", err)
	}

	s := &Server{
		paths:       paths,
		hostArch:    config.NormalizeArch(rawArch),
		goArch:      rawArch,
		kvmPath:     kvmPath,
		diskCreator: opts.DiskCreator,
		indexHTML:   indexRaw,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /index.html", s.handleIndex)
	mux.HandleFunc("GET /api/i18n/{lang}", s.handleI18n)
	mux.HandleFunc("GET /api/i18n", s.handleI18n)
	mux.HandleFunc("GET /api/host", s.handleHost)
	mux.HandleFunc("GET /api/vms", s.handleListVMs)
	mux.HandleFunc("GET /api/isos", s.handleListISOs)
	mux.HandleFunc("GET /api/tasks", s.handleListTasks)
	mux.HandleFunc("POST /api/vms", s.handleCreateVM)
	mux.HandleFunc("PATCH /api/vms/{vmid}", s.handleUpdateVM)
	mux.HandleFunc("PUT /api/vms/{vmid}", s.handleUpdateVM)
	mux.HandleFunc("PATCH /api/vms/{vmid}/config", s.handleUpdateVM)
	mux.HandleFunc("PUT /api/vms/{vmid}/config", s.handleUpdateVM)
	mux.HandleFunc("POST /api/vms/{vmid}/config", s.handleUpdateVM)
	mux.HandleFunc("POST /api/vms/{vmid}/cdrom", s.handleVMCDROM)
	mux.HandleFunc("PUT /api/vms/{vmid}/cdrom", s.handleVMCDROM)
	mux.HandleFunc("DELETE /api/vms/{vmid}/cdrom", s.handleVMEjectCDROM)
	mux.HandleFunc("POST /api/vms/{vmid}/cdrom/eject", s.handleVMEjectCDROM)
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
	addr, err := ResolveListenAddr(opts.Addr, opts.Host, opts.Port)
	if err != nil {
		return err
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

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	title := html.EscapeString(s.nodeName() + ": lab")
	page := string(s.indexHTML)
	if start := strings.Index(page, "<title>"); start >= 0 {
		if end := strings.Index(page[start:], "</title>"); end >= 0 {
			page = page[:start] + "<title>" + title + "</title>" + page[start+end+len("</title>"):]
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, page)
}

func (s *Server) handleNotFoundAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: "API endpoint not found"})
}

func (s *Server) handleI18n(w http.ResponseWriter, r *http.Request) {
	lang := r.PathValue("lang")
	writeJSON(w, http.StatusOK, i18n.Catalog(lang))
}

func (s *Server) nodeName() string {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		return "penguins-host"
	}
	return hostname
}

func (s *Server) recordTask(taskType, action string, vmid int, desc string, started time.Time, err error, output string) TaskEntry {
	now := time.Now()
	if started.IsZero() {
		started = now
	}
	status := "OK"
	ok := true
	if err != nil {
		ok = false
		status = "ERROR: " + err.Error()
	}
	vmidText := ""
	if vmid > 0 {
		vmidText = config.FormatVMID(vmid)
	}
	node := s.nodeName()

	s.tasksMu.Lock()
	s.taskSeq++
	seq := s.taskSeq
	entry := TaskEntry{
		ID:          fmt.Sprintf("UPID:%s:%08X:%s:%s", node, seq, taskType, vmidText),
		Type:        taskType,
		Action:      action,
		VMID:        vmid,
		VMIDText:    vmidText,
		Node:        node,
		Description: desc,
		StartTime:   started.Unix(),
		EndTime:     now.Unix(),
		Status:      status,
		OK:          ok,
		Output:      output,
	}
	s.tasks = append(s.tasks, entry)
	if len(s.tasks) > maxRecordedTasks {
		s.tasks = append([]TaskEntry(nil), s.tasks[len(s.tasks)-maxRecordedTasks:]...)
	}
	s.tasksMu.Unlock()
	return entry
}

func (s *Server) handleListTasks(w http.ResponseWriter, _ *http.Request) {
	s.tasksMu.Lock()
	out := make([]TaskEntry, len(s.tasks))
	for i := range s.tasks {
		out[i] = s.tasks[len(s.tasks)-1-i]
	}
	s.tasksMu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func inspectHostMetrics(numCPU int) (uptimeSec int64, cpuRatio float64, usedMem, maxMem int64) {
	if upRaw, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(upRaw))
		if len(fields) > 0 {
			if up, pErr := strconv.ParseFloat(fields[0], 64); pErr == nil && up > 0 {
				uptimeSec = int64(up)
			}
		}
	}
	if loadRaw, err := os.ReadFile("/proc/loadavg"); err == nil && numCPU > 0 {
		fields := strings.Fields(string(loadRaw))
		if len(fields) > 0 {
			if l1, pErr := strconv.ParseFloat(fields[0], 64); pErr == nil && l1 >= 0 {
				cpuRatio = l1 / float64(numCPU)
				if cpuRatio > 1 {
					cpuRatio = 1
				}
				cpuRatio = float64(int(cpuRatio*1000+0.5)) / 1000
			}
		}
	}
	if memRaw, err := os.ReadFile("/proc/meminfo"); err == nil {
		var totalKB, availKB int64
		var hasAvail bool
		for _, line := range strings.Split(string(memRaw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			val, pErr := strconv.ParseInt(fields[1], 10, 64)
			if pErr != nil {
				continue
			}
			switch fields[0] {
			case "MemTotal:":
				totalKB = val
			case "MemAvailable:":
				availKB = val
				hasAvail = true
			}
		}
		if totalKB > 0 {
			maxMem = totalKB * 1024
			if hasAvail && availKB <= totalKB {
				usedMem = (totalKB - availKB) * 1024
			}
		}
	}
	return uptimeSec, cpuRatio, usedMem, maxMem
}

func (s *Server) handleHost(w http.ResponseWriter, _ *http.Request) {
	hostname := s.nodeName()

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

	numCPU := runtime.NumCPU()
	uptimeSec, cpuRatio, usedMem, maxMem := inspectHostMetrics(numCPU)

	writeJSON(w, http.StatusOK, HostResponse{
		Hostname:       hostname,
		Status:         "online",
		HostArch:       s.hostArch,
		GOARCH:         s.goArch,
		CPUs:           numCPU,
		CPU:            cpuRatio,
		Mem:            usedMem,
		MaxMem:         maxMem,
		Uptime:         uptimeSec,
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

	reqName := strings.TrimSpace(req.Name)
	if reqName == "" {
		reqName = strings.TrimSpace(req.Profile)
	}

	started := time.Now()
	var outBuf bytes.Buffer
	inst, err := vm.Create(s.paths, vm.CreateOptions{
		Arch:        req.Arch,
		Profile:     reqName,
		VMID:        req.VMID,
		DiskSize:    req.DiskSize,
		RAM:         req.RAM,
		SMP:         req.SMP,
		ISO:         req.ISO,
		CallerPWD:   s.paths.LabDir,
		DiskCreator: s.diskCreator,
	}, &outBuf)
	if err != nil {
		outStr := strings.TrimSpace(outBuf.String())
		label := reqName
		if label == "" {
			label = "auto"
		}
		desc := fmt.Sprintf("Create VM (%s/%s)", strings.TrimSpace(req.Arch), label)
		task := s.recordTask("qmcreate", "create", req.VMID, desc, started, err, outStr)
		writeJSON(w, http.StatusBadRequest, ActionResponse{
			OK:     false,
			Error:  err.Error(),
			Output: outStr,
			Task:   &task,
		})
		return
	}

	action := "create"
	createOut := strings.TrimSpace(outBuf.String())
	createDesc := fmt.Sprintf("VM %s (%s) - Create", config.FormatVMID(inst.VMID), inst.Profile)
	task := s.recordTask("qmcreate", "create", inst.VMID, createDesc, started, nil, createOut)

	if req.StartAfterCreate {
		startTime := time.Now()
		if startErr := vm.Start(s.paths, vm.StartOptions{
			Instance:  inst,
			ISOArg:    req.ISO,
			CallerPWD: s.paths.LabDir,
			HostArch:  s.hostArch,
			KVMPath:   s.kvmPath,
		}, &outBuf, &outBuf); startErr != nil {
			outStr := strings.TrimSpace(outBuf.String())
			startDesc := fmt.Sprintf("VM %s (%s) - Start", config.FormatVMID(inst.VMID), inst.Profile)
			startTask := s.recordTask("qmstart", "start", inst.VMID, startDesc, startTime, startErr, outStr)
			writeJSON(w, http.StatusConflict, ActionResponse{
				OK:      false,
				VMID:    inst.VMID,
				Arch:    inst.Arch,
				Profile: inst.Profile,
				Action:  "create+start",
				Error:   startErr.Error(),
				Output:  outStr,
				Task:    &startTask,
			})
			return
		}
		action = "create+start"
		startDesc := fmt.Sprintf("VM %s (%s) - Start", config.FormatVMID(inst.VMID), inst.Profile)
		task = s.recordTask("qmstart", "start", inst.VMID, startDesc, startTime, nil, strings.TrimSpace(outBuf.String()))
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
		Task:    &task,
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

func updateErrorStatus(err error) int {
	if errors.Is(err, vm.ErrVMRunning) || errors.Is(err, vm.ErrQMPTrayLocked) || errors.Is(err, vm.ErrQMPUnavailable) {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

func (s *Server) isVMRunning(inst config.VMInstance) bool {
	archCfg, err := config.LoadArch(s.paths, inst.Arch)
	if err != nil {
		return false
	}
	_, _, running := vm.GetRunningState(s.paths, inst, archCfg)
	return running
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

	started := time.Now()
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	namePtr := req.Name
	if namePtr == nil && req.Profile != nil {
		namePtr = req.Profile
	}
	isoPtr := req.ISO
	if strings.TrimSpace(req.Delete) != "" {
		for _, field := range strings.FieldsFunc(req.Delete, func(r rune) bool { return r == ',' || r == ' ' }) {
			switch strings.ToLower(strings.TrimSpace(field)) {
			case "name":
				empty := ""
				namePtr = &empty
			case "ide2", "cdrom", "iso":
				empty := ""
				isoPtr = &empty
			}
		}
	}

	smpPtr := req.SMP
	if smpPtr == nil && req.Cores != nil {
		smpPtr = req.Cores
	}
	hasHW := smpPtr != nil || req.RAM != nil || req.DiskSize != nil || req.SSHPort != nil || req.Boot != nil
	onlyISO := isoPtr != nil && namePtr == nil && !hasHW
	onlyName := namePtr != nil && isoPtr == nil && !hasHW
	wasRunning := s.isVMRunning(inst)

	isEject := onlyISO && (strings.TrimSpace(*isoPtr) == "" || strings.EqualFold(strings.TrimSpace(*isoPtr), "none"))
	desc := fmt.Sprintf("VM %s (%s) - Configure Hardware", config.FormatVMID(inst.VMID), inst.Profile)
	if onlyName {
		desc = fmt.Sprintf("VM %s (%s) - Set Name", config.FormatVMID(inst.VMID), inst.Profile)
	} else if onlyISO {
		if isEject {
			desc = fmt.Sprintf("VM %s (%s) - CD/DVD: Eject ISO", config.FormatVMID(inst.VMID), inst.Profile)
		} else {
			desc = fmt.Sprintf("VM %s (%s) - CD/DVD: Mount ISO", config.FormatVMID(inst.VMID), inst.Profile)
		}
	}

	updated, updErr := vm.UpdateHardware(s.paths, inst, vm.UpdateOptions{
		Name:     namePtr,
		SMP:      smpPtr,
		RAM:      req.RAM,
		DiskSize: req.DiskSize,
		ISO:      isoPtr,
		SSHPort:  req.SSHPort,
		Boot:     req.Boot,
	}, s.paths.LabDir)
	if updErr != nil {
		task := s.recordTask("qmconfig", "config", inst.VMID, desc, started, updErr, "")
		writeJSON(w, updateErrorStatus(updErr), ActionResponse{
			OK:    false,
			VMID:  inst.VMID,
			Error: updErr.Error(),
			Task:  &task,
		})
		return
	}
	inst = updated

	msg := fmt.Sprintf("VM %s configuration updated", config.FormatVMID(inst.VMID))
	if onlyName {
		desc = fmt.Sprintf("VM %s (%s) - Set Name", config.FormatVMID(inst.VMID), inst.Profile)
		msg = fmt.Sprintf("VM %s: name set to %s", config.FormatVMID(inst.VMID), inst.Profile)
	} else if onlyISO {
		if inst.ISO == "" {
			if wasRunning {
				msg = fmt.Sprintf("VM %s: CD-ROM ISO ejected (live via QMP)", config.FormatVMID(inst.VMID))
			} else {
				msg = fmt.Sprintf("VM %s: ISO cleared (UEFI disk boot)", config.FormatVMID(inst.VMID))
			}
		} else {
			desc = fmt.Sprintf("VM %s (%s) - CD/DVD: Mount %s", config.FormatVMID(inst.VMID), inst.Profile, inst.ISO)
			if wasRunning {
				msg = fmt.Sprintf("VM %s: ISO set to %s (live via QMP)", config.FormatVMID(inst.VMID), inst.ISO)
			} else {
				msg = fmt.Sprintf("VM %s: ISO set to %s", config.FormatVMID(inst.VMID), inst.ISO)
			}
		}
	}

	task := s.recordTask("qmconfig", "config", inst.VMID, desc, started, nil, msg)

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "update",
		Output:  msg,
		VM:      s.lookupVMStatus(inst.VMID),
		Task:    &task,
	})
}

func (s *Server) handleVMCDROM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	var req cdromVMRequest
	if err := decodeJSON(r.Body, &req, false); err != nil {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	targetISO := req.ISO
	if req.Eject {
		targetISO = ""
	}
	s.applyCDROMUpdate(w, id, targetISO)
}

func (s *Server) handleVMEjectCDROM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}
	s.applyCDROMUpdate(w, id, "")
}

func (s *Server) applyCDROMUpdate(w http.ResponseWriter, id int, rawISO string) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	started := time.Now()
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	wasRunning := s.isVMRunning(inst)
	trimmed := strings.TrimSpace(rawISO)
	isEject := trimmed == "" || strings.EqualFold(trimmed, "none")

	action := "cdrom-mount"
	desc := fmt.Sprintf("VM %s (%s) - CD/DVD: Mount ISO", config.FormatVMID(inst.VMID), inst.Profile)
	if isEject {
		action = "cdrom-eject"
		desc = fmt.Sprintf("VM %s (%s) - CD/DVD: Eject ISO", config.FormatVMID(inst.VMID), inst.Profile)
	}

	updated, updErr := vm.SetISO(s.paths, inst, rawISO, s.paths.LabDir)
	if updErr != nil {
		task := s.recordTask("qmconfig", action, inst.VMID, desc, started, updErr, "")
		writeJSON(w, updateErrorStatus(updErr), ActionResponse{
			OK:    false,
			VMID:  inst.VMID,
			Error: updErr.Error(),
			Task:  &task,
		})
		return
	}
	inst = updated

	var msg string
	if inst.ISO == "" {
		if wasRunning {
			msg = fmt.Sprintf("VM %s: CD-ROM ISO ejected (live via QMP)", config.FormatVMID(inst.VMID))
		} else {
			msg = fmt.Sprintf("VM %s: ISO cleared (UEFI disk boot)", config.FormatVMID(inst.VMID))
		}
	} else {
		desc = fmt.Sprintf("VM %s (%s) - CD/DVD: Mount %s", config.FormatVMID(inst.VMID), inst.Profile, inst.ISO)
		if wasRunning {
			msg = fmt.Sprintf("VM %s: ISO set to %s (live via QMP)", config.FormatVMID(inst.VMID), inst.ISO)
		} else {
			msg = fmt.Sprintf("VM %s: ISO set to %s", config.FormatVMID(inst.VMID), inst.ISO)
		}
	}

	task := s.recordTask("qmconfig", action, inst.VMID, desc, started, nil, msg)
	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  action,
		Output:  msg,
		VM:      s.lookupVMStatus(inst.VMID),
		Task:    &task,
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

	started := time.Now()
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	desc := fmt.Sprintf("VM %s (%s) - Start", config.FormatVMID(inst.VMID), inst.Profile)
	isoArg := ""
	if req.ISO != nil {
		updated, setErr := vm.SetISO(s.paths, inst, *req.ISO, s.paths.LabDir)
		if setErr != nil {
			status := http.StatusBadRequest
			if errors.Is(setErr, vm.ErrVMRunning) {
				status = http.StatusConflict
			}
			task := s.recordTask("qmstart", "start", inst.VMID, desc, started, setErr, "")
			writeJSON(w, status, ActionResponse{
				OK:    false,
				VMID:  inst.VMID,
				Error: setErr.Error(),
				Task:  &task,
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
		outStr := strings.TrimSpace(outBuf.String())
		task := s.recordTask("qmstart", "start", inst.VMID, desc, started, err, outStr)
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: outStr,
			Task:   &task,
		})
		return
	}

	outStr := strings.TrimSpace(outBuf.String())
	task := s.recordTask("qmstart", "start", inst.VMID, desc, started, nil, outStr)
	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "start",
		Output:  outStr,
		VM:      s.lookupVMStatus(inst.VMID),
		Task:    &task,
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

	started := time.Now()
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	taskType := "qmshutdown"
	actionLabel := "Shutdown"
	if req.Force {
		taskType = "qmstop"
		actionLabel = "Stop"
	}
	desc := fmt.Sprintf("VM %s (%s) - %s", config.FormatVMID(inst.VMID), inst.Profile, actionLabel)

	var outBuf bytes.Buffer
	if err := vm.Stop(s.paths, inst, vm.StopOptions{
		Force:   req.Force,
		Timeout: time.Duration(req.TimeoutSeconds) * time.Second,
	}, &outBuf); err != nil {
		outStr := strings.TrimSpace(outBuf.String())
		task := s.recordTask(taskType, "stop", inst.VMID, desc, started, err, outStr)
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: outStr,
			Task:   &task,
		})
		return
	}

	outStr := strings.TrimSpace(outBuf.String())
	task := s.recordTask(taskType, "stop", inst.VMID, desc, started, nil, outStr)
	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "stop",
		Output:  outStr,
		Task:    &task,
	})
}

func (s *Server) handleRebootVM(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathVMID(w, r)
	if !ok {
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	started := time.Now()
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	desc := fmt.Sprintf("VM %s (%s) - Reboot", config.FormatVMID(inst.VMID), inst.Profile)
	var outBuf bytes.Buffer
	if err := vm.Reboot(s.paths, inst, &outBuf); err != nil {
		outStr := strings.TrimSpace(outBuf.String())
		task := s.recordTask("qmreboot", "reboot", inst.VMID, desc, started, err, outStr)
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: outStr,
			Task:   &task,
		})
		return
	}

	outStr := strings.TrimSpace(outBuf.String())
	task := s.recordTask("qmreboot", "reboot", inst.VMID, desc, started, nil, outStr)
	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "reboot",
		Output:  outStr,
		Task:    &task,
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

	started := time.Now()
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	desc := fmt.Sprintf("VM %s (%s) - Destroy", config.FormatVMID(inst.VMID), inst.Profile)
	var outBuf bytes.Buffer
	if forceStop {
		_ = vm.Stop(s.paths, inst, vm.StopOptions{Force: true, Timeout: 3 * time.Second}, &outBuf)
	}

	if err := vm.Destroy(s.paths, inst, &outBuf); err != nil {
		outStr := strings.TrimSpace(outBuf.String())
		task := s.recordTask("qmdestroy", "destroy", inst.VMID, desc, started, err, outStr)
		writeJSON(w, http.StatusConflict, ActionResponse{
			OK:     false,
			VMID:   inst.VMID,
			Error:  err.Error(),
			Output: outStr,
			Task:   &task,
		})
		return
	}

	outStr := strings.TrimSpace(outBuf.String())
	task := s.recordTask("qmdestroy", "destroy", inst.VMID, desc, started, nil, outStr)
	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		Action:  "destroy",
		Output:  outStr,
		Task:    &task,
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
