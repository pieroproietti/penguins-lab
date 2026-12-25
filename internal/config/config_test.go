package config

import (
	"path/filepath"
	"runtime"
	"testing"
)

func repoRoot(t *testing.T) Paths {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("impossibile determinare il percorso del test")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return NewPaths(root)
}

func TestLoadArchsAndProfiles(t *testing.T) {
	paths := repoRoot(t)

	archs, err := ListArchs(paths)
	if err != nil {
		t.Fatalf("ListArchs fallito: %v", err)
	}
	if len(archs) < 3 {
		t.Fatalf("attese almeno 3 architetture, trovate: %v", archs)
	}

	riscv, err := LoadArch(paths, "riscv64")
	if err != nil {
		t.Fatalf("LoadArch riscv64: %v", err)
	}
	if riscv.QemuBin != "qemu-system-riscv64" || riscv.SSHPort != 2264 || riscv.VNCPort() != 5901 {
		t.Fatalf("configurazione riscv64 inattesa: %+v", riscv)
	}
	if riscv.CDROMBus != "virtio-blk" || len(riscv.ExtraExtractFiles) != 1 {
		t.Fatalf("cdrom_bus o extra_extract_files riscv64 inattesi: %+v", riscv)
	}

	furnace, err := LoadProfile(paths, "furnace")
	if err != nil {
		t.Fatalf("LoadProfile furnace: %v", err)
	}
	if furnace.AutoCreate || !furnace.ProtectReset || furnace.RAM != "4G" || furnace.DisplayDevice != "bochs-display" {
		t.Fatalf("configurazione furnace inattesa: %+v", furnace)
	}

	testProf, err := LoadProfile(paths, "test")
	if err != nil {
		t.Fatalf("LoadProfile test: %v", err)
	}
	if !testProf.AutoCreate || testProf.ProtectReset {
		t.Fatalf("configurazione test inattesa: %+v", testProf)
	}
}

func TestEnvOverrides(t *testing.T) {
	paths := repoRoot(t)
	t.Setenv("RAM", "8G")
	t.Setenv("SMP", "12")
	t.Setenv("DISPLAY_DEVICE", "virtio-gpu-pci")

	prof, err := LoadProfile(paths, "test")
	if err != nil {
		t.Fatalf("LoadProfile con env: %v", err)
	}
	if prof.RAM != "8G" || prof.SMP != 12 || prof.DisplayDevice != "virtio-gpu-pci" {
		t.Fatalf("override da ambiente non applicati: %+v", prof)
	}
}
