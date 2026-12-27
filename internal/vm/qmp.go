package vm

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"
)

type qmpExecute struct {
	Execute string `json:"execute"`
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

func qmpCall(socketPath, command string, timeout time.Duration) (json.RawMessage, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	conn, err := net.DialTimeout("unix", socketPath, timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	reader := bufio.NewReader(conn)

	// 1. Read the initial QMP greeting banner
	if _, err := readQMPReply(reader, true); err != nil {
		return nil, fmt.Errorf("read QMP banner: %w", err)
	}

	// 2. Negotiate qmp_capabilities
	if err := writeQMPCommand(conn, "qmp_capabilities"); err != nil {
		return nil, fmt.Errorf("send qmp_capabilities: %w", err)
	}
	if _, err := readQMPReply(reader, false); err != nil {
		return nil, fmt.Errorf("qmp_capabilities reply: %w", err)
	}

	// 3. Send the requested QMP command
	if err := writeQMPCommand(conn, command); err != nil {
		return nil, fmt.Errorf("send %s: %w", command, err)
	}
	return readQMPReply(reader, false)
}

func writeQMPCommand(conn net.Conn, command string) error {
	payload, err := json.Marshal(qmpExecute{Execute: command})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	_, err = conn.Write(payload)
	return err
}

func readQMPReply(reader *bufio.Reader, expectBanner bool) (json.RawMessage, error) {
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
			return nil, fmt.Errorf("QMP error (%s): %s", env.Error.Class, env.Error.Desc)
		}
		if len(env.Return) > 0 {
			return env.Return, nil
		}
		// Ignore asynchronous QMP events {"event": ...}
	}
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
