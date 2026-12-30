package tasks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// upidRegex matches Proxmox VE's exact 9-field UPID format from PVE::UPID:
// `UPID:<node>:<pid_hex8>:<pstart_hex8_9>:<starttime_hex8>:<type>:<id>:<user>:`
var upidRegex = regexp.MustCompile(
	`^UPID:([a-zA-Z0-9](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?):([0-9A-Fa-f]{8}):([0-9A-Fa-f]{8,9}):([0-9A-Fa-f]{8}):([^:\s/]+):([^:\s/]*):([^:\s/]+):$`,
)

// UPID represents the decoded components of a Proxmox VE-compatible Unique Process ID.
type UPID struct {
	Raw       string `json:"upid"`
	Node      string `json:"node"`
	PID       int    `json:"pid"`
	PStart    uint64 `json:"pstart"`
	StartTime int64  `json:"starttime"`
	Type      string `json:"type"`
	ID        string `json:"id"`
	User      string `json:"user"`
	TokenID   string `json:"tokenid,omitempty"`
}

// Encode formats a UPID struct into the canonical 9-field string with trailing colon.
func Encode(u UPID) (string, error) {
	node := sanitizeNodeName(u.Node)
	if node == "" {
		return "", fmt.Errorf("invalid UPID node %q", u.Node)
	}
	if strings.TrimSpace(u.Type) == "" || strings.ContainsAny(u.Type, ": \t\r\n/") {
		return "", fmt.Errorf("invalid UPID task type %q", u.Type)
	}
	if strings.ContainsAny(u.ID, ": \t\r\n/") {
		return "", fmt.Errorf("invalid UPID target id %q", u.ID)
	}
	userStr := strings.TrimSpace(u.User)
	if u.TokenID != "" && !strings.Contains(userStr, "!") {
		userStr = userStr + "!" + u.TokenID
	}
	if userStr == "" || strings.ContainsAny(userStr, ": \t\r\n/") {
		return "", fmt.Errorf("invalid UPID user %q", userStr)
	}
	pid := u.PID
	if pid < 0 {
		pid = 0
	}
	st := u.StartTime
	if st < 0 {
		st = 0
	}
	raw := fmt.Sprintf(
		"UPID:%s:%08X:%08X:%08X:%s:%s:%s:",
		node,
		uint32(pid),
		u.PStart,
		uint32(st),
		u.Type,
		u.ID,
		userStr,
	)
	if !upidRegex.MatchString(raw) {
		return "", fmt.Errorf("encoded UPID %q failed validation", raw)
	}
	return raw, nil
}

// Decode parses a 9-field UPID string and computes its sharded log file path under tasksDir
// (`<tasksDir>/<last_hex_char_of_starttime>/<UPID>`), matching `PVE::UPID::decode`.
func Decode(rawUPID string, tasksDir string) (UPID, string, error) {
	m := upidRegex.FindStringSubmatch(strings.TrimSpace(rawUPID))
	if m == nil {
		return UPID{}, "", fmt.Errorf("unable to parse worker upid %q", rawUPID)
	}
	pidVal, err := strconv.ParseUint(m[2], 16, 32)
	if err != nil {
		return UPID{}, "", fmt.Errorf("invalid pid in upid %q: %w", rawUPID, err)
	}
	pstartVal, err := strconv.ParseUint(m[3], 16, 64)
	if err != nil {
		return UPID{}, "", fmt.Errorf("invalid pstart in upid %q: %w", rawUPID, err)
	}
	startHex := strings.ToUpper(m[4])
	startVal, err := strconv.ParseUint(startHex, 16, 32)
	if err != nil {
		return UPID{}, "", fmt.Errorf("invalid starttime in upid %q: %w", rawUPID, err)
	}

	userField := m[7]
	tokenField := ""
	if bang := strings.IndexByte(userField, '!'); bang > 0 && bang < len(userField)-1 {
		tokenField = userField[bang+1:]
		userField = userField[:bang]
	}

	u := UPID{
		Raw:       m[0],
		Node:      m[1],
		PID:       int(pidVal),
		PStart:    pstartVal,
		StartTime: int64(startVal),
		Type:      m[5],
		ID:        m[6],
		User:      userField,
		TokenID:   tokenField,
	}

	shard := string(startHex[len(startHex)-1])
	logPath := ""
	if strings.TrimSpace(tasksDir) != "" {
		logPath = filepath.Join(tasksDir, shard, u.Raw)
	}
	return u, logPath, nil
}

// ReadExitStatus inspects the last non-empty line of a finished task log file, matching `PVE::UPID::read_status`.
func ReadExitStatus(logPath string) string {
	raw, err := os.ReadFile(logPath)
	if err != nil {
		return "unable to read task log"
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\r\n"), "\n")
	if len(lines) == 0 {
		return "unexpected status"
	}
	last := strings.TrimRight(lines[len(lines)-1], "\r")
	switch {
	case last == "TASK OK":
		return "OK"
	case strings.HasPrefix(last, "TASK ERROR: "):
		return strings.TrimSpace(strings.TrimPrefix(last, "TASK ERROR: "))
	case strings.HasPrefix(last, "TASK WARNINGS: "):
		return strings.TrimSpace(strings.TrimPrefix(last, "TASK "))
	default:
		return "unexpected status"
	}
}

// NormalizeStatusType classifies a task status string into "ok", "warning", "error", or "unknown".
func NormalizeStatusType(status string) string {
	switch {
	case status == "":
		return "unknown"
	case status == "OK":
		return "ok"
	case strings.HasPrefix(status, "WARNINGS: "):
		return "warning"
	case status == "unexpected status":
		return "unknown"
	default:
		return "error"
	}
}

// ReadSelfProcStartTime reads field 22 (starttime in clock ticks) of /proc/self/stat.
func ReadSelfProcStartTime() uint64 {
	raw, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 1
	}
	s := string(raw)
	rparen := strings.LastIndexByte(s, ')')
	if rparen < 0 || rparen+2 >= len(s) {
		return 1
	}
	fields := strings.Fields(s[rparen+2:])
	// Field 3 is fields[0], so field 22 is fields[19].
	if len(fields) > 19 {
		if v, convErr := strconv.ParseUint(fields[19], 10, 64); convErr == nil && v > 0 {
			return v
		}
	}
	return 1
}

func sanitizeNodeName(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '.'); idx > 0 {
		s = s[:idx]
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'):
			b.WriteByte(c)
		case c == '-' && b.Len() > 0:
			b.WriteByte(c)
		}
	}
	res := strings.TrimRight(b.String(), "-")
	if res == "" {
		return "localhost"
	}
	return res
}
