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
