package vm

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func TestBuildQemuArgs(t *testing.T) {
	paths := config.NewPaths("/lab")
	arch := config.ArchConfig{
		Name:             "riscv64",
		QemuBin:          "qemu-system-riscv64",
		Machine:          "virt,acpi=off",
		CPU:              "rv64",
		SSHPort:          2264,
		VNCDisplay:       1,
		CDROMBus:         "virtio-blk",
		UEFICode:         "RISCV_VIRT_CODE.fd",
		UEFIVarsTemplate: "RISCV_VIRT_VARS.fd",
	}
	prof := config.ProfileConfig{
		Name:          "test",
		SMP:           6,
		RAM:           "4G",
		VNCHost:       "127.0.0.1",
		SSHBind:       "0.0.0.0",
		Keymap:        "it",
		DisplayRes:    "1280x720",
		DisplayDevice: "bochs-display",
	}

	args := BuildQemuArgs(
		paths,
		arch,
		prof,
		"/lab/vms/riscv64/test/disk.qcow2",
		"/lab/vms/riscv64/test/vars.fd",
		"/lab/iso/debian-riscv64.iso",
		"/lab/run/riscv64.pid",
		"/lab/run/riscv64.qmp.sock",
		"/lab/run/riscv64.log",
		true,
	)

	if slices.Contains(args, "-vnc") {
		t.Fatalf("flag -vnc non atteso: %v", args)
	}
	if !slices.Contains(args, "-spice") || !slices.Contains(args, "port=5901,addr=127.0.0.1,disable-ticketing=on") {
		t.Fatalf("atteso -spice configurato su 127.0.0.1:5901: %v", args)
	}
	for _, expected := range []string{
		"virtio-serial-pci",
		"spicevmc,id=vdagent,name=vdagent",
		"virtserialport,chardev=vdagent,name=com.redhat.spice.0",
	} {
		if !slices.Contains(args, expected) {
			t.Fatalf("atteso argomento SPICE vdagent %q: %v", expected, args)
		}
	}
	if !slices.Contains(args, "-daemonize") {
		t.Fatalf("atteso -daemonize in modalità daemon: %v", args)
	}
	if !slices.Contains(args, "bochs-display,xres=1280,yres=720") {
		t.Fatalf("atteso bochs-display configurato: %v", args)
	}
	if !slices.Contains(args, "virtio-blk-pci,drive=cd0,bootindex=0") {
		t.Fatalf("atteso CD-ROM virtio-blk su riscv64: %v", args)
	}
	if slices.Contains(args, "-enable-kvm") {
		t.Fatalf("flag -enable-kvm non atteso su riscv64: %v", args)
	}
}

func TestBuildQemuArgsAMD64KVMAndFallback(t *testing.T) {
	arch := config.ArchConfig{
		Name:                      "amd64",
		QemuBin:                   "qemu-system-x86_64",
		Machine:                   "q35",
		CPU:                       "max",
		HostArch:                  "amd64",
		KVMCPU:                    "host",
		SSHPort:                   2267,
		VNCDisplay:                4,
		CDROMBus:                  "virtio-scsi",
		UEFICode:                  "OVMF_CODE.fd",
		UEFIVarsTemplate:          "OVMF_VARS.fd",
		ExtractUEFICodeCandidates: []string{"usr/share/OVMF/OVMF_CODE_4M.fd"},
		ExtractUEFIVarsCandidates: []string{"usr/share/OVMF/OVMF_VARS_4M.fd"},
		ExtraQemuArgs:             []string{"-vga", "none"},
	}
	prof := config.ProfileConfig{
		Name:          "test",
		SMP:           6,
		RAM:           "4G",
		VNCHost:       "127.0.0.1",
		SSHBind:       "0.0.0.0",
		Keymap:        "it",
		DisplayRes:    "1280x720",
		DisplayDevice: "bochs-display",
	}
	sysRT := ResolvedRuntime{
		Source:       "system",
		QemuBinPath:  "/usr/bin/qemu-system-x86_64",
		UEFICodePath: "/usr/share/OVMF/OVMF_CODE_4M.fd",
		UEFIVarsPath: "/usr/share/OVMF/OVMF_VARS_4M.fd",
	}

	tmp := t.TempDir()
	fakeKVM := filepath.Join(tmp, "kvm")
	if err := os.WriteFile(fakeKVM, []byte{}, 0o660); err != nil {
		t.Fatal(err)
	}
	if !canUseKVMWith(arch, "amd64", fakeKVM) {
		t.Fatalf("atteso KVM abilitato con device R/W e host amd64")
	}
	if canUseKVMWith(arch, "arm64", fakeKVM) {
		t.Fatalf("KVM non deve attivarsi quando host_arch non coincide")
	}
	if canUseKVMWith(arch, "amd64", filepath.Join(tmp, "missing-kvm")) {
		t.Fatalf("KVM non deve attivarsi quando /dev/kvm è assente")
	}

	kvmArgs := buildQemuArgsWith(
		sysRT,
		true,
		arch,
		prof,
		"/lab/vms/amd64/test/disk.qcow2",
		"/lab/vms/amd64/test/vars.fd",
		"/lab/iso/debian-amd64.iso",
		"/lab/run/amd64.pid",
		"/lab/run/amd64.qmp.sock",
		"/lab/run/amd64.log",
		false,
	)
	if !slices.Contains(kvmArgs, "-enable-kvm") {
		t.Fatalf("atteso -enable-kvm con KVM attivo: %v", kvmArgs)
	}
	cpuIdx := slices.Index(kvmArgs, "-cpu")
	if cpuIdx < 0 || cpuIdx+1 >= len(kvmArgs) || kvmArgs[cpuIdx+1] != "host" {
		t.Fatalf("atteso '-cpu host' con KVM attivo: %v", kvmArgs)
	}
	if slices.Contains(kvmArgs, "-L") {
		t.Fatalf("flag -L non atteso con runtime di sistema Debian: %v", kvmArgs)
	}
	if !slices.Contains(kvmArgs, "if=pflash,format=raw,unit=0,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd") {
		t.Fatalf("atteso OVMF_CODE_4M.fd di sistema su pflash unit 0: %v", kvmArgs)
	}
	if !slices.Contains(kvmArgs, "-vga") || !slices.Contains(kvmArgs, "none") {
		t.Fatalf("atteso '-vga none' da extra_qemu_args per amd64/q35: %v", kvmArgs)
	}

	tcgArgs := buildQemuArgsWith(
		sysRT,
		false,
		arch,
		prof,
		"/lab/vms/amd64/test/disk.qcow2",
		"/lab/vms/amd64/test/vars.fd",
		"",
		"/lab/run/amd64.pid",
		"/lab/run/amd64.qmp.sock",
		"/lab/run/amd64.log",
		false,
	)
	if slices.Contains(tcgArgs, "-enable-kvm") {
		t.Fatalf("flag -enable-kvm non atteso in fallback TCG: %v", tcgArgs)
	}
	cpuIdx = slices.Index(tcgArgs, "-cpu")
	if cpuIdx < 0 || cpuIdx+1 >= len(tcgArgs) || tcgArgs[cpuIdx+1] != "max" {
		t.Fatalf("atteso '-cpu max' in fallback TCG: %v", tcgArgs)
	}
}

func TestResolveSystemRuntime(t *testing.T) {
	fakeRoot := t.TempDir()
	binDir := filepath.Join(fakeRoot, "usr", "bin")
	spiceDir := filepath.Join(fakeRoot, "usr", "lib", "x86_64-linux-gnu", "qemu")
	ovmfDir := filepath.Join(fakeRoot, "usr", "share", "OVMF")

	for _, d := range []string{binDir, spiceDir, ovmfDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeBin := filepath.Join(binDir, "qemu-system-x86_64")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"ui-spice-core.so", "chardev-spice.so"} {
		if err := os.WriteFile(filepath.Join(spiceDir, m), []byte("so"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, fw := range []string{"OVMF_CODE_4M.fd", "OVMF_VARS_4M.fd"} {
		if err := os.WriteFile(filepath.Join(ovmfDir, fw), []byte("fw"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	arch := config.ArchConfig{
		Name:                      "amd64",
		QemuBin:                   "qemu-system-x86_64",
		ExtractUEFICodeCandidates: []string{"usr/share/OVMF/OVMF_CODE_4M.fd"},
		ExtractUEFIVarsCandidates: []string{"usr/share/OVMF/OVMF_VARS_4M.fd"},
	}

	lookPath := func(name string) (string, error) {
		return filepath.Join(binDir, name), nil
	}

	rt, ok := resolveSystemRuntime(fakeRoot, lookPath, arch)
	if !ok {
		t.Fatalf("atteso runtime di sistema valido")
	}
	if rt.Source != "system" || rt.QemuBinPath != fakeBin {
		t.Fatalf("ResolvedRuntime inatteso: %+v", rt)
	}
}

func TestResolveISOPath(t *testing.T) {
	tmp := t.TempDir()
	paths := config.NewPaths(tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "iso"), 0o755); err != nil {
		t.Fatal(err)
	}
	isoFile := filepath.Join(tmp, "iso", "live-arm64.iso")
	if err := os.WriteFile(isoFile, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveISOPath(paths, "live-arm64.iso", "/tmp")
	if err != nil {
		t.Fatalf("ResolveISOPath fallito: %v", err)
	}
	if got != isoFile {
		t.Fatalf("atteso %s, ottenuto %s", isoFile, got)
	}
}
