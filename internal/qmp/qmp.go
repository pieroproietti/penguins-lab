package qmp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

type command struct {
	Execute string `json:"execute"`
}

type response struct {
	Return json.RawMessage `json:"return,omitempty"`
	Error  *struct {
		Class string `json:"class"`
		Desc  string `json:"desc"`
	} `json:"error,omitempty"`
	Event string `json:"event,omitempty"`
}

type statusResult struct {
	Status  string `json:"status"`
	Running bool   `json:"running"`
}

// Execute apre una sessione QMP sul socket Unix indicato, negozia qmp_capabilities ed esegue cmdName.
func Execute(sockPath, cmdName string, timeout time.Duration) (json.RawMessage, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	deadline := time.Now().Add(timeout)

	conn, err := net.DialTimeout("unix", sockPath, timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)

	reader := bufio.NewReader(conn)

	// 1. Legge il banner iniziale {"QMP": ...}
	if _, err := reader.ReadBytes('\n'); err != nil {
		return nil, fmt.Errorf("lettura greeting QMP: %w", err)
	}

	// 2. Negozia qmp_capabilities
	if _, err := sendCommand(conn, reader, "qmp_capabilities"); err != nil {
		return nil, fmt.Errorf("qmp_capabilities: %w", err)
	}

	// 3. Invia il comando richiesto
	return sendCommand(conn, reader, cmdName)
}

func sendCommand(conn net.Conn, reader *bufio.Reader, cmdName string) (json.RawMessage, error) {
	payload, err := json.Marshal(command{Execute: cmdName})
	if err != nil {
		return nil, err
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return nil, err
	}

	// Legge risposte ignorando eventuali eventi asincroni {"event": ...}
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var resp response
		if err := json.Unmarshal(line, &resp); err != nil {
			return nil, fmt.Errorf("risposta QMP non valida: %w", err)
		}
		if resp.Event != "" && resp.Return == nil && resp.Error == nil {
			continue
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("errore QMP (%s): %s", resp.Error.Class, resp.Error.Desc)
		}
		return resp.Return, nil
	}
}

// SystemPowerdown invia l'evento di spegnimento pulito (ACPI / power key) al guest tramite QMP.
func SystemPowerdown(sockPath string, timeout time.Duration) error {
	_, err := Execute(sockPath, "system_powerdown", timeout)
	return err
}

// SystemReset invia un reset/riavvio immediato della macchina virtuale tramite QMP.
func SystemReset(sockPath string, timeout time.Duration) error {
	_, err := Execute(sockPath, "system_reset", timeout)
	return err
}

// Quit chiede a QEMU di terminare immediatamente in modo ordinato.
func Quit(sockPath string, timeout time.Duration) error {
	_, err := Execute(sockPath, "quit", timeout)
	return err
}

// QueryStatus interroga lo stato corrente della VM via QMP (es. "running", "paused").
func QueryStatus(sockPath string, timeout time.Duration) (string, error) {
	raw, err := Execute(sockPath, "query-status", timeout)
	if err != nil {
		return "", err
	}
	var res statusResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	return res.Status, nil
}
