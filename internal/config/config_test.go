package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTempLab(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	paths := NewPaths(root)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("lettura arch.yaml reale per %s: %v", arch, err)
		}
		dstDir := filepath.Join(paths.ArchsDir, arch)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dstDir, err)
		}
		if err := os.WriteFile(filepath.Join(dstDir, "arch.yaml"), data, 0o644); err != nil {
			t.Fatalf("write arch.yaml %s: %v", arch, err)
		}
	}
	return paths
}

func TestNormalizeArchAndAliases(t *testing.T) {
	cases := map[string]string{
		"amd64":       "amd64",
		"x86_64":      "amd64",
		"X86-64":      "amd64",
		"arm64":       "arm64",
		"aarch64":     "arm64",
		"loong64":     "loong64",
		"loongarch64": "loong64",
		"LOONGARCH":   "loong64",
		"riscv64":     "riscv64",
		"riscv":       "riscv64",
	}
	for in, want := range cases {
		if got := NormalizeArch(in); got != want {
			t.Errorf("NormalizeArch(%q) = %q, atteso %q", in, got, want)
		}
	}

	paths := setupTempLab(t)
	for alias, canonical := range map[string]string{
		"x86_64":      "amd64",
		"aarch64":     "arm64",
		"loongarch64": "loong64",
		"riscv64":     "riscv64",
	} {
		cfg, err := LoadArch(paths, alias)
		if err != nil {
			t.Fatalf("LoadArch(%q) errore inatteso: %v", alias, err)
		}
		if cfg.Name != canonical {
			t.Errorf("LoadArch(%q).Name = %q, atteso %q", alias, cfg.Name, canonical)
		}
	}
}

func TestVMIDValidationAndFormatting(t *testing.T) {
	for _, valid := range []int{1, 9, 10, 49, 99} {
		if err := ValidateVMID(valid); err != nil {
			t.Errorf("ValidateVMID(%d) ha fallito: %v", valid, err)
		}
	}
	for _, invalid := range []int{-10, 0, 100, 101, 999} {
		if err := ValidateVMID(invalid); err == nil {
			t.Errorf("ValidateVMID(%d) doveva fallire", invalid)
		}
	}

	if got := FormatVMID(1); got != "01" {
		t.Errorf("FormatVMID(1) = %q, atteso \"01\"", got)
	}
	if got := FormatVMID(42); got != "42" {
		t.Errorf("FormatVMID(42) = %q, atteso \"42\"", got)
	}

	if id, isID, err := ParseVMIDArg("01"); err != nil || !isID || id != 1 {
		t.Errorf("ParseVMIDArg(\"01\") = (%d, %v, %v), atteso (1, true, nil)", id, isID, err)
	}
	if _, isID, err := ParseVMIDArg("amd64"); err != nil || isID {
		t.Errorf("ParseVMIDArg(\"amd64\") doveva restituire isVMID=false, err=nil")
	}
	if _, isID, err := ParseVMIDArg("100"); !isID || err == nil {
		t.Errorf("ParseVMIDArg(\"100\") doveva restituire isVMID=true con errore fuori range")
	}
}

func TestAutoAssignRangesAndDuplicates(t *testing.T) {
	paths := setupTempLab(t)

	expectedFirst := []struct {
		arch    string
		profile string
		wantID  int
	}{
		{"x86_64", "eggs", 10},
		{"amd64", "test", 11},
		{"aarch64", "eggs", 20},
		{"loongarch64", "furnace", 30},
		{"riscv64", "test", 40},
	}

	for _, tc := range expectedFirst {
		id, err := AllocateVMID(paths, tc.arch, tc.profile, 0)
		if err != nil {
			t.Fatalf("AllocateVMID(%s, %s) fallito: %v", tc.arch, tc.profile, err)
		}
		if id != tc.wantID {
			t.Fatalf("AllocateVMID(%s, %s) = %d, atteso %d", tc.arch, tc.profile, id, tc.wantID)
		}
		canon := NormalizeArch(tc.arch)
		cfgPath := filepath.Join(paths.VMsDir, canon, tc.profile, "vm.yaml")
		if err := SaveVMConfig(cfgPath, VMConfig{VMID: id, Arch: canon, Profile: tc.profile}); err != nil {
			t.Fatalf("SaveVMConfig: %v", err)
		}
	}

	// VMID esplicito già usato deve fallire
	if _, err := AllocateVMID(paths, "amd64", "altro", 10); err == nil {
		t.Fatalf("atteso errore per VMID esplicito duplicato 10")
	}

	// Stessa coppia arch/profilo già esistente deve fallire
	if _, err := AllocateVMID(paths, "x86_64", "eggs", 0); err == nil {
		t.Fatalf("atteso errore per coppia arch/profilo duplicata")
	}

	// Risoluzione target sia per <vmid> ("01"/"10") sia per <arch> <profilo> con alias
	inst1, rem1, err := ResolveTarget(paths, []string{"30", "extra"})
	if err != nil || inst1.Arch != "loong64" || inst1.Profile != "furnace" || len(rem1) != 1 {
		t.Fatalf("ResolveTarget per vmid 30 non valido: inst=%+v rem=%v err=%v", inst1, rem1, err)
	}
	inst2, rem2, err := ResolveTarget(paths, []string{"loongarch64", "furnace"})
	if err != nil || inst2.VMID != 30 || len(rem2) != 0 {
		t.Fatalf("ResolveTarget per alias arch/profilo non valido: inst=%+v rem=%v err=%v", inst2, rem2, err)
	}

	// Verifica rilevamento VMID duplicati su disco in LoadAllVMs
	dupCfg := filepath.Join(paths.VMsDir, "riscv64", "conflitto", "vm.yaml")
	if err := SaveVMConfig(dupCfg, VMConfig{VMID: 10, Arch: "riscv64", Profile: "conflitto"}); err != nil {
		t.Fatalf("SaveVMConfig conflitto: %v", err)
	}
	if _, err := LoadAllVMs(paths); err == nil || !strings.Contains(err.Error(), "duplicato") {
		t.Fatalf("LoadAllVMs doveva rilevare il VMID duplicato, ottenuto: %v", err)
	}
}
