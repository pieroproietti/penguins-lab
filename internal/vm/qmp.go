package vm

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// CDROMDeviceID is the stable QEMU QOM/drive identifier attached to every VM for live ISO hot-swap.
const CDROMDeviceID = "cdrom0"

var (
	// ErrQMPUnavailable indicates the VM's QMP Unix socket could not be reached (e.g. VM stopped).
	ErrQMPUnavailable = errors.New("QMP socket unavailable")
	// ErrQMPTrayLocked indicates the guest OS has locked the CD-ROM tray.
	ErrQMPTrayLocked = errors.New("guest locked CD-ROM tray")
)

// QMPCommandError represents a structured error reply returned by QEMU QMP.
type QMPCommandError struct {
	Command string
	Class   string
	Desc    string
}

func (e *QMPCommandError) Error() string {
	return fmt.Sprintf("QMP error (%s): %s", e.Class, e.Desc)
}

type qmpExecute struct {
	Execute   string `json:"execute"`
	Arguments any    `json:"arguments,omitempty"`
}

type qmpEjectArgs struct {
	ID    string `json:"id"`
	Force bool   `json:"force"`
}

type qmpRemoveMediumArgs struct {
	ID string `json:"id"`
}

type qmpChangeMediumArgs struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	Format       string `json:"format,omitempty"`
	ReadOnlyMode string `json:"read-only-mode,omitempty"`
}

type qmpLegacyChangeArgs struct {
	Device string `json:"device"`
	Target string `json:"target"`
	Arg    string `json:"arg,omitempty"`
}

type qmpEnvelope struct {
	QMP    json.RawMessage `json:"QMP"`
	Return json.RawMessage `json:"return"`
	Error  *struct {
		Class string `json:"class"`
		Desc  string `json:"desc"`
	} `json:"error"`
}

type qmpStatusResult struct {
	Running bool   `json:"running"`
	Status  string `json:"status"`
}

type qmpBlockDeviceInfo struct {
	Device    string `json:"device"`
	QDev      string `json:"qdev"`
	Removable bool   `json:"removable"`
	Locked    bool   `json:"locked"`
	TrayOpen  bool   `json:"tray_open"`
	Inserted  *struct {
		File string `json:"file"`
		RO   bool   `json:"ro"`
	} `json:"inserted"`
}

type qmpSession struct {
	conn   net.Conn
	reader *bufio.Reader
}

func dialQMP(socketPath string, timeout time.Duration) (*qmpSession, error) {
	if strings.TrimSpace(socketPath) == "" {
		return nil, fmt.Errorf("%w: empty QMP socket path (VM is stopped)", ErrQMPUnavailable)
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	conn, err := net.DialTimeout("unix", socketPath, timeout)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("%w (%s): VM may be stopped (%v)", ErrQMPUnavailable, socketPath, err)
		}
		return nil, fmt.Errorf("%w (%s): %v", ErrQMPUnavailable, socketPath, err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))

	sess := &qmpSession{
		conn:   conn,
		reader: bufio.NewReader(conn),
	}

	// 1. Read the initial QMP greeting banner.
	if _, err := readQMPReply(sess.reader, "", true); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("read QMP banner: %w", err)
	}

	// 2. Negotiate qmp_capabilities to enter command mode.
	if err := writeQMPCommand(conn, "qmp_capabilities", nil); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("send qmp_capabilities: %w", err)
	}
	if _, err := readQMPReply(sess.reader, "qmp_capabilities", false); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("qmp_capabilities reply: %w", err)
	}
	return sess, nil
}

func (s *qmpSession) Close() error {
	if s == nil || s.conn == nil {
		return nil
	}
	return s.conn.Close()
}

func (s *qmpSession) Execute(command string, args any) (json.RawMessage, error) {
	if err := writeQMPCommand(s.conn, command, args); err != nil {
		return nil, fmt.Errorf("send %s: %w", command, err)
	}
	return readQMPReply(s.reader, command, false)
}

func qmpCall(socketPath, command string, timeout time.Duration) (json.RawMessage, error) {
	return qmpCallWithArgs(socketPath, command, nil, timeout)
}

func qmpCallWithArgs(socketPath, command string, args any, timeout time.Duration) (json.RawMessage, error) {
	sess, err := dialQMP(socketPath, timeout)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	return sess.Execute(command, args)
}

func writeQMPCommand(conn net.Conn, command string, args any) error {
	payload, err := json.Marshal(qmpExecute{
		Execute:   command,
		Arguments: args,
	})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	_, err = conn.Write(payload)
	return err
}

func readQMPReply(reader *bufio.Reader, command string, expectBanner bool) (json.RawMessage, error) {
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(string(line))
		if trimmed == "" {
			continue
		}
		var env qmpEnvelope
		if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
			return nil, err
		}
		if expectBanner {
			if len(env.QMP) > 0 {
				return env.QMP, nil
			}
			continue
		}
		if env.Error != nil {
			return nil, &QMPCommandError{
				Command: command,
				Class:   env.Error.Class,
				Desc:    env.Error.Desc,
			}
		}
		if len(env.Return) > 0 {
			return env.Return, nil
		}
		// Ignore asynchronous QMP events {"event": ...} (e.g. DEVICE_TRAY_MOVED).
	}
}

func isQMPTrayLockedError(err error) bool {
	var qErr *QMPCommandError
	if !errors.As(err, &qErr) {
		return false
	}
	lower := strings.ToLower(qErr.Desc)
	return strings.Contains(lower, "is locked") || (strings.Contains(lower, "tray") && strings.Contains(lower, "locked"))
}

func isQMPCommandNotFound(err error) bool {
	var qErr *QMPCommandError
	return errors.As(err, &qErr) && qErr.Class == "CommandNotFound"
}

// QMPPowerdown sends system_powerdown (graceful ACPI shutdown) to the guest.
func QMPPowerdown(socketPath string, timeout time.Duration) error {
	_, err := qmpCall(socketPath, "system_powerdown", timeout)
	return err
}

// QMPReset sends system_reset (immediate hardware reboot) to the guest.
func QMPReset(socketPath string, timeout time.Duration) error {
	_, err := qmpCall(socketPath, "system_reset", timeout)
	return err
}

// QMPQueryStatus queries the current VM runstate (e.g. "running", "paused", "shutdown").
func QMPQueryStatus(socketPath string, timeout time.Duration) (string, error) {
	raw, err := qmpCall(socketPath, "query-status", timeout)
	if err != nil {
		return "", err
	}
	var res qmpStatusResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	return res.Status, nil
}

// QMPEjectCDROM ejects the removable CD-ROM medium on a running VM via QMP.
func QMPEjectCDROM(socketPath, deviceID string, force bool, timeout time.Duration) error {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = CDROMDeviceID
	}
	sess, err := dialQMP(socketPath, timeout)
	if err != nil {
		return err
	}
	defer sess.Close()

	_, err = sess.Execute("eject", qmpEjectArgs{
		ID:    deviceID,
		Force: force,
	})
	if err != nil && isQMPCommandNotFound(err) {
		if _, openErr := sess.Execute("blockdev-open-tray", qmpEjectArgs{ID: deviceID, Force: force}); openErr != nil {
			err = openErr
		} else {
			_, err = sess.Execute("blockdev-remove-medium", qmpRemoveMediumArgs{ID: deviceID})
		}
	}
	if err != nil {
		if isQMPTrayLockedError(err) {
			return fmt.Errorf("%w on %s: %v", ErrQMPTrayLocked, deviceID, err)
		}
		return err
	}
	return nil
}

// QMPChangeCDROM inserts or swaps an ISO image in the removable CD-ROM drive of a running VM via QMP.
func QMPChangeCDROM(socketPath, deviceID, isoPath string, timeout time.Duration) error {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = CDROMDeviceID
	}
	cleanISO := strings.TrimSpace(isoPath)
	if cleanISO == "" {
		return fmt.Errorf("empty ISO image path")
	}
	fi, statErr := os.Stat(cleanISO)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return fmt.Errorf("ISO image not found: %s", cleanISO)
		}
		return fmt.Errorf("cannot access ISO image %s: %w", cleanISO, statErr)
	}
	if fi.IsDir() {
		return fmt.Errorf("ISO path is a directory: %s", cleanISO)
	}

	sess, err := dialQMP(socketPath, timeout)
	if err != nil {
		return err
	}
	defer sess.Close()

	_, err = sess.Execute("blockdev-change-medium", qmpChangeMediumArgs{
		ID:           deviceID,
		Filename:     cleanISO,
		Format:       "raw",
		ReadOnlyMode: "retain",
	})
	if err != nil && isQMPCommandNotFound(err) {
		_, err = sess.Execute("change", qmpLegacyChangeArgs{
			Device: deviceID,
			Target: cleanISO,
			Arg:    "raw",
		})
	}
	if err != nil {
		if isQMPTrayLockedError(err) {
			return fmt.Errorf("%w on %s (unmount or eject inside guest first): %v", ErrQMPTrayLocked, deviceID, err)
		}
		return err
	}
	return nil
}

// QMPQueryCDROM inspects query-block via QMP and returns the currently inserted ISO filename (or empty if ejected).
func QMPQueryCDROM(socketPath, deviceID string, timeout time.Duration) (isoFile string, hasDevice bool, err error) {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = CDROMDeviceID
	}
	raw, err := qmpCall(socketPath, "query-block", timeout)
	if err != nil {
		return "", false, err
	}
	file, ok, parseErr := parseQMPCDROMFromBlocks(raw, deviceID)
	if parseErr != nil {
		return "", false, parseErr
	}
	return file, ok, nil
}

func qmpInspectRuntime(socketPath, deviceID string, timeout time.Duration) (runStatus string, cdromFile string, hasCDROM bool, err error) {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = CDROMDeviceID
	}
	sess, err := dialQMP(socketPath, timeout)
	if err != nil {
		return "", "", false, err
	}
	defer sess.Close()

	rawStatus, err := sess.Execute("query-status", nil)
	if err != nil {
		return "", "", false, err
	}
	var stRes qmpStatusResult
	if err := json.Unmarshal(rawStatus, &stRes); err != nil {
		return "", "", false, err
	}
	runStatus = stRes.Status

	if rawBlocks, bErr := sess.Execute("query-block", nil); bErr == nil {
		if f, found, pErr := parseQMPCDROMFromBlocks(rawBlocks, deviceID); pErr == nil && found {
			cdromFile = f
			hasCDROM = true
		}
	}
	return runStatus, cdromFile, hasCDROM, nil
}

func parseQMPCDROMFromBlocks(raw json.RawMessage, deviceID string) (string, bool, error) {
	var blocks []qmpBlockDeviceInfo
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", false, err
	}
	for _, b := range blocks {
		if b.QDev == deviceID || strings.HasSuffix(b.QDev, "/"+deviceID) || b.Device == deviceID {
			if b.Inserted != nil {
				return strings.TrimSpace(b.Inserted.File), true, nil
			}
			return "", true, nil
		}
	}
	return "", false, nil
}
