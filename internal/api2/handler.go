package api2

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/tasks"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

// ServiceOptions configures the `/api2/` service hosted inside `labdaemon`.
type ServiceOptions struct {
	Paths       config.Paths
	Keys        auth.KeyRing
	Tasks       *tasks.Manager
	AppVersion  string
	NodeName    string
	HostArch    string
	KVMPath     string
	ProxyGroup  string
	PAM         auth.PAMOptions
	DiskCreator func(diskPath, size string, out io.Writer) error
	// PeerResolver is optional; when nil, Service reads `<LabDir>/nodes.json`.
	PeerResolver func() []PeerNode
}

// Service implements all `/api2/json/...` and `/api2/spiceconfig/...` endpoints executed by `labdaemon`.
type Service struct {
	paths        config.Paths
	keys         auth.KeyRing
	tasks        *tasks.Manager
	appVersion   string
	nodeName     string
	hostArch     string
	goArch       string
	kvmPath      string
	proxyGroup   string
	pamOpts      auth.PAMOptions
	diskCreator  func(diskPath, size string, out io.Writer) error
	peerResolver func() []PeerNode

	opMu sync.Mutex
	mux  *http.ServeMux
}

// NewService constructs a ready `/api2/` HTTP handler for `labdaemon`.
func NewService(opts ServiceOptions) (*Service, error) {
	rawArch := strings.TrimSpace(opts.HostArch)
	if rawArch == "" {
		rawArch = runtime.GOARCH
	}
	kvmPath := strings.TrimSpace(opts.KVMPath)
	if kvmPath == "" {
		kvmPath = vm.DefaultKVMDevice
	}
	appVer := strings.TrimSpace(opts.AppVersion)
	if appVer == "" {
		appVer = "devel"
	}

	node := strings.TrimSpace(opts.NodeName)
	if node == "" && opts.Tasks != nil {
		node = opts.Tasks.Node()
	}
	if node == "" {
		if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
			node = strings.TrimSpace(hn)
			if dot := strings.IndexByte(node, '.'); dot > 0 {
				node = node[:dot]
			}
		}
		if node == "" {
			node = "localhost"
		}
	}

	taskMgr := opts.Tasks
	if taskMgr == nil {
		var err error
		taskMgr, err = tasks.NewManager(tasks.Options{
			TasksDir:   opts.Paths.TasksDirPath(),
			Node:       node,
			ProxyGroup: opts.ProxyGroup,
		})
		if err != nil {
			return nil, err
		}
	}

	s := &Service{
		paths:        opts.Paths,
		keys:         opts.Keys,
		tasks:        taskMgr,
		appVersion:   appVer,
		nodeName:     node,
		hostArch:     config.NormalizeArch(rawArch),
		goArch:       rawArch,
		kvmPath:      kvmPath,
		proxyGroup:   opts.ProxyGroup,
		pamOpts:      opts.PAM,
		diskCreator:  opts.DiskCreator,
		peerResolver: opts.PeerResolver,
		mux:          http.NewServeMux(),
	}
	s.registerRoutes()
	return s, nil
}

// NodeName returns the canonical local node name (e.g. "fabrica").
func (s *Service) NodeName() string {
	return s.nodeName
}

// Tasks returns the underlying UPID task manager.
func (s *Service) Tasks() *tasks.Manager {
	return s.tasks
}

// ServeHTTP dispatches `/api2/` requests after authenticating non-public routes.
// Inside `labdaemon` (`trusted_env`), CSRF checks are skipped (`requireCSRF = false`, matching `pvedaemon`),
// while either a valid `SO_PEERCRED` root context, Ed25519 ticket, or `PVEAPIToken` is mandatory.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isPublicEndpoint(r.Method, r.URL.Path) {
		s.mux.ServeHTTP(w, r)
		return
	}

	// If ConnContext already verified root SO_PEERCRED on labdaemon.sock AND caller didn't override credentials,
	// use the peercred Principal directly; otherwise verify Ticket or PVEAPIToken.
	p, hasPeer := auth.PrincipalFromContext(r.Context())
	ticket, _, apiTok := auth.ExtractCredentials(r)
	if !hasPeer || ticket != "" || apiTok != "" {
		authed, err := auth.AuthenticateRequest(s.paths, s.keys, r, false)
		if err != nil {
			WriteError(w, http.StatusUnauthorized, "authentication failure", nil)
			return
		}
		p = authed
		r = r.WithContext(auth.WithPrincipal(r.Context(), p))
	}

	if isTicketOnlyEndpoint(r.Method, r.URL.Path) && p.Method == auth.MethodAPIToken {
		WriteError(w, http.StatusForbidden, "URI not available with API token, need proper ticket", nil)
		return
	}

	s.mux.ServeHTTP(w, r)
}

func isPublicEndpoint(method, path string) bool {
	switch {
	case method == http.MethodGet && path == "/api2/json/access/domains":
		return true
	case (method == http.MethodGet || method == http.MethodPost) && path == "/api2/json/access/ticket":
		return true
	case method == http.MethodGet && (path == "/api2/json/i18n" || strings.HasPrefix(path, "/api2/json/i18n/")):
		return true
	default:
		return false
	}
}

func isTicketOnlyEndpoint(method, path string) bool {
	if method == http.MethodPost && path == "/api2/json/access/ticket" {
		return true
	}
	if method == http.MethodPost && strings.HasPrefix(path, "/api2/json/access/users/") && strings.Contains(path, "/token/") {
		return true
	}
	return false
}

func (s *Service) registerRoutes() {
	// Version & i18n
	s.mux.HandleFunc("GET /api2/json/version", s.handleVersion)
	s.mux.HandleFunc("GET /api2/json/i18n/{lang}", s.handleI18n)
	s.mux.HandleFunc("GET /api2/json/i18n", s.handleI18n)

	// Access / Auth / Users / Tokens
	s.mux.HandleFunc("GET /api2/json/access/domains", s.handleAccessDomains)
	s.mux.HandleFunc("GET /api2/json/access/ticket", s.handleGetTicketDummy)
	s.mux.HandleFunc("POST /api2/json/access/ticket", s.handleCreateTicket)
	s.mux.HandleFunc("GET /api2/json/access/users", s.handleListUsers)
	s.mux.HandleFunc("POST /api2/json/access/users", s.handleCreateUser)
	s.mux.HandleFunc("DELETE /api2/json/access/users/{userid}", s.handleDeleteUser)
	s.mux.HandleFunc("GET /api2/json/access/users/{userid}/token", s.handleListUserTokens)
	s.mux.HandleFunc("POST /api2/json/access/users/{userid}/token/{tokenid}", s.handleCreateUserToken)
	s.mux.HandleFunc("DELETE /api2/json/access/users/{userid}/token/{tokenid}", s.handleDeleteUserToken)

	// Nodes
	s.mux.HandleFunc("GET /api2/json/nodes", s.handleListNodes)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/status", s.handleNodeStatus)

	// QEMU VMs (01-99)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/qemu", s.handleListVMs)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu", s.handleCreateVM)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/qemu/{vmid}/status/current", s.handleVMCurrentStatus)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/qemu/{vmid}/config", s.handleGetVMConfig)
	s.mux.HandleFunc("PUT /api2/json/nodes/{node}/qemu/{vmid}/config", s.handleUpdateVMConfigSync)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu/{vmid}/config", s.handleUpdateVMConfigAsync)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu/{vmid}/status/start", s.handleStartVM)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu/{vmid}/status/stop", s.handleStopVM)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu/{vmid}/status/shutdown", s.handleShutdownVM)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu/{vmid}/status/reboot", s.handleRebootVM)
	s.mux.HandleFunc("DELETE /api2/json/nodes/{node}/qemu/{vmid}", s.handleDestroyVM)
	s.mux.HandleFunc("POST /api2/json/nodes/{node}/qemu/{vmid}/spiceproxy", s.handleSpiceProxyJSON)
	s.mux.HandleFunc("GET /api2/spiceconfig/nodes/{node}/qemu/{vmid}/spiceproxy", s.handleSpiceConfigVV)
	s.mux.HandleFunc("POST /api2/spiceconfig/nodes/{node}/qemu/{vmid}/spiceproxy", s.handleSpiceConfigVV)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/qemu/{vmid}/serial-log", s.handleVMSerialLog)

	// Storage (ISO & VM disks)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/storage", s.handleListStorage)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/storage/{storage}/content", s.handleStorageContent)

	// Tasks & UPIDs
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/tasks", s.handleListTasks)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/tasks/{upid}/status", s.handleTaskStatus)
	s.mux.HandleFunc("GET /api2/json/nodes/{node}/tasks/{upid}/log", s.handleTaskLog)
	s.mux.HandleFunc("DELETE /api2/json/nodes/{node}/tasks/{upid}", s.handleCancelTask)

	s.mux.HandleFunc("/api2/", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusNotImplemented, fmt.Sprintf("Method '%s %s' not implemented", r.Method, r.URL.Path), nil)
	})
}

func (s *Service) callerAuthID(r *http.Request) string {
	if p, ok := auth.PrincipalFromContext(r.Context()); ok && strings.TrimSpace(p.AuthID) != "" {
		return p.AuthID
	}
	return "root@pam"
}

func (s *Service) validateLocalNode(w http.ResponseWriter, r *http.Request) bool {
	node := strings.TrimSpace(r.PathValue("node"))
	if node == "" || strings.EqualFold(node, "localhost") || strings.EqualFold(node, s.nodeName) {
		return true
	}
	WriteError(w, http.StatusNotFound, fmt.Sprintf("node %q is not local to %q", node, s.nodeName), nil)
	return false
}

func (s *Service) parseVMIDParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, isVMID, err := config.ParseVMIDArg(r.PathValue("vmid"))
	if err != nil || !isVMID {
		msg := "invalid vmid (expected 01–99)"
		if err != nil {
			msg = err.Error()
		}
		WriteError(w, http.StatusBadRequest, msg, map[string]string{"vmid": msg})
		return 0, false
	}
	return id, true
}

func (s *Service) handleVersion(w http.ResponseWriter, _ *http.Request) {
	WriteData(w, http.StatusOK, VersionInfo{
		Version: s.appVersion,
		Release: "penguins-lab",
		RepoID:  s.appVersion,
	})
}

func (s *Service) handleI18n(w http.ResponseWriter, r *http.Request) {
	lang := r.PathValue("lang")
	WriteData(w, http.StatusOK, i18n.Catalog(lang))
}

func (s *Service) handleAccessDomains(w http.ResponseWriter, _ *http.Request) {
	WriteData(w, http.StatusOK, auth.SupportedDomains())
}

func (s *Service) handleGetTicketDummy(w http.ResponseWriter, _ *http.Request) {
	WriteData(w, http.StatusOK, nil)
}

func (s *Service) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	var req TicketRequest
	if err := DecodeParams(r, &req, false); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	// Match PVE::API2::AccessControl::create_ticket_do: allow ticket renewal when password holds a valid ticket
	// for the same user (or root@pam).
	var authedUID string
	if ticketUID, _, tErr := s.keys.VerifyTicket(req.Password); tErr == nil {
		normReqUID, _, _, nErr := auth.NormalizeUserID(req.Username, req.Realm)
		if nErr == nil && (ticketUID == normReqUID || ticketUID == "root@pam") {
			authedUID = normReqUID
		}
	}

	if authedUID == "" {
		uid, err := auth.AuthenticateUser(s.paths, req.Username, req.Realm, req.Password, s.pamOpts)
		if err != nil {
			WriteError(w, http.StatusUnauthorized, "authentication failure", nil)
			return
		}
		authedUID = uid
	}

	ticket, err := s.keys.AssembleTicket(authedUID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	csrf, err := s.keys.AssembleCSRFToken(authedUID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}

	WriteData(w, http.StatusOK, TicketResponse{
		Username:            authedUID,
		Ticket:              ticket,
		CSRFPreventionToken: csrf,
	})
}

func (s *Service) handleListUsers(w http.ResponseWriter, _ *http.Request) {
	users, err := auth.ListLabUsers(s.paths)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, users)
}

func (s *Service) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest
	if err := DecodeParams(r, &req, false); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	enabled := true
	if req.Enable != nil {
		enabled = *req.Enable
	}
	info, err := auth.UpsertLabUser(s.paths, req.UserID, req.Password, req.Comment, enabled)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, info)
}

func (s *Service) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("userid")
	if err := auth.DeleteLabUser(s.paths, uid); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, nil)
}

func (s *Service) handleListUserTokens(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("userid")
	list, err := auth.ListAPITokens(s.paths, uid)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, list)
}

func (s *Service) handleCreateUserToken(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("userid")
	tid := r.PathValue("tokenid")
	var req CreateTokenRequest
	if err := DecodeParams(r, &req, true); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	created, err := auth.CreateAPIToken(s.paths, uid, tid, req.Comment, req.Expire, s.proxyGroup)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, created)
}

func (s *Service) handleDeleteUserToken(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("userid")
	tid := r.PathValue("tokenid")
	if err := auth.DeleteAPIToken(s.paths, uid+"!"+tid, s.proxyGroup); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, nil)
}

func (s *Service) loadPeers() []PeerNode {
	if s.peerResolver != nil {
		return s.peerResolver()
	}
	raw, err := os.ReadFile(s.paths.PeersConfigPath())
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var peers []PeerNode
	if err := json.Unmarshal(raw, &peers); err == nil {
		return peers
	}
	var wrapped struct {
		Nodes []PeerNode `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil {
		return wrapped.Nodes
	}
	return nil
}

func (s *Service) handleListNodes(w http.ResponseWriter, _ *http.Request) {
	numCPU := runtime.NumCPU()
	upSec, cpuRatio, usedMem, maxMem := inspectHostMetrics(numCPU)

	nodes := []NodeSummary{
		{
			Node:   s.nodeName,
			Status: "online",
			Local:  true,
			CPU:    cpuRatio,
			MaxCPU: numCPU,
			Mem:    usedMem,
			MaxMem: maxMem,
			Uptime: upSec,
		},
	}
	for _, peer := range s.loadPeers() {
		pName := strings.TrimSpace(peer.Node)
		if pName == "" || strings.EqualFold(pName, s.nodeName) {
			continue
		}
		nodes = append(nodes, NodeSummary{
			Node:    pName,
			Status:  "unknown",
			Local:   false,
			Address: peer.Address,
		})
	}
	WriteData(w, http.StatusOK, nodes)
}

func (s *Service) handleNodeStatus(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}

	archNames, err := config.ListArchs(s.paths)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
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
	upSec, cpuRatio, usedMem, maxMem := inspectHostMetrics(numCPU)

	WriteData(w, http.StatusOK, NodeStatus{
		Node:           s.nodeName,
		Hostname:       s.nodeName,
		Status:         "online",
		HostArch:       s.hostArch,
		GOARCH:         s.goArch,
		CPUs:           numCPU,
		CPU:            cpuRatio,
		Mem:            usedMem,
		MaxMem:         maxMem,
		Uptime:         upSec,
		KVMDevice:      s.kvmPath,
		KVMAvailable:   kvmAvail,
		LabDir:         s.paths.LabDir,
		DefaultSSHUser: config.DefaultSSHUser,
		PVEVersion:     "penguins-lab/" + s.appVersion,
		Archs:          archInfos,
	})
}

func (s *Service) handleListVMs(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	items, err := vm.List(s.paths, vm.ListOptions{
		HostArch: s.hostArch,
		KVMPath:  s.kvmPath,
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	if items == nil {
		items = []vm.VMStatus{}
	}
	WriteData(w, http.StatusOK, items)
}

func (s *Service) handleCreateVM(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	var req CreateVMRequest
	if err := DecodeParams(r, &req, false); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	reqArch := strings.TrimSpace(req.Arch)
	if reqArch == "" && req.VMID > 0 {
		reqArch = config.InferArchFromVMID(req.VMID)
	}
	reqName := strings.TrimSpace(req.Name)
	if reqName == "" {
		reqName = strings.TrimSpace(req.Profile)
	}
	reqRAM := strings.TrimSpace(req.RAM)
	if reqRAM == "" && req.Memory > 0 {
		reqRAM = config.FormatMemoryHuman(req.Memory)
	}
	reqSMP := req.SMP
	if reqSMP <= 0 && req.Cores > 0 {
		reqSMP = req.Cores
	}
	reqISO := strings.TrimSpace(req.ISO)
	if reqISO == "" && strings.TrimSpace(req.IDE2) != "" {
		reqISO = stripMediaSuffix(req.IDE2)
	}
	startAfter := req.StartAfterCreate || req.Start

	// Pre-validate VMID allocation synchronously under opMu so invalid arch/VMID/duplicate name returns 400 immediately.
	s.opMu.Lock()
	chosenVMID, allocErr := config.AllocateVMID(s.paths, reqArch, reqName, req.VMID)
	s.opMu.Unlock()
	if allocErr != nil {
		WriteError(w, http.StatusBadRequest, allocErr.Error(), nil)
		return
	}

	caller := s.callerAuthID(r)
	vmidStr := config.FormatVMID(chosenVMID)

	upid, _, err := s.tasks.Spawn("qmcreate", vmidStr, caller, func(_ context.Context, logW io.Writer) error {
		s.opMu.Lock()
		defer s.opMu.Unlock()

		inst, createErr := vm.Create(s.paths, vm.CreateOptions{
			Arch:        reqArch,
			Profile:     reqName,
			VMID:        chosenVMID,
			DiskSize:    strings.TrimSpace(req.DiskSize),
			RAM:         reqRAM,
			SMP:         reqSMP,
			ISO:         reqISO,
			CallerPWD:   s.paths.LabDir,
			DiskCreator: s.diskCreator,
		}, logW)
		if createErr != nil {
			return createErr
		}
		if startAfter {
			return vm.Start(s.paths, vm.StartOptions{
				Instance:  inst,
				ISOArg:    reqISO,
				CallerPWD: s.paths.LabDir,
				HostArch:  s.hostArch,
				KVMPath:   s.kvmPath,
			}, logW, logW)
		}
		return nil
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, upid)
}

func (s *Service) handleVMCurrentStatus(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	list, err := vm.List(s.paths, vm.ListOptions{HostArch: s.hostArch, KVMPath: s.kvmPath})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	for i := range list {
		if list[i].VMID == id {
			WriteData(w, http.StatusOK, list[i])
			return
		}
	}
	WriteError(w, http.StatusNotFound, fmt.Sprintf("no VM found with vmid %s", config.FormatVMID(id)), nil)
}

func (s *Service) handleGetVMConfig(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	cfg := inst.VMConfig
	config.ApplyVMDefaults(&cfg)
	raw, err := config.FormatPVEConf(cfg)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}

	ide2 := "none,media=cdrom"
	if strings.TrimSpace(cfg.ISO) != "" {
		ide2 = strings.TrimSpace(cfg.ISO) + ",media=cdrom"
	}
	diskVol := strings.TrimSpace(cfg.DiskVol)
	if diskVol == "" {
		diskVol = fmt.Sprintf("vms/%d/disk.qcow2", id)
	}
	scsi0 := fmt.Sprintf("%s,format=qcow2,size=%s", diskVol, cfg.DiskSize)

	WriteData(w, http.StatusOK, VMConfigResponse{
		VMID:    id,
		Arch:    cfg.Arch,
		Name:    cfg.Profile,
		Bios:    cfg.Bios,
		Boot:    cfg.Boot,
		Cores:   cfg.Cores,
		Sockets: cfg.Sockets,
		CPU:     cfg.CPU,
		Memory:  cfg.MemoryMB,
		RAM:     cfg.RAM,
		IDE2:    ide2,
		SCSI0:   scsi0,
		SCSIHW:  cfg.SCSIHW,
		Net0:    fmt.Sprintf("%s,hostfwd=%s:%d-:22", cfg.Net0, cfg.SSHBind, cfg.SSHPort),
		OSType:  cfg.OSType,
		VGA:     cfg.VGA,
		SSHPort: cfg.SSHPort,
		Raw:     raw,
	})
}

func (s *Service) buildVMUpdateOptions(req UpdateVMConfigRequest) (vm.UpdateOptions, error) {
	var opts vm.UpdateOptions

	namePtr := req.Name
	if namePtr == nil && req.Profile != nil {
		namePtr = req.Profile
	}
	isoPtr := req.ISO
	if isoPtr == nil && req.IDE2 != nil {
		cleaned := stripMediaSuffix(*req.IDE2)
		isoPtr = &cleaned
	}

	if strings.TrimSpace(req.Delete) != "" {
		for _, field := range strings.FieldsFunc(req.Delete, func(r rune) bool { return r == ',' || r == ' ' }) {
			switch strings.ToLower(strings.TrimSpace(field)) {
			case "name":
				empty := ""
				namePtr = &empty
			case "ide2", "cdrom", "iso":
				empty := ""
				isoPtr = &empty
			default:
				return vm.UpdateOptions{}, fmt.Errorf("unsupported delete option %q (supported: name, ide2)", field)
			}
		}
	}

	smpPtr := req.SMP
	if smpPtr == nil && req.Cores != nil {
		smpPtr = req.Cores
	}
	ramPtr := req.RAM
	if ramPtr == nil && req.Memory != nil && *req.Memory > 0 {
		formatted := config.FormatMemoryHuman(*req.Memory)
		ramPtr = &formatted
	}
	diskPtr := req.DiskSize
	if diskPtr == nil && req.Size != nil {
		diskPtr = req.Size
	}

	opts.Name = namePtr
	opts.SMP = smpPtr
	opts.RAM = ramPtr
	opts.DiskSize = diskPtr
	opts.ISO = isoPtr
	opts.SSHPort = req.SSHPort
	opts.Boot = req.Boot
	return opts, nil
}

func (s *Service) applyVMConfigUpdate(id int, updOpts vm.UpdateOptions, logW io.Writer) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		return err
	}
	updated, err := vm.UpdateHardware(s.paths, inst, updOpts, s.paths.LabDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(logW, "VM %s (%s) configuration updated.\n", config.FormatVMID(updated.VMID), updated.Profile)
	return nil
}

func (s *Service) handleUpdateVMConfigSync(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	var req UpdateVMConfigRequest
	if err := DecodeParams(r, &req, false); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if _, err := config.ResolveVMID(s.paths, id); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	updOpts, err := s.buildVMUpdateOptions(req)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	caller := s.callerAuthID(r)
	_, runErr := s.tasks.RunSync("qmconfig", config.FormatVMID(id), caller, func(_ context.Context, logW io.Writer) error {
		return s.applyVMConfigUpdate(id, updOpts, logW)
	})
	if runErr != nil {
		code := http.StatusBadRequest
		if strings.Contains(runErr.Error(), "is running") || strings.Contains(runErr.Error(), "QMP") {
			code = http.StatusConflict
		}
		WriteError(w, code, runErr.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, nil)
}

func (s *Service) handleUpdateVMConfigAsync(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	var req UpdateVMConfigRequest
	if err := DecodeParams(r, &req, false); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if _, err := config.ResolveVMID(s.paths, id); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	updOpts, err := s.buildVMUpdateOptions(req)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	caller := s.callerAuthID(r)
	upid, _, spawnErr := s.tasks.Spawn("qmconfig", config.FormatVMID(id), caller, func(_ context.Context, logW io.Writer) error {
		return s.applyVMConfigUpdate(id, updOpts, logW)
	})
	if spawnErr != nil {
		WriteError(w, http.StatusInternalServerError, spawnErr.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, upid)
}

func (s *Service) handleStartVM(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	var req StartVMRequest
	if err := DecodeParams(r, &req, true); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if _, err := config.ResolveVMID(s.paths, id); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}

	caller := s.callerAuthID(r)
	upid, _, err := s.tasks.Spawn("qmstart", config.FormatVMID(id), caller, func(_ context.Context, logW io.Writer) error {
		s.opMu.Lock()
		defer s.opMu.Unlock()

		inst, resErr := config.ResolveVMID(s.paths, id)
		if resErr != nil {
			return resErr
		}
		isoArg := ""
		if req.ISO != nil {
			updated, setErr := vm.SetISO(s.paths, inst, *req.ISO, s.paths.LabDir)
			if setErr != nil {
				return setErr
			}
			inst = updated
			isoArg = inst.ISO
		}
		return vm.Start(s.paths, vm.StartOptions{
			Instance:    inst,
			ISOArg:      isoArg,
			CallerPWD:   s.paths.LabDir,
			RAMOverride: strings.TrimSpace(req.RAM),
			SMPOverride: req.SMP,
			HostArch:    s.hostArch,
			KVMPath:     s.kvmPath,
		}, logW, logW)
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, upid)
}

func (s *Service) handleStopVM(w http.ResponseWriter, r *http.Request) {
	s.runStopOrShutdown(w, r, true)
}

func (s *Service) handleShutdownVM(w http.ResponseWriter, r *http.Request) {
	s.runStopOrShutdown(w, r, false)
}

func (s *Service) runStopOrShutdown(w http.ResponseWriter, r *http.Request, defaultForce bool) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	var req StopVMRequest
	if err := DecodeParams(r, &req, true); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if _, err := config.ResolveVMID(s.paths, id); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}

	force := defaultForce
	if req.Force != nil {
		force = *req.Force
	} else if req.ForceStop != nil {
		force = *req.ForceStop
	}
	taskType := "qmshutdown"
	if force {
		taskType = "qmstop"
	}
	timeout := time.Duration(req.TimeoutSeconds) * time.Second

	caller := s.callerAuthID(r)
	upid, _, err := s.tasks.Spawn(taskType, config.FormatVMID(id), caller, func(_ context.Context, logW io.Writer) error {
		s.opMu.Lock()
		defer s.opMu.Unlock()

		inst, resErr := config.ResolveVMID(s.paths, id)
		if resErr != nil {
			return resErr
		}
		return vm.Stop(s.paths, inst, vm.StopOptions{
			Force:   force,
			Timeout: timeout,
		}, logW)
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, upid)
}

func (s *Service) handleRebootVM(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	if _, err := config.ResolveVMID(s.paths, id); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}

	caller := s.callerAuthID(r)
	upid, _, err := s.tasks.Spawn("qmreboot", config.FormatVMID(id), caller, func(_ context.Context, logW io.Writer) error {
		s.opMu.Lock()
		defer s.opMu.Unlock()

		inst, resErr := config.ResolveVMID(s.paths, id)
		if resErr != nil {
			return resErr
		}
		return vm.Reboot(s.paths, inst, logW)
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, upid)
}

func (s *Service) handleDestroyVM(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	if _, err := config.ResolveVMID(s.paths, id); err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	q := r.URL.Query()
	forceStop := q.Get("force") == "1" || q.Get("force") == "true" || q.Get("purge") == "1" || q.Get("purge") == "true"

	caller := s.callerAuthID(r)
	upid, _, err := s.tasks.Spawn("qmdestroy", config.FormatVMID(id), caller, func(_ context.Context, logW io.Writer) error {
		s.opMu.Lock()
		defer s.opMu.Unlock()

		inst, resErr := config.ResolveVMID(s.paths, id)
		if resErr != nil {
			return resErr
		}
		if forceStop {
			_ = vm.Stop(s.paths, inst, vm.StopOptions{Force: true, Timeout: 3 * time.Second}, logW)
		}
		return vm.Destroy(s.paths, inst, logW)
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, upid)
}

func (s *Service) resolveRunningSpice(w http.ResponseWriter, r *http.Request) (config.VMInstance, string, int, string, bool) {
	if !s.validateLocalNode(w, r) {
		return config.VMInstance{}, "", 0, "", false
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return config.VMInstance{}, "", 0, "", false
	}
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
		return config.VMInstance{}, "", 0, "", false
	}
	config.ApplyVMDefaults(&inst.VMConfig)

	archCfg, err := config.LoadArch(s.paths, inst.Arch)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return config.VMInstance{}, "", 0, "", false
	}
	_, st, running := vm.GetRunningState(s.paths, inst, archCfg)
	if !running {
		WriteError(w, http.StatusConflict, fmt.Sprintf("VM %s (%s/%s) is not running", config.FormatVMID(inst.VMID), inst.Arch, inst.Profile), nil)
		return config.VMInstance{}, "", 0, "", false
	}

	spiceHost := resolveSpiceHost(inst.SpiceHost, r.Host)
	spicePort := inst.SpicePort
	if st.SpicePort > 0 {
		spicePort = st.SpicePort
	}
	vvBody := vm.FormatVirtViewerVV(inst, spiceHost, spicePort)
	return inst, spiceHost, spicePort, vvBody, true
}

func (s *Service) handleSpiceProxyJSON(w http.ResponseWriter, r *http.Request) {
	inst, spiceHost, spicePort, vvBody, ok := s.resolveRunningSpice(w, r)
	if !ok {
		return
	}
	WriteData(w, http.StatusOK, SpiceProxyResponse{
		Type:           "spice",
		Host:           spiceHost,
		Port:           spicePort,
		Title:          fmt.Sprintf("VM %s - %s", config.FormatVMID(inst.VMID), inst.Profile),
		DeleteThisFile: 1,
		VV:             vvBody,
	})
}

func (s *Service) handleSpiceConfigVV(w http.ResponseWriter, r *http.Request) {
	inst, _, _, vvBody, ok := s.resolveRunningSpice(w, r)
	if !ok {
		return
	}
	WriteSpiceVV(w, config.FormatVMID(inst.VMID), vvBody)
}

func (s *Service) handleVMSerialLog(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	id, ok := s.parseVMIDParam(w, r)
	if !ok {
		return
	}
	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		WriteError(w, http.StatusNotFound, err.Error(), nil)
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
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, SerialLogResponse{
		VMID:    inst.VMID,
		Arch:    inst.Arch,
		Profile: inst.Profile,
		LogFile: logFile,
		Exists:  exists,
		Content: content,
	})
}

func (s *Service) handleListStorage(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	WriteData(w, http.StatusOK, []StorageSummary{
		{
			Storage: "local-iso",
			Type:    "dir",
			Content: "iso",
			Path:    s.paths.ISODir,
			Active:  1,
			Enabled: 1,
		},
		{
			Storage: "local-vms",
			Type:    "dir",
			Content: "images",
			Path:    s.paths.VMsDir,
			Active:  1,
			Enabled: 1,
		},
	})
}

func (s *Service) handleStorageContent(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	storeID := strings.TrimSpace(r.PathValue("storage"))
	switch storeID {
	case "local-iso", "local", "iso":
		isos, err := vm.ListISOs(s.paths)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, err.Error(), nil)
			return
		}
		items := make([]StorageContentItem, 0, len(isos))
		for _, iso := range isos {
			var ctime int64
			if st, statErr := os.Stat(filepath.Join(s.paths.ISODir, iso.Name)); statErr == nil {
				ctime = st.ModTime().Unix()
			}
			items = append(items, StorageContentItem{
				VolID:     storeID + ":" + iso.RelPath,
				Content:   "iso",
				Format:    "iso",
				Size:      iso.SizeBytes,
				SizeBytes: iso.SizeBytes,
				SizeHuman: iso.SizeHuman,
				CTime:     ctime,
				ModTime:   iso.ModTime,
				Name:      iso.Name,
				RelPath:   iso.RelPath,
				ArchHint:  iso.ArchHint,
			})
		}
		WriteData(w, http.StatusOK, items)
	default:
		WriteError(w, http.StatusNotFound, fmt.Sprintf("storage %q not found", storeID), nil)
	}
}

func (s *Service) handleListTasks(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	q := r.URL.Query()
	start, _ := strconv.Atoi(q.Get("start"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	errorsOnly := q.Get("errors") == "1" || q.Get("errors") == "true"

	list, total, err := s.tasks.List(tasks.ListFilter{
		Start:      start,
		Limit:      limit,
		VMID:       q.Get("vmid"),
		TypeFilter: q.Get("typefilter"),
		UserFilter: q.Get("userfilter"),
		ErrorsOnly: errorsOnly,
		Source:     q.Get("source"),
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	if list == nil {
		list = []tasks.Summary{}
	}
	WriteDataWithTotal(w, http.StatusOK, list, total)
}

func (s *Service) handleTaskStatus(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	upid := r.PathValue("upid")
	st, err := s.tasks.GetStatus(upid)
	if err != nil {
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "no such task") {
			code = http.StatusNotFound
		}
		WriteError(w, code, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, st)
}

func (s *Service) handleTaskLog(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	upid := r.PathValue("upid")
	q := r.URL.Query()
	start, _ := strconv.Atoi(q.Get("start"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	lines, total, err := s.tasks.ReadLog(upid, start, limit)
	if err != nil {
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "no such task") {
			code = http.StatusNotFound
		}
		WriteError(w, code, err.Error(), nil)
		return
	}
	WriteDataWithTotal(w, http.StatusOK, lines, total)
}

func (s *Service) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	if !s.validateLocalNode(w, r) {
		return
	}
	upid := r.PathValue("upid")
	if err := s.tasks.Cancel(upid); err != nil {
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "no such task") {
			code = http.StatusNotFound
		}
		WriteError(w, code, err.Error(), nil)
		return
	}
	WriteData(w, http.StatusOK, nil)
}

func stripMediaSuffix(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, ','); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func resolveSpiceHost(configuredHost, reqHost string) string {
	h := strings.TrimSpace(configuredHost)
	if h != "" && h != "0.0.0.0" && h != "::" {
		return h
	}
	candidate := strings.TrimSpace(reqHost)
	if hostOnly, _, err := net.SplitHostPort(candidate); err == nil {
		candidate = hostOnly
	}
	candidate = strings.Trim(candidate, "[]")
	if candidate != "" && candidate != "0.0.0.0" && candidate != "::" && candidate != "example.com" && !strings.HasSuffix(candidate, ".sock") {
		return candidate
	}
	return config.DefaultSpiceHost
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

var _ http.Handler = (*Service)(nil)
var _ = errors.Is
