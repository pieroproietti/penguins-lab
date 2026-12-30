package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Summary matches each task item returned by `GET /api2/json/nodes/{node}/tasks`.
type Summary struct {
	UPID      string `json:"upid"`
	Node      string `json:"node"`
	PID       int    `json:"pid"`
	PStart    uint64 `json:"pstart"`
	StartTime int64  `json:"starttime"`
	EndTime   int64  `json:"endtime,omitempty"`
	Type      string `json:"type"`
	ID        string `json:"id"`
	User      string `json:"user"`
	TokenID   string `json:"tokenid,omitempty"`
	Status    string `json:"status,omitempty"`
}

// Status matches `GET /api2/json/nodes/{node}/tasks/{upid}/status`.
type Status struct {
	UPID       string `json:"upid"`
	Node       string `json:"node"`
	PID        int    `json:"pid"`
	PStart     uint64 `json:"pstart"`
	StartTime  int64  `json:"starttime"`
	Type       string `json:"type"`
	ID         string `json:"id"`
	User       string `json:"user"`
	TokenID    string `json:"tokenid,omitempty"`
	Status     string `json:"status"` // "running" | "stopped"
	ExitStatus string `json:"exitstatus,omitempty"`
}

// LogLine matches each line item `{ "n": 1, "t": "..." }` in `GET /api2/json/nodes/{node}/tasks/{upid}/log`.
type LogLine struct {
	N int    `json:"n"`
	T string `json:"t"`
}

// ListFilter filters task listings on `GET /api2/json/nodes/{node}/tasks`.
type ListFilter struct {
	Start      int
	Limit      int
	VMID       string
	TypeFilter string
	UserFilter string
	ErrorsOnly bool
	Source     string // "archive" | "active" | "all" (default in penguins-lab: "all")
}

type runningWorker struct {
	upid   UPID
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Manager coordinates asynchronous and synchronous UPID tasks inside `labdaemon`,
// persisting sharded task logs (`<tasksDir>/<0-F>/<UPID>`), `active`, and `index`.
type Manager struct {
	tasksDir   string
	node       string
	pstart     uint64
	proxyGroup string
	nowFn      func() time.Time

	seq       uint32
	mu        sync.Mutex
	activeMap map[string]*runningWorker
	activeOrd []string
}

// Options configures a task Manager.
type Options struct {
	TasksDir   string
	Node       string
	ProxyGroup string
	Now        func() time.Time
}

// NewManager initializes the task directory structure and returns a ready Manager.
func NewManager(opts Options) (*Manager, error) {
	dir := strings.TrimSpace(opts.TasksDir)
	if dir == "" {
		return nil, errors.New("tasks directory cannot be empty")
	}
	node := sanitizeNodeName(opts.Node)
	if node == "" {
		if hn, err := os.Hostname(); err == nil {
			node = sanitizeNodeName(hn)
		}
		if node == "" {
			node = "localhost"
		}
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create tasks dir %s: %w", dir, err)
	}
	setGroupReadableDir(dir, opts.ProxyGroup)

	pstart := ReadSelfProcStartTime()
	seed := uint32(os.Getpid() & 0xFFFF) << 12

	return &Manager{
		tasksDir:   dir,
		node:       node,
		pstart:     pstart,
		proxyGroup: opts.ProxyGroup,
		nowFn:      opts.Now,
		seq:        seed,
		activeMap:  make(map[string]*runningWorker),
	}, nil
}

// Node returns the normalized node name encoded into UPIDs.
func (m *Manager) Node() string {
	return m.node
}

func (m *Manager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

// WorkerFunc is the body of a background UPID task. All progress messages written to logWriter
// are flushed immediately to `<tasksDir>/<shard>/<UPID>` for real-time tailing.
type WorkerFunc func(ctx context.Context, logWriter io.Writer) error

// Spawn launches fn in a background goroutine, creates `<tasksDir>/<shard>/<UPID>`,
// updates `active`, and returns the UPID immediately.
func (m *Manager) Spawn(taskType, targetID, authID string, fn WorkerFunc) (string, <-chan struct{}, error) {
	workerID := int(atomic.AddUint32(&m.seq, 1))
	startUnix := m.now().Unix()
	if strings.TrimSpace(authID) == "" {
		authID = "root@pam"
	}

	u := UPID{
		Node:      m.node,
		PID:       workerID,
		PStart:    m.pstart,
		StartTime: startUnix,
		Type:      strings.TrimSpace(taskType),
		ID:        strings.TrimSpace(targetID),
		User:      strings.TrimSpace(authID),
	}
	rawUPID, err := Encode(u)
	if err != nil {
		return "", nil, err
	}
	decoded, logPath, err := Decode(rawUPID, m.tasksDir)
	if err != nil {
		return "", nil, err
	}

	if err := os.MkdirAll(filepath.Dir(logPath), 0o750); err != nil {
		return "", nil, fmt.Errorf("create task shard dir: %w", err)
	}
	setGroupReadableDir(filepath.Dir(logPath), m.proxyGroup)

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return "", nil, fmt.Errorf("open task log %s: %w", logPath, err)
	}
	_ = logFile.Chmod(0o640)
	setGroupReadableFile(logPath, m.proxyGroup)

	ctx, cancel := context.WithCancel(context.Background())
	w := &runningWorker{
		upid:   decoded,
		cancel: cancel,
		done:   make(chan struct{}),
	}

	m.mu.Lock()
	m.activeMap[rawUPID] = w
	m.activeOrd = append(m.activeOrd, rawUPID)
	_ = m.writeActiveLocked()
	m.mu.Unlock()

	syncWriter := &lockedFileWriter{f: logFile}

	go func() {
		defer func() {
			cancel()
			_ = logFile.Close()
			close(w.done)
		}()

		runErr := fn(ctx, syncWriter)
		endUnix := m.now().Unix()

		statusText := "OK"
		if runErr != nil {
			errSingleLine := strings.Join(strings.Fields(runErr.Error()), " ")
			if errSingleLine == "" {
				errSingleLine = "task failed"
			}
			statusText = errSingleLine
			_, _ = syncWriter.Write([]byte("TASK ERROR: " + errSingleLine + "\n"))
		} else {
			_, _ = syncWriter.Write([]byte("TASK OK\n"))
		}

		m.mu.Lock()
		w.err = runErr
		delete(m.activeMap, rawUPID)
		kept := make([]string, 0, len(m.activeOrd))
		for _, id := range m.activeOrd {
			if id != rawUPID {
				kept = append(kept, id)
			}
		}
		m.activeOrd = kept
		_ = m.appendIndexLocked(rawUPID, endUnix, statusText)
		_ = m.writeActiveLocked()
		m.mu.Unlock()
	}()

	return rawUPID, w.done, nil
}

// RunSync executes fn as a recorded UPID task and blocks until it finishes, returning both the UPID and fn's error.
func (m *Manager) RunSync(taskType, targetID, authID string, fn WorkerFunc) (string, error) {
	rawUPID, done, err := m.Spawn(taskType, targetID, authID, fn)
	if err != nil {
		return "", err
	}
	<-done
	st, stErr := m.GetStatus(rawUPID)
	if stErr == nil && st.ExitStatus != "" && st.ExitStatus != "OK" {
		return rawUPID, errors.New(st.ExitStatus)
	}
	return rawUPID, nil
}

// Cancel signals a running task's context to abort (`DELETE /api2/json/nodes/{node}/tasks/{upid}`).
func (m *Manager) Cancel(rawUPID string) error {
	_, logPath, err := Decode(rawUPID, m.tasksDir)
	if err != nil {
		return err
	}
	m.mu.Lock()
	w, running := m.activeMap[strings.TrimSpace(rawUPID)]
	m.mu.Unlock()
	if running {
		w.cancel()
		return nil
	}
	if _, statErr := os.Stat(logPath); statErr != nil {
		return fmt.Errorf("no such task %q", rawUPID)
	}
	return nil
}

// GetStatus returns the live or archived status of rawUPID (`GET .../tasks/{upid}/status`).
func (m *Manager) GetStatus(rawUPID string) (Status, error) {
	u, logPath, err := Decode(rawUPID, m.tasksDir)
	if err != nil {
		return Status{}, err
	}
	if _, statErr := os.Stat(logPath); statErr != nil {
		return Status{}, fmt.Errorf("no such task %q", rawUPID)
	}

	m.mu.Lock()
	_, running := m.activeMap[u.Raw]
	m.mu.Unlock()

	st := Status{
		UPID:      u.Raw,
		Node:      u.Node,
		PID:       u.PID,
		PStart:    u.PStart,
		StartTime: u.StartTime,
		Type:      u.Type,
		ID:        u.ID,
		User:      u.User,
		TokenID:   u.TokenID,
	}
	if running {
		st.Status = "running"
	} else {
		st.Status = "stopped"
		st.ExitStatus = ReadExitStatus(logPath)
	}
	return st, nil
}

// ReadLog returns paginated 1-indexed lines `{n, t}` and total line count (`GET .../tasks/{upid}/log`).
func (m *Manager) ReadLog(rawUPID string, start, limit int) ([]LogLine, int, error) {
	_, logPath, err := Decode(rawUPID, m.tasksDir)
	if err != nil {
		return nil, 0, err
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fmt.Errorf("no such task %q", rawUPID)
		}
		return nil, 0, err
	}

	if start < 0 {
		start = 0
	}
	if limit <= 0 {
		limit = 50
	}

	text := strings.TrimRight(string(raw), "\r\n")
	if text == "" && len(raw) == 0 {
		return []LogLine{}, 0, nil
	}
	allLines := strings.Split(text, "\n")
	total := len(allLines)

	if start >= total {
		return []LogLine{}, total, nil
	}
	end := start + limit
	if end > total {
		end = total
	}

	out := make([]LogLine, 0, end-start)
	for idx := start; idx < end; idx++ {
		out = append(out, LogLine{
			N: idx + 1,
			T: strings.TrimRight(allLines[idx], "\r"),
		})
	}
	return out, total, nil
}

// List returns tasks newest-first according to filter (`GET /api2/json/nodes/{node}/tasks`), plus total matching count.
func (m *Manager) List(filter ListFilter) ([]Summary, int, error) {
	source := strings.ToLower(strings.TrimSpace(filter.Source))
	if source == "" {
		source = "all"
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	start := filter.Start
	if start < 0 {
		start = 0
	}

	var candidates []Summary

	if source == "active" || source == "all" {
		m.mu.Lock()
		for i := len(m.activeOrd) - 1; i >= 0; i-- {
			id := m.activeOrd[i]
			w, ok := m.activeMap[id]
			if !ok {
				continue
			}
			candidates = append(candidates, Summary{
				UPID:      w.upid.Raw,
				Node:      w.upid.Node,
				PID:       w.upid.PID,
				PStart:    w.upid.PStart,
				StartTime: w.upid.StartTime,
				Type:      w.upid.Type,
				ID:        w.upid.ID,
				User:      w.upid.User,
				TokenID:   w.upid.TokenID,
				Status:    "RUNNING",
			})
		}
		m.mu.Unlock()
	}

	if source != "active" {
		indexEntries := m.readIndexNewestFirst()
		candidates = append(candidates, indexEntries...)
	}

	matched := make([]Summary, 0, len(candidates))
	wantVMID := strings.TrimSpace(filter.VMID)
	wantVMIDNum := -1
	if wantVMID != "" {
		if n, err := strconv.Atoi(wantVMID); err == nil {
			wantVMIDNum = n
		}
	}

	for _, item := range candidates {
		if filter.TypeFilter != "" && item.Type != filter.TypeFilter {
			continue
		}
		if filter.UserFilter != "" && !strings.Contains(strings.ToLower(item.User), strings.ToLower(filter.UserFilter)) {
			continue
		}
		if wantVMID != "" {
			itemNum, convErr := strconv.Atoi(item.ID)
			if item.ID != wantVMID && (convErr != nil || itemNum != wantVMIDNum) {
				continue
			}
		}
		if filter.ErrorsOnly {
			if item.Status == "RUNNING" || NormalizeStatusType(item.Status) == "ok" {
				continue
			}
		}
		matched = append(matched, item)
	}

	total := len(matched)
	if start >= total {
		return []Summary{}, total, nil
	}
	end := start + limit
	if end > total {
		end = total
	}
	return matched[start:end], total, nil
}

func (m *Manager) appendIndexLocked(rawUPID string, endUnix int64, status string) error {
	if endUnix < 0 {
		endUnix = 0
	}
	indexPath := filepath.Join(m.tasksDir, "index")
	f, err := os.OpenFile(indexPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	_ = f.Chmod(0o640)
	setGroupReadableFile(indexPath, m.proxyGroup)

	line := fmt.Sprintf("%s %08X %s\n", rawUPID, uint32(endUnix), status)
	_, err = f.WriteString(line)
	return err
}

func (m *Manager) writeActiveLocked() error {
	activePath := filepath.Join(m.tasksDir, "active")
	var b strings.Builder
	for _, id := range m.activeOrd {
		b.WriteString(id)
		b.WriteString(" 0\n")
	}
	tmp := activePath + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o640); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o640)
	setGroupReadableFile(tmp, m.proxyGroup)
	return os.Rename(tmp, activePath)
}

func (m *Manager) readIndexNewestFirst() []Summary {
	indexPath := filepath.Join(m.tasksDir, "index")
	raw, err := os.ReadFile(indexPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\r\n"), "\n")
	out := make([]Summary, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		// Format: `<UPID> <ENDTIME_HEX8> <STATUS...>`
		sp1 := strings.IndexByte(line, ' ')
		if sp1 <= 0 {
			continue
		}
		upidPart := line[:sp1]
		rest := strings.TrimSpace(line[sp1+1:])
		var endTime int64
		var status string
		if len(rest) >= 8 {
			if et, convErr := strconv.ParseUint(rest[:8], 16, 32); convErr == nil {
				endTime = int64(et)
				status = strings.TrimSpace(rest[8:])
			}
		}
		u, _, decErr := Decode(upidPart, m.tasksDir)
		if decErr != nil {
			continue
		}
		out = append(out, Summary{
			UPID:      u.Raw,
			Node:      u.Node,
			PID:       u.PID,
			PStart:    u.PStart,
			StartTime: u.StartTime,
			EndTime:   endTime,
			Type:      u.Type,
			ID:        u.ID,
			User:      u.User,
			TokenID:   u.TokenID,
			Status:    status,
		})
	}
	return out
}

type lockedFileWriter struct {
	mu sync.Mutex
	f  *os.File
}

func (w *lockedFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Write(p)
}

func setGroupReadableDir(dir, groupName string) {
	if os.Geteuid() != 0 {
		return
	}
	if gid, ok := lookupGID(groupName); ok {
		_ = os.Chown(dir, 0, gid)
		_ = os.Chmod(dir, 0o750)
	}
}

func setGroupReadableFile(fp, groupName string) {
	if os.Geteuid() != 0 {
		return
	}
	if gid, ok := lookupGID(groupName); ok {
		_ = os.Chown(fp, 0, gid)
		_ = os.Chmod(fp, 0o640)
	}
}

func lookupGID(groupName string) (int, bool) {
	if strings.TrimSpace(groupName) == "" {
		groupName = "www-data"
	}
	grp, err := user.LookupGroup(groupName)
	if err != nil || grp == nil {
		return 0, false
	}
	gid, err := strconv.Atoi(grp.Gid)
	if err != nil || gid < 0 {
		return 0, false
	}
	return gid, true
}
