package vm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func setupTestLab(t *testing.T) config.Paths {
	t.Helper()
	root := t.TempDir()
	paths := config.NewPaths(root)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("read arch.yaml for %s: %v", arch, err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dst, err)
		}
		if err := os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644); err != nil {
			t.Fatalf("write arch.yaml: %v", err)
		}
	}
	return paths
}

func TestCanUseKVMWithAllFourArchitectures(t *testing.T) {
	paths := setupTestLab(t)
	tmp := t.TempDir()

	rwKVM := filepath.Join(tmp, "kvm-rw")
	if err := os.WriteFile(rwKVM, []byte{}, 0o660); err != nil {
		t.Fatalf("create mock rw kvm: %v", err)
	}
	roKVM := filepath.Join(tmp, "kvm-ro")
	if err := os.WriteFile(roKVM, []byte{}, 0o440); err != nil {
		t.Fatalf("create mock ro kvm: %v", err)
	}
	missingKVM := filepath.Join(tmp, "kvm-nonexistent")

	allArchs := []string{"amd64", "arm64", "loong64", "riscv64"}

	for _, guestArch := range allArchs {
		archCfg, err := config.LoadArch(paths, guestArch)
		if err != nil {
			t.Fatalf("LoadArch(%s): %v", guestArch, err)
		}

		for _, hostArch := range allArchs {
			gotRW := canUseKVMWith(archCfg, hostArch, rwKVM)
			wantRW := guestArch == hostArch
			if gotRW != wantRW {
				t.Errorf("canUseKVMWith(guest=%s, host=%s, rw) = %v, want %v", guestArch, hostArch, gotRW, wantRW)
			}
		}

		// Missing device -> always TCG fallback
		if canUseKVMWith(archCfg, guestArch, missingKVM) {
			t.Errorf("canUseKVMWith(guest=%s, missing) should return false", guestArch)
		}

		// Read-only device (when not running as root) -> false
		if os.Geteuid() != 0 && canUseKVMWith(archCfg, guestArch, roKVM) {
			t.Errorf("canUseKVMWith(guest=%s, ro) should return false for non-root user", guestArch)
		}
	}

	// Verify host/guest aliases as well (e.g. x86_64, aarch64, loongarch64)
	loongCfg, _ := config.LoadArch(paths, "loongarch64")
	if !canUseKVMWith(loongCfg, "loongarch64", rwKVM) {
		t.Errorf("canUseKVMWith(loongarch64, loongarch64, rw) should return true")
	}
}

func TestBuildQemuArgsKVMAndTCG(t *testing.T) {
	paths := setupTestLab(t)
	rt := ResolvedRuntime{
		Source:       "local",
		QemuBinPath:  "/fake/qemu",
		ShareDir:     "/fake/share",
		UEFICodePath: "/fake/CODE.fd",
		UEFIVarsPath: "/fake/VARS.fd",
	}

	armCfg, err := config.LoadArch(paths, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	inst := config.VMInstance{
		VMConfig: config.VMConfig{VMID: 20, Arch: "arm64", Profile: "test"},
		DiskPath: "/vms/20/disk.qcow2",
		VarsPath: "/vms/20/nvram.fd",
	}
	config.ApplyVMDefaults(&inst.VMConfig)

	kvmArgs := BuildQemuArgs(rt, true, armCfg, inst, "/iso/test.iso", "/run/20.pid", "/run/20.sock", "/run/20.log", true)
	if !slices.Contains(kvmArgs, "-enable-kvm") {
		t.Errorf("expected -enable-kvm in %v", kvmArgs)
	}
	joinedKVM := strings.Join(kvmArgs, " ")
	if !strings.Contains(joinedKVM, "-machine virt,gic-version=max") || !strings.Contains(joinedKVM, "-cpu host") {
		t.Errorf("unexpected arm64 KVM arguments: %s", joinedKVM)
	}

	tcgArgs := BuildQemuArgs(rt, false, armCfg, inst, "", "/run/20.pid", "/run/20.sock", "/run/20.log", true)
	if slices.Contains(tcgArgs, "-enable-kvm") {
		t.Errorf("unexpected -enable-kvm in TCG mode: %v", tcgArgs)
	}
	if !strings.Contains(strings.Join(tcgArgs, " "), "-cpu cortex-a72") {
		t.Errorf("expected -cpu cortex-a72 in TCG mode: %v", tcgArgs)
	}
}

func TestResolveRuntimeDualModeAndCreateLifecycle(t *testing.T) {
	paths := setupTestLab(t)
	amdCfg, _ := config.LoadArch(paths, "amd64")

	// Populate a mock FHS isolated runtime in <runtime>/usr/...
	binDir := filepath.Join(paths.RuntimeDir, "usr", "bin")
	fwDir := filepath.Join(paths.RuntimeDir, "usr", "share", "OVMF")
	modDir := filepath.Join(paths.RuntimeDir, "usr", "lib", "x86_64-linux-gnu", "qemu")
	_ = os.MkdirAll(binDir, 0o755)
	_ = os.MkdirAll(fwDir, 0o755)
	_ = os.MkdirAll(modDir, 0o755)
	_ = os.WriteFile(filepath.Join(binDir, amdCfg.QemuBin), []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(filepath.Join(fwDir, "OVMF_CODE_4M.fd"), []byte("CODE"), 0o644)
	_ = os.WriteFile(filepath.Join(fwDir, "OVMF_VARS_4M.fd"), []byte("VARS"), 0o644)
	_ = os.WriteFile(filepath.Join(modDir, "ui-spice-core.so"), []byte("SO"), 0o755)
	_ = os.WriteFile(filepath.Join(modDir, "chardev-spice.so"), []byte("SO"), 0o755)

	rt, ok := ResolveRuntime(paths, amdCfg)
	if !ok || rt.Source != "local" {
		t.Fatalf("ResolveRuntime should prefer isolated runtime (local), got ok=%v source=%q", ok, rt.Source)
	}

	// Create -> List -> ConnectArgv -> Destroy lifecycle
	var out bytes.Buffer
	var createdSize string
	inst, err := Create(paths, CreateOptions{
		Arch:    "x86_64",
		Profile: "eggs",
		DiskCreator: func(diskPath, size string, _ io.Writer) error {
			createdSize = size
			return os.WriteFile(diskPath, []byte("qcow2-mock"), 0o644)
		},
	}, &out)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if inst.VMID != 10 || !inst.HasNVRAM || inst.DiskSize != "16G" || createdSize != "16G" {
		t.Fatalf("unexpected created VM (createdSize=%q): %+v", createdSize, inst)
	}
	wantConf := filepath.Join(paths.QemuServerDir, "10.conf")
	wantDisk := filepath.Join(paths.VMsDir, "10", "disk.qcow2")
	wantNVRAM := filepath.Join(paths.VMsDir, "10", "nvram.fd")
	for _, p := range []string{wantConf, wantDisk, wantNVRAM} {
		if _, stErr := os.Stat(p); stErr != nil {
			t.Fatalf("expected VM file missing %s: %v", p, stErr)
		}
	}

	list, err := List(paths, ListOptions{HostArch: "amd64", KVMPath: "/nonexistent"})
	if err != nil || len(list) != 1 {
		t.Fatalf("List failed: len=%d err=%v", len(list), err)
	}
	if list[0].VMIDFormatted != "10" || list[0].Accel != "TCG" || list[0].SSHPort != 2210 || list[0].SpicePort != 5910 {
		t.Errorf("unexpected VMStatus: %+v", list[0])
	}

	fakeLook := func(bin string) (string, error) { return "/usr/bin/" + bin, nil }
	vvPath, err := writeVirtViewerVVFile(paths, inst)
	if err != nil {
		t.Fatalf("writeVirtViewerVVFile failed: %v", err)
	}
	vvData, _ := os.ReadFile(vvPath)
	if !strings.Contains(string(vvData), "[virt-viewer]\ntype=spice\nhost=127.0.0.1\nport=5910\n") ||
		strings.Contains(string(vvData), "spice://") {
		t.Errorf("unexpected .vv content:\n%s", string(vvData))
	}
	_, viewerArgv, err := BuildConnectArgv(inst, ConnectViewer, "", vvPath, fakeLook)
	if err != nil || len(viewerArgv) != 2 || viewerArgv[0] != "remote-viewer" || viewerArgv[1] != vvPath {
		t.Errorf("unexpected BuildConnectArgv viewer (.vv): %v err=%v", viewerArgv, err)
	}
	_, sshArgv, err := BuildConnectArgv(inst, ConnectSSH, "root", "", fakeLook)
	if err != nil || !slices.Contains(sshArgv, "2210") || !slices.Contains(sshArgv, "root@127.0.0.1") {
		t.Errorf("unexpected BuildConnectArgv ssh: %v err=%v", sshArgv, err)
	}

	if err := Destroy(paths, inst, &out); err != nil {
		t.Fatalf("Destroy failed: %v", err)
	}
	if _, stErr := os.Stat(wantConf); !os.IsNotExist(stErr) {
		t.Errorf("expected removal of %s after Destroy", wantConf)
	}
	if _, stErr := os.Stat(filepath.Join(paths.VMsDir, "10")); !os.IsNotExist(stErr) {
		t.Errorf("expected removal of vms/10 after Destroy", )
	}
	listAfter, _ := List(paths, ListOptions{})
	if len(listAfter) != 0 {
		t.Errorf("expected 0 VMs after Destroy, found %d", len(listAfter))
	}
}

func TestQMPClientMock(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "10.qmp.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte(`{"QMP":{"version":{"qemu":{"major":9}}}}` + "\n"))
		buf := make([]byte, 1024)
		_, _ = conn.Read(buf) // qmp_capabilities
		_, _ = conn.Write([]byte(`{"return":{}}` + "\n"))
		_, _ = conn.Read(buf) // query-status
		_, _ = conn.Write([]byte(`{"return":{"running":true,"status":"running"}}` + "\n"))
	}()

	st, err := QMPQueryStatus(sockPath, time.Second)
	if err != nil || st != "running" {
		t.Fatalf("QMPQueryStatus = (%q, %v), want (\"running\", nil)", st, err)
	}
}

func TestResolveISOPathWithExternalFHSISODir(t *testing.T) {
	paths := setupTestLab(t)
	extISO := filepath.Join(t.TempDir(), "vz-template-iso")
	if err := os.MkdirAll(extISO, 0o755); err != nil {
		t.Fatal(err)
	}
	isoFile := filepath.Join(extISO, "egg-debian-amd64.iso")
	if err := os.WriteFile(isoFile, []byte("iso-mock"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths.ISODir = extISO

	for _, arg := range []string{
		"egg-debian-amd64.iso",
		"iso/egg-debian-amd64.iso",
		"./iso/egg-debian-amd64.iso",
		isoFile,
	} {
		resolved, err := ResolveISOPath(paths, arg, paths.LabDir)
		if err != nil {
			t.Fatalf("ResolveISOPath(%q) with external ISODir failed: %v", arg, err)
		}
		if resolved != isoFile {
			t.Errorf("ResolveISOPath(%q) = %q, want %q", arg, resolved, isoFile)
		}
		if canon := canonicalizeResolvedISO(paths, arg, resolved); canon != "iso/egg-debian-amd64.iso" {
			t.Errorf("canonicalizeResolvedISO(%q) = %q, want \"iso/egg-debian-amd64.iso\"", arg, canon)
		}
	}
}

func TestResolveExtractedDebRuntimeEnvAndArgs(t *testing.T) {
	paths := setupTestLab(t)
	riscvCfg, err := config.LoadArch(paths, "riscv64")
	if err != nil {
		t.Fatal(err)
	}

	rtRoot := paths.RuntimeDir
	usrBin := filepath.Join(rtRoot, "usr", "bin")
	fwDir := filepath.Join(rtRoot, "usr", "share", "qemu-efi-riscv64")
	sbiDir := filepath.Join(rtRoot, "usr", "lib", "riscv64-linux-gnu", "opensbi", "generic")
	usrLibMulti := filepath.Join(rtRoot, "usr", "lib", "x86_64-linux-gnu")
	rootLibMulti := filepath.Join(rtRoot, "lib", "x86_64-linux-gnu")
	modDir := filepath.Join(usrLibMulti, "qemu")
	shareQemu := filepath.Join(rtRoot, "usr", "share", "qemu")
	shareSeabios := filepath.Join(rtRoot, "usr", "share", "seabios")

	for _, d := range []string{usrBin, fwDir, sbiDir, modDir, rootLibMulti, shareQemu, shareSeabios} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(usrBin, "qemu-system-riscv64"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fwDir, "RISCV_VIRT_CODE.fd"), []byte("CODE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fwDir, "RISCV_VIRT_VARS.fd"), []byte("VARS"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sbiDir, "fw_dynamic.bin"), []byte("SBI"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, mod := range []string{"ui-spice-core.so", "chardev-spice.so"} {
		if err := os.WriteFile(filepath.Join(modDir, mod), []byte("SO"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	rt, ok := ResolveRuntime(paths, riscvCfg)
	if !ok || rt.Source != "local" {
		t.Fatalf("ResolveRuntime on extracted .deb tree failed: ok=%v rt=%+v", ok, rt)
	}
	if rt.QemuBinPath != filepath.Join(usrBin, "qemu-system-riscv64") {
		t.Errorf("QemuBinPath = %q, want %q", rt.QemuBinPath, filepath.Join(usrBin, "qemu-system-riscv64"))
	}
	if !strings.Contains(rt.LibDir, usrLibMulti) || !strings.Contains(rt.LibDir, rootLibMulti) {
		t.Errorf("LibDir missing expected multiarch directories: %s", rt.LibDir)
	}
	if rt.ModuleDir != modDir {
		t.Errorf("ModuleDir = %q, want %q", rt.ModuleDir, modDir)
	}

	env := BuildRuntimeEnv([]string{"PATH=/usr/bin", "LD_LIBRARY_PATH=/custom/lib"}, rt.LibDir, rt.ModuleDir)
	var gotLD, gotMod string
	for _, kv := range env {
		if after, ok := strings.CutPrefix(kv, "LD_LIBRARY_PATH="); ok {
			gotLD = after
		}
		if after, ok := strings.CutPrefix(kv, "QEMU_MODULE_DIR="); ok {
			gotMod = after
		}
	}
	if !strings.HasPrefix(gotLD, rt.LibDir+":/custom/lib") {
		t.Errorf("unexpected LD_LIBRARY_PATH: %q", gotLD)
	}
	if gotMod != modDir {
		t.Errorf("QEMU_MODULE_DIR = %q, want %q", gotMod, modDir)
	}

	inst := config.VMInstance{
		VMConfig: config.VMConfig{VMID: 40, Arch: "riscv64", Profile: "test"},
		DiskPath: "/vms/40/disk.qcow2",
		VarsPath: "/vms/40/nvram.fd",
	}
	config.ApplyVMDefaults(&inst.VMConfig)
	args := BuildQemuArgs(rt, false, riscvCfg, inst, "", "/run/40.pid", "/run/40.sock", "/run/40.log", true)

	for _, wantShare := range []string{shareQemu, shareSeabios, sbiDir} {
		idx := slices.Index(args, wantShare)
		if idx <= 0 || args[idx-1] != "-L" {
			t.Errorf("expected '-L %s' in BuildQemuArgs, got: %v", wantShare, args)
		}
	}
}


func TestBuildQemuArgsAlwaysExposesQMPSocketAndRemovableCDROM(t *testing.T) {
	paths := setupTestLab(t)
	rt := ResolvedRuntime{
		Source:       "system",
		QemuBinPath:  "/usr/bin/qemu-system-x86_64",
		UEFICodePath: "/usr/share/OVMF/OVMF_CODE_4M.fd",
		UEFIVarsPath: "/usr/share/OVMF/OVMF_VARS_4M.fd",
	}

	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		archCfg, err := config.LoadArch(paths, arch)
		if err != nil {
			t.Fatalf("LoadArch(%s): %v", arch, err)
		}
		inst := config.VMInstance{
			VMConfig: config.VMConfig{VMID: 10, Arch: arch, Profile: "hotswap"},
			DiskPath: "/vms/10/disk.qcow2",
			VarsPath: "/vms/10/nvram.fd",
		}
		config.ApplyVMDefaults(&inst.VMConfig)

		qmpSock := QMPUnixSocketPath(paths, 10)
		if filepath.Base(qmpSock) != "10.qmp" {
			t.Fatalf("QMPUnixSocketPath base = %q, want \"10.qmp\"", filepath.Base(qmpSock))
		}

		// 1. Without initial ISO: still attaches -qmp unix:<run>/10.qmp,server,nowait and empty removable cdrom0
		emptyArgs := BuildQemuArgs(rt, false, archCfg, inst, "", "/run/10.pid", qmpSock, "/run/10.log", true)
		joinedEmpty := strings.Join(emptyArgs, " ")
		wantQMP := "-qmp unix:" + qmpSock + ",server,nowait"
		if !strings.Contains(joinedEmpty, wantQMP) {
			t.Errorf("[%s] missing %q in %s", arch, wantQMP, joinedEmpty)
		}
		if !strings.Contains(joinedEmpty, "-drive if=none,id=cdrom0,media=cdrom,readonly=on") {
			t.Errorf("[%s] missing empty removable cdrom0 drive in %s", arch, joinedEmpty)
		}
		if !strings.Contains(joinedEmpty, "scsi-cd,id=cdrom0,bus=scsi0.0,drive=cdrom0") {
			t.Errorf("[%s] missing scsi-cd,id=cdrom0 device in %s", arch, joinedEmpty)
		}

		// 2. With initial ISO: attaches file=...,format=raw,if=none,id=cdrom0,media=cdrom,readonly=on
		isoArgs := BuildQemuArgs(rt, false, archCfg, inst, "/iso/live.iso", "/run/10.pid", qmpSock, "/run/10.log", true)
		joinedISO := strings.Join(isoArgs, " ")
		if !strings.Contains(joinedISO, "-drive file=/iso/live.iso,format=raw,if=none,id=cdrom0,media=cdrom,readonly=on") {
			t.Errorf("[%s] missing mounted cdrom0 drive in %s", arch, joinedISO)
		}
	}
}

func TestQMPCDROMHotSwapMockAndErrorHandling(t *testing.T) {
	tmp := t.TempDir()
	isoA := filepath.Join(tmp, "alpha.iso")
	isoB := filepath.Join(tmp, "beta.iso")
	_ = os.WriteFile(isoA, []byte("iso-a"), 0o644)
	_ = os.WriteFile(isoB, []byte("iso-b"), 0o644)

	// 1. Stopped VM / missing socket -> ErrQMPUnavailable
	missingSock := filepath.Join(tmp, "stopped.qmp")
	if err := QMPEjectCDROM(missingSock, CDROMDeviceID, true, 500*time.Millisecond); !errors.Is(err, ErrQMPUnavailable) {
		t.Fatalf("expected ErrQMPUnavailable on missing socket, got: %v", err)
	}

	// 2. Missing ISO file -> clear error before touching QMP
	if err := QMPChangeCDROM(missingSock, CDROMDeviceID, filepath.Join(tmp, "nonexistent.iso"), 500*time.Millisecond); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected clear ISO not found error, got: %v", err)
	}

	// 3. Stateful mock QMP server simulating greeting, qmp_capabilities, DEVICE_TRAY_MOVED events,
	//    blockdev-change-medium, eject, query-block, and guest-locked tray errors.
	sockPath := filepath.Join(tmp, "10.qmp")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	var (
		mu          sync.Mutex
		currentISO  string
		trayLocked  bool
		legacyOnly  bool
		seenCmds    []string
	)

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte(`{"QMP":{"version":{"qemu":{"major":11}}}}` + "\n"))
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req struct {
						Execute   string         `json:"execute"`
						Arguments map[string]any `json:"arguments"`
					}
					if json.Unmarshal(sc.Bytes(), &req) != nil {
						continue
					}
					mu.Lock()
					seenCmds = append(seenCmds, req.Execute)
					locked := trayLocked
					legacy := legacyOnly
					cur := currentISO
					mu.Unlock()

					switch req.Execute {
					case "qmp_capabilities":
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "blockdev-change-medium":
						if legacy {
							_, _ = c.Write([]byte(`{"error":{"class":"CommandNotFound","desc":"The command blockdev-change-medium has not been found"}}` + "\n"))
							continue
						}
						if locked {
							_, _ = c.Write([]byte(`{"error":{"class":"GenericError","desc":"Device 'cdrom0' is locked and force was not specified"}}` + "\n"))
							continue
						}
						fn, _ := req.Arguments["filename"].(string)
						mu.Lock()
						currentISO = fn
						mu.Unlock()
						_, _ = c.Write([]byte(`{"event":"DEVICE_TRAY_MOVED","data":{"device":"cdrom0","id":"cdrom0","tray-open":false}}` + "\n"))
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "change":
						target, _ := req.Arguments["target"].(string)
						mu.Lock()
						currentISO = target
						mu.Unlock()
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "eject":
						force, _ := req.Arguments["force"].(bool)
						if locked && !force {
							_, _ = c.Write([]byte(`{"error":{"class":"GenericError","desc":"Device 'cdrom0' is locked"}}` + "\n"))
							continue
						}
						mu.Lock()
						currentISO = ""
						mu.Unlock()
						_, _ = c.Write([]byte(`{"event":"DEVICE_TRAY_MOVED","data":{"device":"cdrom0","id":"cdrom0","tray-open":true}}` + "\n"))
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "query-block":
						if cur == "" {
							_, _ = c.Write([]byte(`{"return":[{"device":"cdrom0","qdev":"cdrom0","removable":true,"tray_open":true}]}` + "\n"))
						} else {
							resp, _ := json.Marshal(map[string]any{
								"return": []map[string]any{{
									"device":    "cdrom0",
									"qdev":      "cdrom0",
									"removable": true,
									"tray_open": false,
									"inserted":  map[string]any{"file": cur, "ro": true},
								}},
							})
							_, _ = c.Write(append(resp, '\n'))
						}
					default:
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					}
				}
			}(conn)
		}
	}()

	// Insert isoA
	if err := QMPChangeCDROM(sockPath, CDROMDeviceID, isoA, time.Second); err != nil {
		t.Fatalf("QMPChangeCDROM(isoA) failed: %v", err)
	}
	gotISO, hasDev, err := QMPQueryCDROM(sockPath, CDROMDeviceID, time.Second)
	if err != nil || !hasDev || gotISO != isoA {
		t.Fatalf("QMPQueryCDROM after insert = (%q, %v, %v), want (%q, true, nil)", gotISO, hasDev, err, isoA)
	}

	// Swap to isoB via legacy 'change' fallback when blockdev-change-medium returns CommandNotFound
	mu.Lock()
	legacyOnly = true
	mu.Unlock()
	if err := QMPChangeCDROM(sockPath, CDROMDeviceID, isoB, time.Second); err != nil {
		t.Fatalf("QMPChangeCDROM fallback to change failed: %v", err)
	}
	mu.Lock()
	legacyOnly = false
	mu.Unlock()
	gotISO, _, err = QMPQueryCDROM(sockPath, CDROMDeviceID, time.Second)
	if err != nil || gotISO != isoB {
		t.Fatalf("QMPQueryCDROM after legacy swap = (%q, %v), want %q", gotISO, err, isoB)
	}

	// Guest locked tray -> ErrQMPTrayLocked on non-forced change
	mu.Lock()
	trayLocked = true
	mu.Unlock()
	if err := QMPChangeCDROM(sockPath, CDROMDeviceID, isoA, time.Second); !errors.Is(err, ErrQMPTrayLocked) {
		t.Fatalf("expected ErrQMPTrayLocked when guest locked tray, got: %v", err)
	}

	// Force eject succeeds even when guest locked tray
	if err := QMPEjectCDROM(sockPath, CDROMDeviceID, true, time.Second); err != nil {
		t.Fatalf("QMPEjectCDROM(force=true) failed: %v", err)
	}
	gotISO, hasDev, err = QMPQueryCDROM(sockPath, CDROMDeviceID, time.Second)
	if err != nil || !hasDev || gotISO != "" {
		t.Fatalf("QMPQueryCDROM after eject = (%q, %v, %v), want (\"\", true, nil)", gotISO, hasDev, err)
	}
}

func TestLiveQEMUCDROMHotSwapInsertSwapEject(t *testing.T) {
	paths := setupTestLab(t)
	shortRunDir, err := os.MkdirTemp("/tmp", "plab-live-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortRunDir) })
	paths.RunDir = shortRunDir

	amdCfg, err := config.LoadArch(paths, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	_, ok := ResolveRuntime(paths, amdCfg)
	if !ok {
		sysRT := filepath.Join(config.DefaultSystemStaticDir, "runtime")
		if st, stErr := os.Stat(sysRT); stErr == nil && st.IsDir() {
			paths.RuntimeDir = sysRT
			_, ok = ResolveRuntime(paths, amdCfg)
		}
	}
	if !ok {
		t.Skip("QEMU amd64 runtime/OVMF not installed on test host; skipping live QEMU hot-swap test")
	}
	if imgBin, _ := resolveQemuImg(paths); imgBin == "" {
		t.Skip("qemu-img not available; skipping live QEMU hot-swap test")
	}

	_ = os.MkdirAll(paths.ISODir, 0o755)
	isoA := filepath.Join(paths.ISODir, "live-a.iso")
	isoB := filepath.Join(paths.ISODir, "live-b.iso")
	if err := os.WriteFile(isoA, make([]byte, 65536), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(isoB, make([]byte, 65536), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	// Pick VMID 19 (ports 2219 / 5919) and disable graphic display so it runs headlessly anywhere.
	inst, err := Create(paths, CreateOptions{
		Arch:     "amd64",
		Profile:  "livecd",
		VMID:     19,
		RAM:      "128M",
		SMP:      1,
		DiskSize: "64M",
	}, &out)
	if err != nil {
		t.Fatalf("Create VM 19 failed: %v", err)
	}
	inst.VGA = "none"
	inst.DisplayDevice = "none"
	// Pick ephemeral free ports for SSH and SPICE so test never collides with host ports.
	inst.SSHPort = freeLocalTCPPort(t)
	inst.SpicePort = freeLocalTCPPort(t)
	if err := config.SaveVMConfig(inst.ConfigPath, inst.VMConfig); err != nil {
		t.Fatalf("SaveVMConfig: %v", err)
	}

	// Start VM with NO ISO initially mounted.
	if err := Start(paths, StartOptions{
		Instance: inst,
		HostArch: "amd64",
		KVMPath:  "/nonexistent-tcg",
	}, &out, &out); err != nil {
		t.Fatalf("Start VM 19 failed: %v\n%s", err, out.String())
	}
	t.Cleanup(func() {
		_ = Stop(paths, inst, StopOptions{Force: true, Timeout: 2 * time.Second}, io.Discard)
	})

	qmpSock := QMPUnixSocketPath(paths, 19)
	qmpInfo, stErr := os.Stat(qmpSock)
	if stErr != nil {
		t.Fatalf("expected QMP socket at %s: %v", qmpSock, stErr)
	}
	if qmpInfo.Mode().Perm() != 0o600 {
		t.Fatalf("QMP socket %s permissions = %04o, want 0600", qmpSock, qmpInfo.Mode().Perm())
	}

	// 0. Initially running with empty cdrom0
	vms, err := List(paths, ListOptions{HostArch: "amd64", KVMPath: "/nonexistent-tcg"})
	if err != nil || len(vms) != 1 || !vms[0].Running || vms[0].ISO != "" {
		t.Fatalf("initial running VM list unexpected: %+v err=%v", vms, err)
	}

	// 1. Live Insert ISO A while VM is running
	inst, err = SetISO(paths, inst, "live-a.iso", paths.LabDir)
	if err != nil {
		t.Fatalf("live SetISO(live-a.iso) failed: %v", err)
	}
	if inst.ISO != "iso/live-a.iso" {
		t.Fatalf("inst.ISO = %q, want \"iso/live-a.iso\"", inst.ISO)
	}
	liveFile, hasDev, err := QMPQueryCDROM(qmpSock, CDROMDeviceID, 2*time.Second)
	if err != nil || !hasDev || filepath.Base(liveFile) != "live-a.iso" {
		t.Fatalf("QMPQueryCDROM after live insert = (%q, %v, %v)", liveFile, hasDev, err)
	}
	vms, _ = List(paths, ListOptions{HostArch: "amd64", KVMPath: "/nonexistent-tcg"})
	if vms[0].ISO != "iso/live-a.iso" {
		t.Fatalf("List() ISO after live insert = %q, want \"iso/live-a.iso\"", vms[0].ISO)
	}

	// 2. Live Swap to ISO B while VM is running
	inst, err = SetISO(paths, inst, "iso/live-b.iso", paths.LabDir)
	if err != nil {
		t.Fatalf("live swap SetISO(live-b.iso) failed: %v", err)
	}
	liveFile, _, err = QMPQueryCDROM(qmpSock, CDROMDeviceID, 2*time.Second)
	if err != nil || filepath.Base(liveFile) != "live-b.iso" {
		t.Fatalf("QMPQueryCDROM after live swap = (%q, %v)", liveFile, err)
	}
	confBytes, _ := os.ReadFile(inst.ConfigPath)
	if !strings.Contains(string(confBytes), "ide2: iso/live-b.iso,media=cdrom\n") {
		t.Fatalf("expected persisted ide2: iso/live-b.iso,media=cdrom in 19.conf:\n%s", string(confBytes))
	}

	// 3. Live Eject while VM is running
	inst, err = EjectISO(paths, inst)
	if err != nil {
		t.Fatalf("live EjectISO failed: %v", err)
	}
	liveFile, hasDev, err = QMPQueryCDROM(qmpSock, CDROMDeviceID, 2*time.Second)
	if err != nil || !hasDev || liveFile != "" {
		t.Fatalf("QMPQueryCDROM after live eject = (%q, %v, %v), want empty", liveFile, hasDev, err)
	}
	vms, _ = List(paths, ListOptions{HostArch: "amd64", KVMPath: "/nonexistent-tcg"})
	if vms[0].ISO != "" {
		t.Fatalf("List() ISO after live eject = %q, want empty", vms[0].ISO)
	}
	confBytes, _ = os.ReadFile(inst.ConfigPath)
	if !strings.Contains(string(confBytes), "ide2: none,media=cdrom\n") {
		t.Fatalf("expected persisted ide2: none,media=cdrom in 19.conf:\n%s", string(confBytes))
	}
}

func freeLocalTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestQemuLoopbackBindingsAndQMPSocketPermissions(t *testing.T) {
	if config.DefaultSSHBind != "127.0.0.1" {
		t.Fatalf("DefaultSSHBind = %q, want \"127.0.0.1\"", config.DefaultSSHBind)
	}
	if config.DefaultSpiceHost != "127.0.0.1" {
		t.Fatalf("DefaultSpiceHost = %q, want \"127.0.0.1\"", config.DefaultSpiceHost)
	}

	paths := setupTestLab(t)
	rt := ResolvedRuntime{
		Source:       "system",
		QemuBinPath:  "/usr/bin/qemu-system-x86_64",
		UEFICodePath: "/usr/share/OVMF/OVMF_CODE_4M.fd",
		UEFIVarsPath: "/usr/share/OVMF/OVMF_VARS_4M.fd",
	}
	amdCfg, err := config.LoadArch(paths, "amd64")
	if err != nil {
		t.Fatal(err)
	}

	// Even when SSHBind and SpiceHost are unset on VMInstance, BuildQemuArgs must bind strictly to 127.0.0.1 and disable VNC/host GUI.
	rawInst := config.VMInstance{
		VMConfig: config.VMConfig{
			VMID:      10,
			Arch:      "amd64",
			Profile:   "loopback",
			SSHPort:   2210,
			SpicePort: 5910,
		},
		DiskPath: "/vms/10/disk.qcow2",
		VarsPath: "/vms/10/nvram.fd",
	}
	args := BuildQemuArgs(rt, false, amdCfg, rawInst, "", "/run/10.pid", "/run/10.qmp", "/run/10.log", true)
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"-display none",
		"-spice port=5910,addr=127.0.0.1,disable-ticketing=on",
		"-netdev user,id=net0,hostfwd=tcp:127.0.0.1:2210-:22",
		"-serial file:/run/10.log",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("BuildQemuArgs missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "0.0.0.0") || strings.Contains(joined, "-vnc") {
		t.Errorf("BuildQemuArgs must not expose 0.0.0.0 or VNC by default:\n%s", joined)
	}

	// Verify RunDir creation uses 0700 and enforceQMPSocketPerms restricts QMP socket to 0600.
	if err := saveState(paths, State{VMID: 10, Arch: "amd64", Profile: "loopback"}); err != nil {
		t.Fatalf("saveState: %v", err)
	}
	runInfo, err := os.Stat(paths.RunDir)
	if err != nil {
		t.Fatalf("stat RunDir: %v", err)
	}
	if runInfo.Mode().Perm() != 0o700 {
		t.Errorf("RunDir permissions = %04o, want 0700", runInfo.Mode().Perm())
	}

	shortDir, err := os.MkdirTemp("/tmp", "plab-qmpperm-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortDir) })
	sockPath := filepath.Join(shortDir, "10.qmp")
	pidPath := filepath.Join(shortDir, "10.pid")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()
	_ = os.Chmod(sockPath, 0o777)
	_ = os.WriteFile(pidPath, []byte("1234\n"), 0o600)

	enforceQMPSocketPerms(sockPath, pidPath, 100*time.Millisecond)
	sockInfo, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("stat QMP socket: %v", err)
	}
	if sockInfo.Mode().Perm() != 0o600 {
		t.Errorf("QMP socket permissions = %04o, want 0600", sockInfo.Mode().Perm())
	}
}
