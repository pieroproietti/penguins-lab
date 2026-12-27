package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

const (
	defaultTermCols = 80
	defaultTermRows = 24
	minTermCols     = 2
	maxTermCols     = 500
	minTermRows     = 1
	maxTermRows     = 200

	wsMaxMessageBytes = 64 * 1024
	wsWriteWait       = 10 * time.Second
	wsPongWait        = 60 * time.Second
	wsPingPeriod      = 25 * time.Second
)

var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin:     checkSameOrigin,
}

type terminalControlMessage struct {
	Type string `json:"type"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
	Data string `json:"data,omitempty"`
}

type terminalSession struct {
	closeFn func()
}

func checkSameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func isExecutableFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}

// resolveHostShell seleziona la shell interattiva dell'host ($SHELL -> /bin/bash -> /bin/sh).
func resolveHostShell(getenv func(string) string) string {
	if getenv != nil {
		if envShell := strings.TrimSpace(getenv("SHELL")); envShell != "" {
			if isExecutableFile(envShell) {
				return envShell
			}
			if lp, err := exec.LookPath(envShell); err == nil && isExecutableFile(lp) {
				return lp
			}
		}
	}
	if isExecutableFile("/bin/bash") {
		return "/bin/bash"
	}
	if isExecutableFile("/bin/sh") {
		return "/bin/sh"
	}
	if lp, err := exec.LookPath("sh"); err == nil && lp != "" {
		return lp
	}
	return "/bin/sh"
}

func buildTerminalEnv(base []string) []string {
	env := make([]string, 0, len(base)+2)
	for _, kv := range base {
		if strings.HasPrefix(kv, "TERM=") || strings.HasPrefix(kv, "COLORTERM=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	return env
}

func clampWinsize(cols, rows int) (uint16, uint16) {
	if cols < minTermCols {
		cols = defaultTermCols
	} else if cols > maxTermCols {
		cols = maxTermCols
	}
	if rows < minTermRows {
		rows = defaultTermRows
	} else if rows > maxTermRows {
		rows = maxTermRows
	}
	return uint16(cols), uint16(rows)
}

func parseInitialWinsize(r *http.Request) pty.Winsize {
	cols, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("cols")))
	rows, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("rows")))
	c, rw := clampWinsize(cols, rows)
	return pty.Winsize{Cols: c, Rows: rw}
}

func (s *Server) registerTermSession(sess *terminalSession) {
	s.termMu.Lock()
	defer s.termMu.Unlock()
	if s.termSessions == nil {
		s.termSessions = make(map[*terminalSession]struct{})
	}
	s.termSessions[sess] = struct{}{}
}

func (s *Server) unregisterTermSession(sess *terminalSession) {
	s.termMu.Lock()
	defer s.termMu.Unlock()
	delete(s.termSessions, sess)
}

// Close termina in modo pulito tutte le sessioni terminale PTY attive sul server.
func (s *Server) Close() {
	s.termMu.Lock()
	active := make([]*terminalSession, 0, len(s.termSessions))
	for sess := range s.termSessions {
		active = append(active, sess)
	}
	s.termMu.Unlock()

	for _, sess := range active {
		if sess != nil && sess.closeFn != nil {
			sess.closeFn()
		}
	}
}

// handleTerminalHost gestisce `GET /api/terminal/host` aprendo una shell dell'host in un PTY.
func (s *Server) handleTerminalHost(w http.ResponseWriter, r *http.Request) {
	shellPath := s.shellBin
	if shellPath == "" {
		shellPath = resolveHostShell(os.Getenv)
	}

	cmd := exec.Command(shellPath)
	cmd.Env = buildTerminalEnv(os.Environ())
	if st, err := os.Stat(s.paths.LabDir); err == nil && st.IsDir() {
		cmd.Dir = s.paths.LabDir
	}

	s.servePTYWebSocket(w, r, cmd, "")
}

type vmSSHSpec struct {
	vmid       int
	arch       string
	profile    string
	sshUser    string
	sshHost    string
	sshPort    int
	sshBinPath string
	running    bool
}

func (s *Server) resolveVMSSHSpec(rawVMID string) (vmSSHSpec, int, error) {
	id, isVMID, err := config.ParseVMIDArg(rawVMID)
	if err != nil || !isVMID {
		return vmSSHSpec{}, http.StatusBadRequest, fmt.Errorf("vmid non valido (atteso 01-99)")
	}

	inst, err := config.ResolveVMID(s.paths, id)
	if err != nil {
		return vmSSHSpec{}, http.StatusNotFound, err
	}

	archCfg, err := config.LoadArch(s.paths, inst.Arch)
	if err != nil {
		return vmSSHSpec{}, http.StatusNotFound, err
	}

	defaults, _ := config.LoadDefaults(s.paths)
	profCfg, err := config.LoadProfile(s.paths, inst.Profile)
	if err != nil {
		profCfg = defaults
		profCfg.Name = inst.Profile
	}

	_, activeState, archRunning := vm.GetRunningPID(s.paths, archCfg)
	if archRunning && activeState.Profile != "" && activeState.Profile != inst.Profile {
		return vmSSHSpec{}, http.StatusConflict, fmt.Errorf(
			"la VM %s ('%s/%s') non è in esecuzione (sull'architettura '%s' è attiva '%s/%s')",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile, inst.Arch, inst.Arch, activeState.Profile,
		)
	}

	isThisRunning := archRunning && (activeState.Profile == inst.Profile || (activeState.Profile == "" && activeState.VMID == inst.VMID))
	sshPort := archCfg.SSHPort
	if isThisRunning && activeState.SSHPort > 0 {
		sshPort = activeState.SSHPort
	}

	sshUser := strings.TrimSpace(profCfg.DefaultSSHUser)
	if sshUser == "" {
		sshUser = strings.TrimSpace(defaults.DefaultSSHUser)
	}
	if sshUser == "" {
		sshUser = "artisan"
	}

	sshHost := "127.0.0.1"
	bind := strings.TrimSpace(profCfg.SSHBind)
	if bind != "" && bind != "0.0.0.0" && bind != "::" && bind != "*" {
		sshHost = bind
	}

	sshBin := s.sshBin
	if sshBin == "" {
		sshBin = "ssh"
	}
	sshBinPath, err := exec.LookPath(sshBin)
	if err != nil {
		return vmSSHSpec{}, http.StatusInternalServerError, fmt.Errorf("comando '%s' non trovato nel PATH: %w", sshBin, err)
	}

	return vmSSHSpec{
		vmid:       inst.VMID,
		arch:       inst.Arch,
		profile:    inst.Profile,
		sshUser:    sshUser,
		sshHost:    sshHost,
		sshPort:    sshPort,
		sshBinPath: sshBinPath,
		running:    isThisRunning,
	}, http.StatusOK, nil
}

// handleTerminalVM gestisce `GET /api/terminal/vm/{vmid}` aprendo una sessione SSH interattiva verso la VM dentro un PTY.
func (s *Server) handleTerminalVM(w http.ResponseWriter, r *http.Request) {
	spec, status, err := s.resolveVMSSHSpec(r.PathValue("vmid"))
	if err != nil {
		writeJSON(w, status, ActionResponse{OK: false, Error: err.Error()})
		return
	}

	args := []string{
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "LogLevel=ERROR",
		"-o", "ConnectTimeout=5",
		"-p", strconv.Itoa(spec.sshPort),
		fmt.Sprintf("%s@%s", spec.sshUser, spec.sshHost),
	}

	cmd := exec.Command(spec.sshBinPath, args...)
	cmd.Env = buildTerminalEnv(os.Environ())
	if st, err := os.Stat(s.paths.LabDir); err == nil && st.IsDir() {
		cmd.Dir = s.paths.LabDir
	}

	banner := fmt.Sprintf("\x1b[90m==> SSH [VM %s - %s/%s]: %s@%s:%d\x1b[0m\r\n",
		config.FormatVMID(spec.vmid), spec.arch, spec.profile, spec.sshUser, spec.sshHost, spec.sshPort)
	if !spec.running {
		banner += fmt.Sprintf("\x1b[33m==> Nota: la VM %s (%s/%s) non risulta attiva; tentativo di connessione SSH...\x1b[0m\r\n",
			config.FormatVMID(spec.vmid), spec.arch, spec.profile)
	}

	s.servePTYWebSocket(w, r, cmd, banner)
}

func (s *Server) servePTYWebSocket(w http.ResponseWriter, r *http.Request, cmd *exec.Cmd, welcomeBanner string) {
	initialSize := parseInitialWinsize(r)

	conn, err := terminalUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	conn.SetReadLimit(wsMaxMessageBytes)
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})

	var writeMu sync.Mutex
	writeMessage := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
		return conn.WriteMessage(msgType, data)
	}
	writeControl := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteControl(msgType, data, time.Now().Add(2*time.Second))
	}

	ptmx, err := pty.StartWithSize(cmd, &initialSize)
	if err != nil {
		errMsg := fmt.Sprintf("\r\n\x1b[31m[penguins-lab] Avvio PTY fallito: %v\x1b[0m\r\n", err)
		_ = writeMessage(websocket.BinaryMessage, []byte(errMsg))
		_ = writeControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "pty start failed"))
		_ = conn.Close()
		return
	}

	waitDone := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(waitDone)
	}()

	doneCh := make(chan struct{})
	var cleanupOnce sync.Once
	cleanup := func() {
		cleanupOnce.Do(func() {
			close(doneCh)
			_ = conn.Close()
			_ = ptmx.Close()
			terminatePTYProcess(cmd, waitDone)
		})
	}

	sess := &terminalSession{closeFn: cleanup}
	s.registerTermSession(sess)
	defer func() {
		s.unregisterTermSession(sess)
		cleanup()
	}()

	if welcomeBanner != "" {
		if err := writeMessage(websocket.BinaryMessage, []byte(welcomeBanner)); err != nil {
			return
		}
	}

	// Goroutine 1: lettura stdout/stderr dal master PTY -> invio al client WebSocket.
	go func() {
		buf := make([]byte, 8192)
		for {
			n, rErr := ptmx.Read(buf)
			if n > 0 {
				if wErr := writeMessage(websocket.BinaryMessage, buf[:n]); wErr != nil {
					cleanup()
					return
				}
			}
			if rErr != nil {
				_ = writeControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				cleanup()
				return
			}
		}
	}()

	// Goroutine 2: keepalive Ping WebSocket per rilevare connessioni interrotte.
	go func() {
		ticker := time.NewTicker(wsPingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-doneCh:
				return
			case <-ticker.C:
				if err := writeControl(websocket.PingMessage, nil); err != nil {
					cleanup()
					return
				}
			}
		}
	}()

	// Loop principale: lettura input/controlli dal client WebSocket -> scrittura/resize PTY.
	for {
		msgType, data, rErr := conn.ReadMessage()
		if rErr != nil {
			return
		}
		// Rinnova la deadline di lettura a ogni frame dati ricevuto dal client.
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))

		switch msgType {
		case websocket.BinaryMessage:
			if len(data) > 0 {
				if _, wErr := ptmx.Write(data); wErr != nil {
					return
				}
			}
		case websocket.TextMessage:
			handled, hErr := handleTerminalTextMessage(ptmx, data)
			if hErr != nil {
				return
			}
			if !handled && len(data) > 0 {
				if _, wErr := ptmx.Write(data); wErr != nil {
					return
				}
			}
		}
	}
}

func handleTerminalTextMessage(ptmx *os.File, data []byte) (bool, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false, nil
	}

	var msg terminalControlMessage
	if err := json.Unmarshal(trimmed, &msg); err != nil {
		return false, nil
	}

	switch msg.Type {
	case "resize":
		cols, rows := clampWinsize(msg.Cols, msg.Rows)
		_ = pty.Setsize(ptmx, &pty.Winsize{
			Cols: cols,
			Rows: rows,
		})
		return true, nil
	case "input":
		if len(msg.Data) > 0 {
			_, err := ptmx.Write([]byte(msg.Data))
			return true, err
		}
		return true, nil
	case "ping":
		return true, nil
	default:
		return false, nil
	}
}

func terminatePTYProcess(cmd *exec.Cmd, waitDone <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	select {
	case <-waitDone:
		return
	default:
	}

	pid := cmd.Process.Pid
	sendSig := func(sig syscall.Signal) {
		if pid > 0 {
			// pty.StartWithSize imposta Setsid=true, quindi il processo figlio è leader del proprio process group.
			if err := syscall.Kill(-pid, sig); err == nil {
				return
			}
		}
		_ = cmd.Process.Signal(sig)
	}

	sendSig(syscall.SIGHUP)
	select {
	case <-waitDone:
		return
	case <-time.After(400 * time.Millisecond):
	}

	sendSig(syscall.SIGTERM)
	select {
	case <-waitDone:
		return
	case <-time.After(400 * time.Millisecond):
	}

	sendSig(syscall.SIGKILL)
	select {
	case <-waitDone:
	case <-time.After(time.Second):
	}
}
