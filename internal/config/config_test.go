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
	if len(archs) < 4 {
		t.Fatalf("attese almeno 4 architetture, trovate: %v", archs)
	}

	amd64Cfg, err := LoadArch(paths, "amd64")
	if err != nil {
		t.Fatalf("LoadArch amd64: %v", err)
	}
	if amd64Cfg.QemuBin != "qemu-system-x86_64" || amd64Cfg.Machine != "q35" || amd64Cfg.HostArch != "amd64" || amd64Cfg.KVMCPU != "host" {
		t.Fatalf("configurazione amd64 inattesa: %+v", amd64Cfg)
	}
	if amd64Cfg.SSHPort != 2267 || amd64Cfg.VNCPort() != 5904 {
		t.Fatalf("porte amd64 inattese: %+v", amd64Cfg)
	}

	aliasCfg, err := LoadArch(paths, "x86_64")
	if err != nil {
		t.Fatalf("LoadArch alias x86_64: %v", err)
	}
	if aliasCfg.Name != "amd64" || aliasCfg.QemuBin != "qemu-system-x86_64" {
		t.Fatalf("alias x86_64 non normalizzato in amd64: %+v", aliasCfg)
	}

	loong, err := LoadArch(paths, "loong64")
	if err != nil {
		t.Fatalf("LoadArch loong64: %v", err)
	}
	if loong.Name != "loong64" || loong.QemuBin != "qemu-system-loongarch64" || loong.SSHPort != 2266 || loong.VNCPort() != 5903 || loong.HostArch != "" {
		t.Fatalf("configurazione loong64 inattesa: %+v", loong)
	}

	loongAlias, err := LoadArch(paths, "loongarch64")
	if err != nil {
		t.Fatalf("LoadArch alias loongarch64: %v", err)
	}
	if loongAlias.Name != "loong64" || loongAlias.QemuBin != "qemu-system-loongarch64" {
		t.Fatalf("alias loongarch64 non normalizzato in loong64: %+v", loongAlias)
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
