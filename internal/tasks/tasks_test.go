package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUPIDEncodeDecodeRealProxmoxFormat(t *testing.T) {
	// Real UPID sample verified from /var/log/pve/tasks/index on node 'fabrica'
	realPVE := "UPID:fabrica:00033700:002F4627:6B3519C8:qmstart:100:root@pam:"
	tasksDir := "/var/log/pve/tasks"

	u, logPath, err := Decode(realPVE, tasksDir)
	if err != nil {
		t.Fatalf("Decode(realPVE) failed: %v", err)
	}
	if u.Node != "fabrica" || u.PID != 0x33700 || u.PStart != 0x2F4627 || u.StartTime != 0x6B3519C8 ||
		u.Type != "qmstart" || u.ID != "100" || u.User != "root@pam" || u.TokenID != "" {
		t.Fatalf("unexpected decoded UPID: %+v", u)
	}
	wantLog := filepath.Join(tasksDir, "8", realPVE)
	if logPath != wantLog {
		t.Fatalf("sharded logPath = %q, want %q", logPath, wantLog)
	}

	reencoded, err := Encode(u)
	if err != nil || reencoded != realPVE {
		t.Fatalf("Encode round-trip = (%q, %v), want %q", reencoded, err, realPVE)
	}

	// API token UPID (`artisan@pam!ci`)
	tokUPID, err := Encode(UPID{
		Node:      "fabrica",
		PID:       1,
		PStart:    42,
		StartTime: 0x6B3519CA,
		Type:      "qmcreate",
		ID:        "10",
		User:      "artisan@pam!ci",
	})
	if err != nil {
		t.Fatalf("Encode token UPID: %v", err)
	}
	decTok, tokLog, err := Decode(tokUPID, "/tmp/tasks")
	if err != nil {
		t.Fatalf("Decode token UPID: %v", err)
	}
	if decTok.User != "artisan@pam" || decTok.TokenID != "ci" || !strings.Contains(tokLog, "/A/") {
		t.Fatalf("unexpected token UPID decode: %+v log=%s", decTok, tokLog)
	}
}

func TestManagerAsyncLifecycleLogPaginationAndCancel(t *testing.T) {
	tasksDir := t.TempDir()
	mgr, err := NewManager(Options{
		TasksDir: tasksDir,
		Node:     "fabrica",
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// 1. Successful async task with multi-line output
	upidOK, doneOK, err := mgr.Spawn("qmstart", "10", "root@pam", func(_ context.Context, w io.Writer) error {
		fmt.Fprintln(w, "Starting VM 10 (amd64/eggs)...")
		fmt.Fprintln(w, "VM 10 started in background.")
		return nil
	})
	if err != nil {
		t.Fatalf("Spawn(qmstart) failed: %v", err)
	}
	<-doneOK

	stOK, err := mgr.GetStatus(upidOK)
	if err != nil {
		t.Fatalf("GetStatus(upidOK): %v", err)
	}
	if stOK.Status != "stopped" || stOK.ExitStatus != "OK" || stOK.Type != "qmstart" || stOK.ID != "10" {
		t.Fatalf("unexpected status: %+v", stOK)
	}

	lines, total, err := mgr.ReadLog(upidOK, 0, 10)
	if err != nil || total != 3 || len(lines) != 3 {
		t.Fatalf("ReadLog = (%+v, total=%d, err=%v), want 3 lines", lines, total, err)
	}
	if lines[0].N != 1 || !strings.Contains(lines[0].T, "Starting VM 10") || lines[2].T != "TASK OK" {
		t.Fatalf("unexpected log lines: %+v", lines)
	}

	// 2. Failing task records TASK ERROR
	upidFail, err := mgr.RunSync("qmconfig", "10", "artisan@pam!ci", func(_ context.Context, w io.Writer) error {
		fmt.Fprintln(w, "Attempting offline resize while VM is running")
		return errors.New("VM 10 is running")
	})
	if err == nil || !strings.Contains(err.Error(), "VM 10 is running") {
		t.Fatalf("expected RunSync error, got: %v", err)
	}
	stFail, err := mgr.GetStatus(upidFail)
	if err != nil || stFail.ExitStatus != "VM 10 is running" || stFail.TokenID != "ci" {
		t.Fatalf("unexpected failed task status: %+v err=%v", stFail, err)
	}

	// 3. Long-running task reports "running" and responds to Cancel()
	started := make(chan struct{})
	upidCancel, doneCancel, err := mgr.Spawn("qmshutdown", "20", "root@pam", func(ctx context.Context, w io.Writer) error {
		fmt.Fprintln(w, "Waiting for ACPI shutdown...")
		close(started)
		<-ctx.Done()
		return errors.New("task canceled by user")
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started

	stRun, err := mgr.GetStatus(upidCancel)
	if err != nil || stRun.Status != "running" {
		t.Fatalf("expected running status before cancel, got %+v err=%v", stRun, err)
	}
	activeList, activeTotal, err := mgr.List(ListFilter{Source: "active"})
	if err != nil || activeTotal != 1 || activeList[0].UPID != upidCancel || activeList[0].Status != "RUNNING" {
		t.Fatalf("expected 1 active task, got (%+v, %d, %v)", activeList, activeTotal, err)
	}

	if err := mgr.Cancel(upidCancel); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	select {
	case <-doneCancel:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for canceled task to exit")
	}

	// 4. Verify index file and List() filters
	allTasks, allTotal, err := mgr.List(ListFilter{Source: "all"})
	if err != nil || allTotal != 3 || len(allTasks) != 3 {
		t.Fatalf("List(all) = (%+v, %d, %v), want 3 tasks", allTasks, allTotal, err)
	}
	errTasks, errTotal, err := mgr.List(ListFilter{ErrorsOnly: true})
	if err != nil || errTotal != 2 {
		t.Fatalf("List(ErrorsOnly) = (%+v, %d, %v), want 2 error tasks", errTasks, errTotal, err)
	}
	vm10Tasks, vm10Total, err := mgr.List(ListFilter{VMID: "10"})
	if err != nil || vm10Total != 2 || len(vm10Tasks) != 2 {
		t.Fatalf("List(VMID=10) = (%+v, %d, %v), want 2 tasks", vm10Tasks, vm10Total, err)
	}

	rawIdx, err := os.ReadFile(filepath.Join(tasksDir, "index"))
	if err != nil || !strings.Contains(string(rawIdx), upidOK) {
		t.Fatalf("tasks/index missing %s: err=%v content=%q", upidOK, err, string(rawIdx))
	}
}
