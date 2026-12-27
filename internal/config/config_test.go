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

	arm64Cfg, err := LoadArch(paths, "arm64")
	if err != nil {
		t.Fatalf("LoadArch arm64: %v", err)
	}
	if arm64Cfg.QemuBin != "qemu-system-aarch64" || arm64Cfg.HostArch != "arm64" || arm64Cfg.KVMCPU != "host" || arm64Cfg.KVMMachine != "virt,gic-version=max" {
		t.Fatalf("configurazione arm64 inattesa: %+v", arm64Cfg)
	}

	armAlias, err := LoadArch(paths, "aarch64")
	if err != nil {
		t.Fatalf("LoadArch alias aarch64: %v", err)
	}
	if armAlias.Name != "arm64" || armAlias.HostArch != "arm64" {
		t.Fatalf("alias aarch64 non normalizzato in arm64: %+v", armAlias)
	}

	loong, err := LoadArch(paths, "loong64")
	if err != nil {
		t.Fatalf("LoadArch loong64: %v", err)
	}
	if loong.Name != "loong64" || loong.QemuBin != "qemu-system-loongarch64" || loong.SSHPort != 2266 || loong.VNCPort() != 5903 || loong.HostArch != "loong64" || loong.KVMCPU != "host" {
		t.Fatalf("configurazione loong64 inattesa: %+v", loong)
	}

	loongAlias, err := LoadArch(paths, "loongarch64")
	if err != nil {
		t.Fatalf("LoadArch alias loongarch64: %v", err)
	}
	if loongAlias.Name != "loong64" || loongAlias.QemuBin != "qemu-system-loongarch64" || loongAlias.HostArch != "loong64" {
		t.Fatalf("alias loongarch64 non normalizzato in loong64: %+v", loongAlias)
	}

	riscv, err := LoadArch(paths, "riscv64")
	if err != nil {
		t.Fatalf("LoadArch riscv64: %v", err)
	}
	if riscv.QemuBin != "qemu-system-riscv64" || riscv.SSHPort != 2264 || riscv.VNCPort() != 5901 || riscv.HostArch != "riscv64" || riscv.KVMCPU != "host" {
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

func TestNormalizeArchAndMultiarchTriple(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"amd64", "amd64"},
		{"AMD64", "amd64"},
		{"x86_64", "amd64"},
		{"x86-64", "amd64"},
		{"arm64", "arm64"},
		{"aarch64", "arm64"},
		{"AARCH64", "arm64"},
		{"riscv64", "riscv64"},
		{"riscv", "riscv64"},
		{"loong64", "loong64"},
		{"loongarch64", "loong64"},
		{"loongarch", "loong64"},
		{" LOONGARCH64 ", "loong64"},
	}
	for _, tc := range cases {
		if got := NormalizeArch(tc.input); got != tc.want {
			t.Fatalf("NormalizeArch(%q) = %q, atteso %q", tc.input, got, tc.want)
		}
	}

	triples := map[string]string{
		"amd64":       "x86_64-linux-gnu",
		"x86_64":      "x86_64-linux-gnu",
		"arm64":       "aarch64-linux-gnu",
		"aarch64":     "aarch64-linux-gnu",
		"riscv64":     "riscv64-linux-gnu",
		"loong64":     "loongarch64-linux-gnu",
		"loongarch64": "loongarch64-linux-gnu",
	}
	for in, want := range triples {
		if got := HostMultiarchTriple(in); got != want {
			t.Fatalf("HostMultiarchTriple(%q) = %q, atteso %q", in, got, want)
		}
	}
}
