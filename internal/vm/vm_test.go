package vm

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
