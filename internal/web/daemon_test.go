package web

import (
	"bytes"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func TestWebDaemonHelperProcess(t *testing.T) {
	if os.Getenv("PENGUINS_LAB_WEB_DAEMON_HELPER") != "1" {
		return
	}
	paths, err := config.ResolvePaths("")
	if err != nil {
		os.Exit(1)
	}
	addr := DefaultAddr
	for i := 0; i < len(os.Args); i++ {
		if os.Args[i] == "--addr" && i+1 < len(os.Args) {
			addr = os.Args[i+1]
		}
	}
	if err := ListenAndServe(paths, Options{Addr: addr, HostArch: "amd64"}, os.Stdout); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func freeLocalAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestWebDaemonStartIdempotentAndStopLifecycle(t *testing.T) {
	_, paths := setupWebTestServer(t)
	var out bytes.Buffer

	// 1. Stop when not running -> no error
	if err := StopDaemon(paths, time.Second, &out); err != nil {
		t.Fatalf("initial StopDaemon failed: %v", err)
	}

	// 2. Stop on stale PID file -> cleans up run/web.pid without error
	_ = os.MkdirAll(paths.RunDir, 0o755)
	_ = os.WriteFile(PIDFilePath(paths), []byte("99999999\n"), 0o644)
	out.Reset()
	if err := StopDaemon(paths, time.Second, &out); err != nil {
		t.Fatalf("StopDaemon on stale PID failed: %v", err)
	}
	if _, err := os.Stat(PIDFilePath(paths)); !os.IsNotExist(err) {
		t.Fatalf("expected removal of stale run/web.pid, err=%v", err)
	}

	// 3. Real StartDaemon via helper process
	addr := freeLocalAddr(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	opts := DaemonOptions{
		Addr:         addr,
		Executable:   exe,
		ExtraArgs:    []string{"-test.run=^TestWebDaemonHelperProcess$", "--"},
		ExtraEnv:     []string{"PENGUINS_LAB_WEB_DAEMON_HELPER=1"},
		ReadyTimeout: 4 * time.Second,
	}

	out.Reset()
	if err := StartDaemon(paths, opts, &out); err != nil {
		t.Fatalf("StartDaemon failed: %v", err)
	}
	t.Cleanup(func() {
		var cleanBuf bytes.Buffer
		_ = StopDaemon(paths, time.Second, &cleanBuf)
	})

	if !strings.Contains(out.String(), "http://"+addr) {
		t.Errorf("unexpected startup message: %s", out.String())
	}

	pid1, activeAddr, running := GetDaemonStatus(paths)
	if !running || pid1 <= 0 || activeAddr != addr {
		t.Fatalf("GetDaemonStatus = (pid=%d, addr=%q, running=%v), expected running on %s", pid1, activeAddr, running, addr)
	}

	// Direct HTTP verification (bypassing environment proxies)
	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Get("http://" + addr + "/api/host")
	if err != nil {
		t.Fatalf("GET /api/host on daemon failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/host code=%d, want 200", resp.StatusCode)
	}

	// Verify run/web.log was created and populated
	if logRaw, err := os.ReadFile(LogFilePath(paths)); err != nil || !strings.Contains(string(logRaw), "Penguins Lab Web UI listening") {
		t.Errorf("unexpected run/web.log: err=%v body=%q", err, string(logRaw))
	}

	// 4. Second StartDaemon -> idempotent (exit 0, same PID)
	out.Reset()
	if err := StartDaemon(paths, opts, &out); err != nil {
		t.Fatalf("second StartDaemon failed: %v", err)
	}
	if !strings.Contains(out.String(), "already running") {
		t.Errorf("expected 'already running' message, got: %s", out.String())
	}
	pid2, _, running2 := GetDaemonStatus(paths)
	if !running2 || pid2 != pid1 {
		t.Fatalf("PID changed after second StartDaemon: before=%d after=%d running=%v", pid1, pid2, running2)
	}

	// 5. StopDaemon -> sends SIGTERM, waits for shutdown, and removes run/web.pid
	out.Reset()
	if err := StopDaemon(paths, 3*time.Second, &out); err != nil {
		t.Fatalf("StopDaemon on active daemon failed: %v", err)
	}
	if _, _, stillRunning := GetDaemonStatus(paths); stillRunning {
		t.Fatalf("daemon is still running after StopDaemon")
	}
	if _, err := os.Stat(PIDFilePath(paths)); !os.IsNotExist(err) {
		t.Fatalf("run/web.pid should have been removed after StopDaemon")
	}
}
