package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTempLab(t *testing.T) Paths {
	t.Helper()
	tmp := t.TempDir()
	paths := NewPaths(tmp)
	for _, d := range []string{paths.ArchsDir, paths.ProfilesDir, paths.VMsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Copia configurazioni minime per tutte le architetture più un'architettura custom di fallback
	archSpecs := map[string]string{
		"amd64":   "qemu_bin: qemu-system-x86_64\nmachine: q35\ncpu: max\nssh_port: 2267\nvnc_display: 4\nuefi_code: OVMF_CODE.fd\nuefi_vars_template: OVMF_VARS.fd\n",
		"arm64":   "qemu_bin: qemu-system-aarch64\nmachine: virt\ncpu: cortex-a72\nssh_port: 2265\nvnc_display: 2\nuefi_code: AAVMF_CODE.fd\nuefi_vars_template: AAVMF_VARS.fd\n",
		"riscv64": "qemu_bin: qemu-system-riscv64\nmachine: virt,acpi=off\ncpu: rv64\nssh_port: 2264\nvnc_display: 1\nuefi_code: RISCV_VIRT_CODE.fd\nuefi_vars_template: RISCV_VIRT_VARS.fd\n",
		"loong64": "qemu_bin: qemu-system-loongarch64\nmachine: virt\ncpu: la464\nssh_port: 2266\nvnc_display: 3\nuefi_code: LOONGARCH_VIRT_CODE.fd\nuefi_vars_template: LOONGARCH_VIRT_VARS.fd\n",
		"ppc64el": "qemu_bin: qemu-system-ppc64\nmachine: pseries\ncpu: POWER9\nssh_port: 2268\nvnc_display: 5\nuefi_code: SLOF.fd\nuefi_vars_template: SLOF_VARS.fd\n",
	}
	for name, body := range archSpecs {
		dir := filepath.Join(paths.ArchsDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "arch.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	profs := map[string]string{
		"default.yaml": "smp: 4\nram: 4G\ndisk_size: 32G\n",
		"furnace.yaml": "auto_create: false\nprotect_reset: true\n",
		"test.yaml":    "auto_create: true\nprotect_reset: false\n",
		"extra.yaml":   "auto_create: true\nprotect_reset: false\n",
	}
	for name, body := range profs {
		if err := os.WriteFile(filepath.Join(paths.ProfilesDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

func TestValidateFormatAndParseVMID(t *testing.T) {
	for _, valid := range []int{1, 9, 19, 20, 40, 60, 80, 99} {
		if err := ValidateVMID(valid); err != nil {
			t.Fatalf("atteso vmid %d valido, ottenuto errore: %v", valid, err)
		}
	}
	for _, invalid := range []int{-5, 0, 100, 101, 250} {
		if err := ValidateVMID(invalid); err == nil {
			t.Fatalf("atteso errore per vmid fuori range %d", invalid)
		}
	}

	if got := FormatVMID(1); got != "01" {
		t.Fatalf("atteso '01', ottenuto %q", got)
	}
	if got := FormatVMID(40); got != "40" {
		t.Fatalf("atteso '40', ottenuto %q", got)
	}
	if got := FormatVMID(0); got != "-" {
		t.Fatalf("atteso '-', ottenuto %q", got)
	}

	// Test zeri iniziali (inclusi 08 e 09 per verificare base 10 e non ottale)
	cases := []struct {
		arg    string
		wantID int
	}{
		{"1", 1},
		{"01", 1},
		{"08", 8},
		{"09", 9},
		{"40", 40},
		{"60", 60},
		{"99", 99},
	}
	for _, tc := range cases {
		id, isVMID, err := ParseVMIDArg(tc.arg)
		if err != nil || !isVMID || id != tc.wantID {
			t.Fatalf("ParseVMIDArg(%q) = (%d, %v, %v), atteso (%d, true, nil)", tc.arg, id, isVMID, err, tc.wantID)
		}
	}

	// Numeri fuori range devono essere riconosciuti come tentativi di VMID non validi
	for _, bad := range []string{"0", "00", "-1", "100", "105"} {
		_, isVMID, err := ParseVMIDArg(bad)
		if !isVMID || err == nil {
			t.Fatalf("ParseVMIDArg(%q) doveva fallire come vmid fuori range: isVMID=%v err=%v", bad, isVMID, err)
		}
	}

	// Nomi di architetture non devono essere trattati come VMID
	for _, arch := range []string{"amd64", "x86_64", "arm64", "riscv64", "loong64", "loongarch64", "all"} {
		_, isVMID, err := ParseVMIDArg(arch)
		if isVMID || err != nil {
			t.Fatalf("ParseVMIDArg(%q) non doveva essere numerico: isVMID=%v err=%v", arch, isVMID, err)
		}
	}
}

func TestAutoAssignmentRangesAndGapReuse(t *testing.T) {
	paths := setupTempLab(t)

	// Verifica il primo ID assegnato per ciascuna fascia d'architettura
	expected := []struct {
		arch    string
		profile string
		wantID  int
	}{
		{"amd64", "furnace", 10},
		{"amd64", "test", 11},
		{"arm64", "furnace", 20},
		{"loong64", "furnace", 30},
		{"riscv64", "furnace", 40},
		{"riscv64", "test", 41},
		{"ppc64el", "furnace", 50},
	}

	for _, exp := range expected {
		inst, changed, err := EnsureVM(paths, exp.arch, exp.profile, 0)
		if err != nil {
			t.Fatalf("EnsureVM(%s, %s) fallito: %v", exp.arch, exp.profile, err)
		}
		if !changed || inst.VMID != exp.wantID {
			t.Fatalf("EnsureVM(%s, %s) -> vmid=%d changed=%v, atteso vmid=%d changed=true",
				exp.arch, exp.profile, inst.VMID, changed, exp.wantID)
		}
		if _, err := os.Stat(inst.ConfigPath); err != nil {
			t.Fatalf("file vm.yaml non salvato in %s: %v", inst.ConfigPath, err)
		}
	}

	// Verifica normalizzazione alias sui range VMID
	if minID, maxID := ArchVMIDRange("loongarch64"); minID != 30 || maxID != 39 {
		t.Fatalf("ArchVMIDRange('loongarch64') = (%d, %d), atteso (30, 39)", minID, maxID)
	}

	// Richiamare EnsureVM su una VM esistente deve mantenere invariato il suo VMID
	same, changed, err := EnsureVM(paths, "riscv64", "furnace", 0)
	if err != nil || changed || same.VMID != 40 {
		t.Fatalf("EnsureVM idempotente fallito: same=%+v changed=%v err=%v", same, changed, err)
	}

	// Se la VM 10 viene rimossa mentre la 11 resta attiva, una nuova VM amd64 deve riutilizzare 10 (primo libero)
	if err := os.RemoveAll(filepath.Join(paths.VMsDir, "amd64", "furnace")); err != nil {
		t.Fatal(err)
	}
	reused, changed, err := EnsureVM(paths, "amd64", "extra", 0)
	if err != nil {
		t.Fatalf("EnsureVM su slot liberato fallito: %v", err)
	}
	if !changed || reused.VMID != 10 {
		t.Fatalf("atteso riuso del primo ID libero 10 nel range amd64, ottenuto %d", reused.VMID)
	}

	// Risoluzione tramite ResolveVMID
	got, err := ResolveVMID(paths, 10)
	if err != nil || got.Arch != "amd64" || got.Profile != "extra" {
		t.Fatalf("ResolveVMID(10) inatteso: got=%+v err=%v", got, err)
	}
}

func TestDuplicateAndOutOfRangeDetection(t *testing.T) {
	paths := setupTempLab(t)

	if _, _, err := EnsureVM(paths, "amd64", "furnace", 5); err != nil {
		t.Fatalf("assegnazione esplicita vmid 5 fallita: %v", err)
	}

	// Tentativo di assegnare lo stesso vmid 5 a un'altra VM (anche di architettura diversa)
	if _, _, err := EnsureVM(paths, "riscv64", "test", 5); err == nil || !strings.Contains(err.Error(), "già utilizzato") {
		t.Fatalf("atteso errore di vmid duplicato per vmid 5, ottenuto: %v", err)
	}

	// Tentativo di assegnare un vmid fuori range (100)
	if _, _, err := EnsureVM(paths, "amd64", "test", 100); err == nil {
		t.Fatalf("atteso errore per vmid 100 fuori range 1-99")
	}

	// Duplicato forzato manualmente su disco tra due file vm.yaml
	dupCfg := VMConfigPath(paths, "loong64", "test")
	if err := SaveVMConfig(dupCfg, VMConfig{VMID: 5, Arch: "loong64", Profile: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAllVMs(paths); err == nil || !strings.Contains(err.Error(), "duplicato") {
		t.Fatalf("LoadAllVMs doveva rilevare il vmid duplicato su disco, ottenuto: %v", err)
	}
}

func TestProfileInvalidVMIDRejected(t *testing.T) {
	paths := setupTempLab(t)
	badProf := filepath.Join(paths.ProfilesDir, "bad.yaml")
	if err := os.WriteFile(badProf, []byte("vmid: 120\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProfile(paths, "bad"); err == nil {
		t.Fatalf("LoadProfile doveva rifiutare vmid: 120 fuori range 1-99")
	}
}
