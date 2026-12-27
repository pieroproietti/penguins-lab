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
			t.Fatalf("lettura arch.yaml per %s: %v", arch, err)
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
		t.Fatalf("creazione mock kvm rw: %v", err)
	}
	roKVM := filepath.Join(tmp, "kvm-ro")
	if err := os.WriteFile(roKVM, []byte{}, 0o440); err != nil {
		t.Fatalf("creazione mock kvm ro: %v", err)
	}
	missingKVM := filepath.Join(tmp, "kvm-non-esistente")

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
				t.Errorf("canUseKVMWith(guest=%s, host=%s, rw) = %v, atteso %v", guestArch, hostArch, gotRW, wantRW)
			}
		}

		// Device mancante -> sempre fallback TCG
		if canUseKVMWith(archCfg, guestArch, missingKVM) {
			t.Errorf("canUseKVMWith(guest=%s, missing) doveva restituire false", guestArch)
		}

		// Device sola lettura (se non eseguito come root) -> false
		if os.Geteuid() != 0 && canUseKVMWith(archCfg, guestArch, roKVM) {
			t.Errorf("canUseKVMWith(guest=%s, ro) doveva restituire false per utente non-root", guestArch)
		}
	}

	// Verifica anche alias host/guest (es. x86_64, aarch64, loongarch64)
	loongCfg, _ := config.LoadArch(paths, "loongarch64")
	if !canUseKVMWith(loongCfg, "loongarch64", rwKVM) {
		t.Errorf("canUseKVMWith(loongarch64, loongarch64, rw) doveva restituire true")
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
		DiskPath: "/vms/disk.qcow2",
		VarsPath: "/vms/vars.fd",
	}
	config.ApplyVMDefaults(&inst.VMConfig)

	kvmArgs := BuildQemuArgs(rt, true, armCfg, inst, "/iso/test.iso", "/run/20.pid", "/run/20.sock", "/run/20.log", true)
	if !slices.Contains(kvmArgs, "-enable-kvm") {
		t.Errorf("atteso -enable-kvm in %v", kvmArgs)
	}
	joinedKVM := strings.Join(kvmArgs, " ")
	if !strings.Contains(joinedKVM, "-machine virt,gic-version=max") || !strings.Contains(joinedKVM, "-cpu host") {
		t.Errorf("argomenti KVM arm64 inattesi: %s", joinedKVM)
	}

	tcgArgs := BuildQemuArgs(rt, false, armCfg, inst, "", "/run/20.pid", "/run/20.sock", "/run/20.log", true)
	if slices.Contains(tcgArgs, "-enable-kvm") {
		t.Errorf("non atteso -enable-kvm in modalità TCG: %v", tcgArgs)
	}
	if !strings.Contains(strings.Join(tcgArgs, " "), "-cpu cortex-a72") {
		t.Errorf("atteso -cpu cortex-a72 in modalità TCG: %v", tcgArgs)
	}
}

func TestResolveRuntimeDualModeAndCreateLifecycle(t *testing.T) {
	paths := setupTestLab(t)
	amdCfg, _ := config.LoadArch(paths, "amd64")

	// Popola un runtime locale mock in ./runtime
	binDir := filepath.Join(paths.RuntimeDir, "bin")
	fwDir := filepath.Join(paths.RuntimeDir, "firmware")
	_ = os.MkdirAll(binDir, 0o755)
	_ = os.MkdirAll(fwDir, 0o755)
	_ = os.WriteFile(filepath.Join(binDir, amdCfg.QemuBin), []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(filepath.Join(fwDir, amdCfg.UEFICode), []byte("CODE"), 0o644)
	_ = os.WriteFile(filepath.Join(fwDir, amdCfg.UEFIVarsTemplate), []byte("VARS"), 0o644)

	rt, ok := ResolveRuntime(paths, amdCfg)
	if !ok || rt.Source != "local" {
		t.Fatalf("ResolveRuntime doveva preferire ./runtime (local), ottenuto ok=%v source=%q", ok, rt.Source)
	}

	// Ciclo di vita Create -> List -> ConnectArgv -> Destroy
	var out bytes.Buffer
	inst, err := Create(paths, CreateOptions{
		Arch:    "x86_64",
		Profile: "eggs",
		DiskCreator: func(diskPath, size string, _ io.Writer) error {
			return os.WriteFile(diskPath, []byte("qcow2-mock"), 0o644)
		},
	}, &out)
	if err != nil {
		t.Fatalf("Create fallito: %v", err)
	}
	if inst.VMID != 10 || !inst.HasNVRAM {
		t.Fatalf("VM creata inattesa: %+v", inst)
	}

	list, err := List(paths, ListOptions{HostArch: "amd64", KVMPath: "/nonexistent"})
	if err != nil || len(list) != 1 {
		t.Fatalf("List fallito: len=%d err=%v", len(list), err)
	}
	if list[0].VMIDFormatted != "10" || list[0].Accel != "TCG" || list[0].SSHPort != 2210 || list[0].SpicePort != 5910 {
		t.Errorf("VMStatus inatteso: %+v", list[0])
	}

	fakeLook := func(bin string) (string, error) { return "/usr/bin/" + bin, nil }
	_, viewerArgv, err := BuildConnectArgv(inst, ConnectViewer, "", fakeLook)
	if err != nil || len(viewerArgv) != 2 || viewerArgv[1] != "spice://127.0.0.1:5910" {
		t.Errorf("BuildConnectArgv viewer inatteso: %v err=%v", viewerArgv, err)
	}
	_, sshArgv, err := BuildConnectArgv(inst, ConnectSSH, "root", fakeLook)
	if err != nil || !slices.Contains(sshArgv, "2210") || !slices.Contains(sshArgv, "root@127.0.0.1") {
		t.Errorf("BuildConnectArgv ssh inatteso: %v err=%v", sshArgv, err)
	}

	if err := Destroy(paths, inst, &out); err != nil {
		t.Fatalf("Destroy fallito: %v", err)
	}
	listAfter, _ := List(paths, ListOptions{})
	if len(listAfter) != 0 {
		t.Errorf("attese 0 VM dopo Destroy, trovate %d", len(listAfter))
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
		t.Fatalf("QMPQueryStatus = (%q, %v), atteso (\"running\", nil)", st, err)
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
			t.Fatalf("ResolveISOPath(%q) con ISODir esterna fallito: %v", arg, err)
		}
		if resolved != isoFile {
			t.Errorf("ResolveISOPath(%q) = %q, atteso %q", arg, resolved, isoFile)
		}
		if canon := canonicalizeResolvedISO(paths, arg, resolved); canon != "iso/egg-debian-amd64.iso" {
			t.Errorf("canonicalizeResolvedISO(%q) = %q, atteso \"iso/egg-debian-amd64.iso\"", arg, canon)
		}
	}
}
