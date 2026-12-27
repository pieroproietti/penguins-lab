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
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/qmp"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

// DefaultAddr è l'indirizzo di ascolto predefinito di `./lab web` (ispirato a :8006 di Proxmox VE).
const DefaultAddr = "127.0.0.1:7006"

//go:embed static/*
var embeddedStatic embed.FS

// Options configura il server HTTP della Web UI.
type Options struct {
	Addr     string
	HostArch string
	KVMPath  string
}

// HostArchSummary descrive lo stato runtime e accelerazione di una singola architettura configurata.
type HostArchSummary struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	QemuBin       string `json:"qemu_bin"`
	Machine       string `json:"machine"`
	CPU           string `json:"cpu"`
	Accel         string `json:"accel"`
	NativeHost    bool   `json:"native_host"`
	RuntimeReady  bool   `json:"runtime_ready"`
	RuntimeSource string `json:"runtime_source,omitempty"`
	SSHPort       int    `json:"ssh_port"`
	SpicePort     int    `json:"spice_port"`
	VMIDMin       int    `json:"vmid_min"`
	VMIDMax       int    `json:"vmid_max"`
}

// HostResponse è il payload JSON restituito da `GET /api/host`.
type HostResponse struct {
	Hostname       string            `json:"hostname"`
	HostArch       string            `json:"host_arch"`
	GOARCH         string            `json:"goarch"`
	KVMDevice      string            `json:"kvm_device"`
	KVMAvailable   bool              `json:"kvm_available"`
	CPUs           int               `json:"cpus"`
	LabDir         string            `json:"lab_dir"`
	DefaultSSHUser string            `json:"default_ssh_user"`
	Profiles       []string          `json:"profiles"`
	Archs          []HostArchSummary `json:"archs"`
}

// VMItem descrive una singola VM configurata restituita da `GET /api/vms`.
type VMItem struct {
	VMID          int    `json:"vmid"`
	VMIDFormatted string `json:"vmid_formatted"`
	Name          string `json:"name"`
	Arch          string `json:"arch"`
	Profile       string `json:"profile"`
	Status        string `json:"status"`
	Running       bool   `json:"running"`
	QMPStatus     string `json:"qmp_status,omitempty"`
	PID           int    `json:"pid,omitempty"`
	Daemon        bool   `json:"daemon"`
	Accel         string `json:"accel"`
	QemuBin       string `json:"qemu_bin"`
	Machine       string `json:"machine"`
	CPU           string `json:"cpu"`
	SMP           int    `json:"smp"`
	RAM           string `json:"ram"`
	DiskSize      string `json:"disk_size"`
	HasDisk       bool   `json:"has_disk"`
	DiskBytes     int64  `json:"disk_bytes"`
	HasNVRAM      bool   `json:"has_nvram"`
	CDROMBus      string `json:"cdrom_bus"`
	DisplayDevice string `json:"display_device"`
	DisplayRes    string `json:"display_res"`
	SSHBind       string `json:"ssh_bind"`
	SSHPort       int    `json:"ssh_port"`
	SSHUser       string `json:"ssh_user"`
	SpiceHost     string `json:"spice_host"`
	SpicePort     int    `json:"spice_port"`
	ISO           string `json:"iso,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
	RuntimeReady  bool   `json:"runtime_ready"`
	RuntimeSource string `json:"runtime_source,omitempty"`
}

// ISOItem descrive un file immagine `.iso` presente in `./iso/`.
type ISOItem struct {
	Name      string `json:"name"`
	RelPath   string `json:"rel_path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
	ModTime   string `json:"mod_time"`
	ArchHint  string `json:"arch_hint,omitempty"`
}

// ActionResponse è la risposta JSON standard per le operazioni POST sulle VM.
type ActionResponse struct {
	OK      bool   `json:"ok"`
	VMID    int    `json:"vmid,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Profile string `json:"profile,omitempty"`
	Action  string `json:"action,omitempty"`
	Output  string `json:"output,omitempty"`
	Error   string `json:"error,omitempty"`
}

// LogsResponse contiene le ultime righe del log seriale di una VM.
type LogsResponse struct {
	Arch    string `json:"arch"`
	LogFile string `json:"log_file"`
	Exists  bool   `json:"exists"`
	Content string `json:"content"`
}

type startRequest struct {
	ISO      string `json:"iso"`
	RAM      string `json:"ram"`
	SMP      int    `json:"smp"`
	AutoInit bool   `json:"auto_init"`
}

type stopRequest struct {
	Force          bool `json:"force"`
	TimeoutSeconds int  `json:"timeout_seconds"`
}

type initRequest struct {
	Size string `json:"size"`
	VMID int    `json:"vmid"`
}

// Server espone le API REST, i terminali WebSocket+PTY e gli asset statici embeddati della Web UI di Penguins Lab.
type Server struct {
	paths        config.Paths
	hostArch     string
	goArch       string
	kvmPath      string
	shellBin     string
	sshBin       string
	opMu         sync.Mutex
	termMu       sync.Mutex
	termSessions map[*terminalSession]struct{}
	handler      http.Handler
}

// NewServer costruisce un'istanza Server pronta a servire richieste HTTP.
func NewServer(paths config.Paths, opts Options) (*Server, error) {
	rawArch := opts.HostArch
	if rawArch == "" {
		rawArch = runtime.GOARCH
	}
	kvmPath := opts.KVMPath
	if kvmPath == "" {
		kvmPath = "/dev/kvm"
	}

	staticSub, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		return nil, fmt.Errorf("caricamento asset statici embeddati: %w", err)
	}

	s := &Server{
		paths:    paths,
		hostArch: config.NormalizeArch(rawArch),
		goArch:   rawArch,
		kvmPath:  kvmPath,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/host", s.handleHost)
	mux.HandleFunc("GET /api/vms", s.handleListVMs)
	mux.HandleFunc("GET /api/isos", s.handleListISOs)
	mux.HandleFunc("GET /api/terminal/host", s.handleTerminalHost)
	mux.HandleFunc("GET /api/terminal/vm/{vmid}", s.handleTerminalVM)
	mux.HandleFunc("GET /api/vms/{vmid}/logs", s.handleVMLogsByID)
	mux.HandleFunc("GET /api/vms/{arch}/{profile}/logs", s.handleVMLogsByArchProfile)
	mux.HandleFunc("POST /api/vms/{vmid}/{action}", s.handleVMActionByID)
	mux.HandleFunc("POST /api/vms/{arch}/{profile}/{action}", s.handleVMActionByArchProfile)
	mux.HandleFunc("/api/", s.handleNotFoundAPI)
	mux.Handle("/", http.FileServer(http.FS(staticSub)))

	s.handler = mux
	return s, nil
}

// Handler restituisce l'http.Handler registrato (utile anche nei test con httptest).
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ListenAndServe avvia il server HTTP sull'indirizzo configurato e gestisce SIGINT/SIGTERM.
func ListenAndServe(paths config.Paths, opts Options, out io.Writer) error {
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = DefaultAddr
	}

	srvModel, err := NewServer(paths, opts)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("apertura socket TCP %s fallita: %w", addr, err)
	}

	httpSrv := &http.Server{
		Handler:           srvModel.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	httpSrv.RegisterOnShutdown(srvModel.Close)

	fmt.Fprintf(out, "==> Penguins Lab Web UI attiva su http://%s\n", ln.Addr().String())
	fmt.Fprintf(out, "    Host: %s | Lab: %s | Premi Ctrl+C per terminare\n", srvModel.hostArch, paths.LabDir)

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
		fmt.Fprintf(out, "\n==> Ricevuto segnale %s, arresto server web...\n", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		return <-errCh
	}
}

func (s *Server) handleNotFoundAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, ActionResponse{
		OK:    false,
		Error: "endpoint API non trovato",
	})
}

func (s *Server) handleHost(w http.ResponseWriter, _ *http.Request) {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "penguins-host"
	}

	defaultUser := "artisan"
	if defs, err := config.LoadDefaults(s.paths); err == nil && defs.DefaultSSHUser != "" {
		defaultUser = defs.DefaultSSHUser
	}

	profiles, _ := config.ListProfiles(s.paths)
	if profiles == nil {
		profiles = []string{}
	}

	archNames, err := config.ListArchs(s.paths)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	config.SortArchsByRange(archNames)

	kvmAvail := vm.IsDeviceReadWrite(s.kvmPath)
	archSummaries := make([]HostArchSummary, 0, len(archNames))

	for _, a := range archNames {
		archCfg, err := config.LoadArch(s.paths, a)
		if err != nil {
			continue
		}
		rt, rtOK := vm.ResolveRuntime(s.paths, archCfg)
		useKVM := vm.CanUseKVMOn(archCfg, s.hostArch, s.kvmPath)
		native := archCfg.HostArch != "" && config.NormalizeArch(archCfg.HostArch) == s.hostArch
		minID, maxID := config.ArchVMIDRange(archCfg.Name)

		effMachine, effCPU, accel := effectiveAccelSpec(archCfg, useKVM)

		archSummaries = append(archSummaries, HostArchSummary{
			Name:          archCfg.Name,
			Description:   archCfg.Description,
			QemuBin:       archCfg.QemuBin,
			Machine:       effMachine,
			CPU:           effCPU,
			Accel:         accel,
			NativeHost:    native,
			RuntimeReady:  rtOK,
			RuntimeSource: rt.Source,
			SSHPort:       archCfg.SSHPort,
			SpicePort:     archCfg.VNCPort(),
			VMIDMin:       minID,
			VMIDMax:       maxID,
		})
	}

	writeJSON(w, http.StatusOK, HostResponse{
		Hostname:       hostname,
		HostArch:       s.hostArch,
		GOARCH:         s.goArch,
		KVMDevice:      s.kvmPath,
		KVMAvailable:   kvmAvail,
		CPUs:           runtime.NumCPU(),
		LabDir:         s.paths.LabDir,
		DefaultSSHUser: defaultUser,
		Profiles:       profiles,
		Archs:          archSummaries,
	})
}

type archRuntimeCache struct {
	cfg       config.ArchConfig
	rt        vm.ResolvedRuntime
	rtOK      bool
	useKVM    bool
	running   bool
	pid       int
	state     vm.State
	qmpStatus string
}

func (s *Server) handleListVMs(w http.ResponseWriter, _ *http.Request) {
	instances, err := config.LoadAllVMs(s.paths)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	defaults, _ := config.LoadDefaults(s.paths)
	cache := make(map[string]*archRuntimeCache)

	loadArchCache := func(archName string) (*archRuntimeCache, error) {
		if c, ok := cache[archName]; ok {
			return c, nil
		}
		archCfg, err := config.LoadArch(s.paths, archName)
		if err != nil {
			return nil, err
		}
		rt, rtOK := vm.ResolveRuntime(s.paths, archCfg)
		pid, st, running := vm.GetRunningPID(s.paths, archCfg)
		qmpSt := ""
		if running {
			sock := st.QMPSocket
			if sock == "" {
				sock = filepath.Join(s.paths.RunDir, archCfg.Name+".qmp.sock")
			}
			if qs, qErr := qmp.QueryStatus(sock, 350*time.Millisecond); qErr == nil {
				qmpSt = qs
			}
		}
		c := &archRuntimeCache{
			cfg:       archCfg,
			rt:        rt,
			rtOK:      rtOK,
			useKVM:    vm.CanUseKVMOn(archCfg, s.hostArch, s.kvmPath),
			running:   running,
			pid:       pid,
			state:     st,
			qmpStatus: qmpSt,
		}
		cache[archName] = c
		return c, nil
	}

	items := make([]VMItem, 0, len(instances))
	for _, inst := range instances {
		ac, err := loadArchCache(inst.Arch)
		if err != nil {
			continue
		}
		profCfg, err := config.LoadProfile(s.paths, inst.Profile)
		if err != nil {
			profCfg = defaults
			profCfg.Name = inst.Profile
		}

		effMachine, effCPU, accel := effectiveAccelSpec(ac.cfg, ac.useKVM)
		displayDev := profCfg.DisplayDevice
		if ac.cfg.DisplayDevice != "" {
			displayDev = ac.cfg.DisplayDevice
		}
		if displayDev == "" {
			displayDev = "bochs-display"
		}

		diskPath := filepath.Join(inst.Dir, "disk.qcow2")
		varsPath := filepath.Join(inst.Dir, "vars.fd")
		var diskBytes int64
		hasDisk := false
		if st, err := os.Stat(diskPath); err == nil && !st.IsDir() {
			hasDisk = true
			diskBytes = st.Size()
		}
		hasNVRAM := false
		if st, err := os.Stat(varsPath); err == nil && !st.IsDir() {
			hasNVRAM = true
		}

		isThisRunning := ac.running && (ac.state.Profile == inst.Profile || (ac.state.Profile == "" && ac.state.VMID == inst.VMID))
		status := "stopped"
		pid := 0
		daemon := false
		qmpSt := ""
		iso := ""
		startedAt := ""
		sshPort := ac.cfg.SSHPort
		spicePort := ac.cfg.VNCPort()

		if isThisRunning {
			status = "running"
			pid = ac.pid
			daemon = ac.state.Daemon
			qmpSt = ac.qmpStatus
			iso = ac.state.ISO
			if !ac.state.StartedAt.IsZero() {
				startedAt = ac.state.StartedAt.Format(time.RFC3339)
			}
			if ac.state.SSHPort > 0 {
				sshPort = ac.state.SSHPort
			}
			if ac.state.VNCPort > 0 {
				spicePort = ac.state.VNCPort
			}
		}

		sshUser := profCfg.DefaultSSHUser
		if sshUser == "" {
			sshUser = "artisan"
		}
		sshBind := profCfg.SSHBind
		if sshBind == "" {
			sshBind = "0.0.0.0"
		}
		spiceHost := profCfg.VNCHost
		if spiceHost == "" {
			spiceHost = "127.0.0.1"
		}

		items = append(items, VMItem{
			VMID:          inst.VMID,
			VMIDFormatted: config.FormatVMID(inst.VMID),
			Name:          fmt.Sprintf("%s-%s", inst.Arch, inst.Profile),
			Arch:          inst.Arch,
			Profile:       inst.Profile,
			Status:        status,
			Running:       isThisRunning,
			QMPStatus:     qmpSt,
			PID:           pid,
			Daemon:        daemon,
			Accel:         accel,
			QemuBin:       ac.cfg.QemuBin,
			Machine:       effMachine,
			CPU:           effCPU,
			SMP:           profCfg.SMP,
			RAM:           profCfg.RAM,
			DiskSize:      profCfg.DiskSize,
			HasDisk:       hasDisk,
			DiskBytes:     diskBytes,
			HasNVRAM:      hasNVRAM,
			CDROMBus:      ac.cfg.CDROMBus,
			DisplayDevice: displayDev,
			DisplayRes:    profCfg.DisplayRes,
			SSHBind:       sshBind,
			SSHPort:       sshPort,
			SSHUser:       sshUser,
			SpiceHost:     spiceHost,
			SpicePort:     spicePort,
			ISO:           iso,
			StartedAt:     startedAt,
			RuntimeReady:  ac.rtOK,
			RuntimeSource: ac.rt.Source,
		})
	}

	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleListISOs(w http.ResponseWriter, _ *http.Request) {
	isoDir := filepath.Join(s.paths.LabDir, "iso")
	entries, err := os.ReadDir(isoDir)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusOK, []ISOItem{})
			return
		}
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	isos := make([]ISOItem, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".iso") {
			continue
		}
		fullPath := filepath.Join(isoDir, name)
		st, err := os.Stat(fullPath)
		if err != nil || st.IsDir() {
			continue
		}
		isos = append(isos, ISOItem{
			Name:      name,
			RelPath:   filepath.ToSlash(filepath.Join("iso", name)),
			SizeBytes: st.Size(),
			SizeHuman: formatBytes(st.Size()),
			ModTime:   st.ModTime().Format(time.RFC3339),
			ArchHint:  detectISOArchHint(name),
		})
	}

	sort.Slice(isos, func(i, j int) bool {
		return isos[i].Name < isos[j].Name
	})
	writeJSON(w, http.StatusOK, isos)
}

func (s *Server) handleVMLogsByID(w http.ResponseWriter, r *http.Request) {
	id, isVMID, err := config.ParseVMIDArg(r.PathValue("vmid"))
	if err != nil || !isVMID {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: "vmid non valido (atteso 01-99)"})
		return
	}
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	s.serveArchLogs(w, r, inst.Arch)
}

func (s *Server) handleVMLogsByArchProfile(w http.ResponseWriter, r *http.Request) {
	archCfg, err := config.LoadArch(s.paths, r.PathValue("arch"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	s.serveArchLogs(w, r, archCfg.Name)
}

func (s *Server) serveArchLogs(w http.ResponseWriter, r *http.Request, arch string) {
	lines := 200
	if rawLines := strings.TrimSpace(r.URL.Query().Get("lines")); rawLines != "" {
		if n, err := strconv.Atoi(rawLines); err == nil && n >= 0 && n <= 5000 {
			lines = n
		}
	}

	logPath := vm.LogFilePath(s.paths, arch)
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		writeJSON(w, http.StatusOK, LogsResponse{
			Arch:    arch,
			LogFile: logPath,
			Exists:  false,
			Content: "",
		})
		return
	}

	var buf bytes.Buffer
	if err := vm.TailLogs(s.paths, arch, lines, false, &buf); err != nil {
		writeJSON(w, http.StatusInternalServerError, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, LogsResponse{
		Arch:    arch,
		LogFile: logPath,
		Exists:  true,
		Content: buf.String(),
	})
}

func (s *Server) handleVMActionByID(w http.ResponseWriter, r *http.Request) {
	id, isVMID, err := config.ParseVMIDArg(r.PathValue("vmid"))
	if err != nil || !isVMID {
		writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: "vmid non valido (atteso 01-99)"})
		return
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	s.executeVMAction(w, r, inst.VMID, inst.Arch, inst.Profile, strings.ToLower(strings.TrimSpace(r.PathValue("action"))))
}

func (s *Server) handleVMActionByArchProfile(w http.ResponseWriter, r *http.Request) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	archCfg, err := config.LoadArch(s.paths, r.PathValue("arch"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}
	profCfg, err := config.LoadProfile(s.paths, r.PathValue("profile"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	vmid := 0
	if instances, err := config.LoadAllVMs(s.paths); err == nil {
		for _, inst := range instances {
			if inst.Arch == archCfg.Name && inst.Profile == profCfg.Name {
				vmid = inst.VMID
				break
			}
		}
	}

	s.executeVMAction(w, r, vmid, archCfg.Name, profCfg.Name, strings.ToLower(strings.TrimSpace(r.PathValue("action"))))
}

func (s *Server) executeVMAction(w http.ResponseWriter, r *http.Request, vmid int, arch, profile, action string) {
	var outBuf bytes.Buffer

	switch action {
	case "init":
		var req initRequest
		if err := decodeOptionalJSON(r.Body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
			return
		}
		if vmid != 0 && req.VMID == 0 {
			req.VMID = vmid
		}
		if err := vm.Init(s.paths, vm.InitOptions{
			Arch:       arch,
			Profile:    profile,
			CustomSize: strings.TrimSpace(req.Size),
			VMID:       req.VMID,
		}, &outBuf); err != nil {
			writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error(), Output: outBuf.String()})
			return
		}
		if instances, err := config.LoadAllVMs(s.paths); err == nil {
			for _, inst := range instances {
				if inst.Arch == arch && inst.Profile == profile {
					vmid = inst.VMID
					break
				}
			}
		}

	case "start":
		var req startRequest
		if err := decodeOptionalJSON(r.Body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
			return
		}
		if req.AutoInit {
			if err := vm.Init(s.paths, vm.InitOptions{
				Arch:    arch,
				Profile: profile,
				VMID:    vmid,
			}, &outBuf); err != nil {
				writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error(), Output: outBuf.String()})
				return
			}
		}
		startOpts := vm.StartOptions{
			Arch:        arch,
			Profile:     profile,
			VMID:        vmid,
			ISOArg:      strings.TrimSpace(req.ISO),
			CallerPWD:   s.paths.LabDir,
			Daemon:      true,
			RAMOverride: strings.TrimSpace(req.RAM),
			SMPOverride: req.SMP,
		}
		if err := vm.Start(s.paths, startOpts, &outBuf, &outBuf); err != nil {
			writeJSON(w, http.StatusConflict, ActionResponse{OK: false, Error: err.Error(), Output: outBuf.String()})
			return
		}
		if vmid == 0 {
			if instances, err := config.LoadAllVMs(s.paths); err == nil {
				for _, inst := range instances {
					if inst.Arch == arch && inst.Profile == profile {
						vmid = inst.VMID
						break
					}
				}
			}
		}

	case "stop":
		var req stopRequest
		if err := decodeOptionalJSON(r.Body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, ActionResponse{OK: false, Error: err.Error()})
			return
		}
		stopOpts := vm.StopOptions{
			Force:   req.Force,
			Timeout: time.Duration(req.TimeoutSeconds) * time.Second,
		}
		var err error
		if vmid > 0 {
			err = vm.StopByVMID(s.paths, vmid, stopOpts, &outBuf)
		} else {
			err = s.stopByArchAndProfile(arch, profile, stopOpts, &outBuf)
		}
		if err != nil {
			writeJSON(w, http.StatusConflict, ActionResponse{OK: false, Error: err.Error(), Output: outBuf.String()})
			return
		}

	case "reboot":
		var err error
		if vmid > 0 {
			err = vm.RebootByVMID(s.paths, vmid, &outBuf)
		} else {
			err = s.rebootByArchAndProfile(arch, profile, &outBuf)
		}
		if err != nil {
			writeJSON(w, http.StatusConflict, ActionResponse{OK: false, Error: err.Error(), Output: outBuf.String()})
			return
		}

	default:
		writeJSON(w, http.StatusBadRequest, ActionResponse{
			OK:    false,
			Error: fmt.Sprintf("azione sconosciuta '%s' (supportate: start, stop, reboot, init)", action),
		})
		return
	}

	writeJSON(w, http.StatusOK, ActionResponse{
		OK:      true,
		VMID:    vmid,
		Arch:    arch,
		Profile: profile,
		Action:  action,
		Output:  strings.TrimSpace(outBuf.String()),
	})
}

func (s *Server) stopByArchAndProfile(arch, profile string, opts vm.StopOptions, out io.Writer) error {
	archCfg, err := config.LoadArch(s.paths, arch)
	if err != nil {
		return err
	}
	if pid, st, running := vm.GetRunningPID(s.paths, archCfg); running && st.Profile != "" && st.Profile != profile {
		return fmt.Errorf("la VM '%s/%s' non è in esecuzione (sull'architettura '%s' è attiva '%s/%s', PID %d)",
			arch, profile, arch, arch, st.Profile, pid)
	}
	return vm.StopOne(s.paths, arch, opts, out)
}

func (s *Server) rebootByArchAndProfile(arch, profile string, out io.Writer) error {
	archCfg, err := config.LoadArch(s.paths, arch)
	if err != nil {
		return err
	}
	if pid, st, running := vm.GetRunningPID(s.paths, archCfg); running && st.Profile != "" && st.Profile != profile {
		return fmt.Errorf("la VM '%s/%s' non è in esecuzione (sull'architettura '%s' è attiva '%s/%s', PID %d)",
			arch, profile, arch, arch, st.Profile, pid)
	}
	return vm.RebootOne(s.paths, arch, out)
}

func effectiveAccelSpec(archCfg config.ArchConfig, useKVM bool) (machine, cpu, accel string) {
	machine = archCfg.Machine
	cpu = archCfg.CPU
	accel = "tcg"
	if useKVM {
		accel = "kvm"
		if archCfg.KVMMachine != "" {
			machine = archCfg.KVMMachine
		}
		if archCfg.KVMCPU != "" {
			cpu = archCfg.KVMCPU
		} else {
			cpu = "host"
		}
	}
	return machine, cpu, accel
}

func detectISOArchHint(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "amd64") || strings.Contains(n, "x86_64") || strings.Contains(n, "x86-64"):
		return "amd64"
	case strings.Contains(n, "arm64") || strings.Contains(n, "aarch64"):
		return "arm64"
	case strings.Contains(n, "loong64") || strings.Contains(n, "loongarch64") || strings.Contains(n, "loongarch"):
		return "loong64"
	case strings.Contains(n, "riscv64") || strings.Contains(n, "riscv"):
		return "riscv64"
	default:
		return ""
	}
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func decodeOptionalJSON(body io.ReadCloser, dst any) error {
	if body == nil {
		return nil
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return fmt.Errorf("lettura body JSON: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("JSON non valido: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}
