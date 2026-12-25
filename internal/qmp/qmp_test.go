package qmp

import (
	"bufio"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestQMPClient(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "test.qmp.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	received := make(chan string, 4)

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte(`{"QMP":{"version":{"qemu":{"micro":0,"minor":2,"major":9}},"capabilities":[]}}` + "\n"))
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req command
					if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
						return
					}
					received <- req.Execute
					switch req.Execute {
					case "qmp_capabilities":
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "query-status":
						// Simula anche un evento asincrono prima della risposta
						_, _ = c.Write([]byte(`{"event":"RTC_CHANGE","data":{}}` + "\n"))
						_, _ = c.Write([]byte(`{"return":{"status":"running","running":true}}` + "\n"))
					case "system_powerdown":
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					}
				}
			}(conn)
		}
	}()

	status, err := QueryStatus(sockPath, time.Second)
	if err != nil {
		t.Fatalf("QueryStatus: %v", err)
	}
	if status != "running" {
		t.Fatalf("atteso status 'running', ottenuto %q", status)
	}

	if err := SystemPowerdown(sockPath, time.Second); err != nil {
		t.Fatalf("SystemPowerdown: %v", err)
	}
}
