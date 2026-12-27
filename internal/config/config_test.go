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

func TestResolvePathsFHSAndPrecedence(t *testing.T) {
	tmp := t.TempDir()

	sysStatic := filepath.Join(tmp, "usr-lib-penguins-lab")
	sysData := filepath.Join(tmp, "var-lib-penguins-lab")
	pveISO := filepath.Join(tmp, "var-lib-vz-template-iso")
	userHome := filepath.Join(tmp, "home-artisan")
	emptyCWD := filepath.Join(tmp, "empty-cwd")

	for _, d := range []string{
		filepath.Join(sysStatic, "archs"),
		filepath.Join(sysStatic, "runtime"),
		userHome,
		emptyCWD,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	nonRootUID := 1000

	// 1. Modalità installata non-root senza /var/lib/penguins-lab e senza /var/lib/vz/template/iso
	p1, err := ResolvePathsWith(ResolveOptions{
		CWD:             emptyCWD,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatalf("ResolvePathsWith fallback utente fallito: %v", err)
	}
	wantUserLab := filepath.Join(userHome, ".local", "share", "penguins-lab")
	if p1.LabDir != wantUserLab ||
		p1.VMsDir != filepath.Join(wantUserLab, "vms") ||
		p1.RunDir != filepath.Join(wantUserLab, "run") ||
		p1.ArchsDir != filepath.Join(sysStatic, "archs") ||
		p1.RuntimeDir != filepath.Join(sysStatic, "runtime") ||
		p1.ISODir != filepath.Join(wantUserLab, "iso") {
		t.Fatalf("percorsi fallback utente inattesi: %+v", p1)
	}

	// 2. Modalità installata con /var/lib/vz/template/iso leggibile e /var/lib/penguins-lab scrivibile
	if err := os.MkdirAll(pveISO, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sysData, "vms"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sysData, "run"), 0o755); err != nil {
		t.Fatal(err)
	}

	p2, err := ResolvePathsWith(ResolveOptions{
		CWD:             emptyCWD,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatalf("ResolvePathsWith sysData scrivibile fallito: %v", err)
	}
	if p2.LabDir != sysData || p2.ISODir != pveISO || p2.ArchsDir != filepath.Join(sysStatic, "archs") {
		t.Fatalf("percorsi installati FHS inattesi: %+v", p2)
	}

	// 2b. Se /var/lib/penguins-lab non è scrivibile per un utente non-root -> fallback su ~/.local/share/penguins-lab
	if os.Geteuid() != 0 {
		if err := os.Chmod(sysData, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(sysData, 0o755) })

		pRO, err := ResolvePathsWith(ResolveOptions{
			CWD:             emptyCWD,
			UserHomeDir:     userHome,
			EUID:            &nonRootUID,
			SystemStaticDir: sysStatic,
			SystemDataDir:   sysData,
			ProxmoxISODir:   pveISO,
		})
		if err != nil {
			t.Fatalf("ResolvePathsWith sysData read-only fallito: %v", err)
		}
		if pRO.LabDir != wantUserLab || pRO.ISODir != pveISO {
			t.Fatalf("atteso fallback su %s con ISODir=%s, ottenuto: %+v", wantUserLab, pveISO, pRO)
		}
		_ = os.Chmod(sysData, 0o755)
	}

	// 3. Modalità dev/locale: ./archs/ presente, ./iso/ assente o vuota -> usa PVE ISO se leggibile
	devDir := filepath.Join(tmp, "dev-repo")
	if err := os.MkdirAll(filepath.Join(devDir, "archs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devDir, "iso"), 0o755); err != nil {
		t.Fatal(err)
	}
	pDevEmptyISO, err := ResolvePathsWith(ResolveOptions{
		CWD:             devDir,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pDevEmptyISO.LabDir != devDir || pDevEmptyISO.ArchsDir != filepath.Join(devDir, "archs") || pDevEmptyISO.ISODir != pveISO {
		t.Fatalf("modalità dev con ./iso vuota inattesa: %+v", pDevEmptyISO)
	}

	// Se ./iso/ contiene un file -> preferisce ./iso/ locale rispetto a /var/lib/vz/template/iso
	if err := os.WriteFile(filepath.Join(devDir, "iso", "local.iso"), []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	pDevLocalISO, err := ResolvePathsWith(ResolveOptions{
		CWD:             devDir,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pDevLocalISO.ISODir != filepath.Join(devDir, "iso") {
		t.Fatalf("attesa ./iso locale non vuota, ottenuto: %s", pDevLocalISO.ISODir)
	}

	// Modalità dev/locale con sola ./vms/ (senza ./archs/) -> dati in ., archs da /usr/lib/penguins-lab/archs
	localVMsOnly := filepath.Join(tmp, "local-vms-only")
	if err := os.MkdirAll(filepath.Join(localVMsOnly, "vms"), 0o755); err != nil {
		t.Fatal(err)
	}
	pLocalVMs, err := ResolvePathsWith(ResolveOptions{
		CWD:             localVMsOnly,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pLocalVMs.LabDir != localVMsOnly || pLocalVMs.ArchsDir != filepath.Join(sysStatic, "archs") {
		t.Fatalf("modalità locale con sola ./vms inattesa: %+v", pLocalVMs)
	}

	// 4. --home e PENGUINS_LAB_HOME (con precedenza --home > PENGUINS_LAB_HOME > dev)
	envHome := filepath.Join(tmp, "env-home")
	flagHome := filepath.Join(tmp, "flag-home")
	if err := os.MkdirAll(envHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(flagHome, 0o755); err != nil {
		t.Fatal(err)
	}

	// Senza archs/iso/runtime dentro flagHome -> dati in flagHome, statici in sysStatic, ISO in pveISO
	pHomeSplit, err := ResolvePathsWith(ResolveOptions{
		HomeFlag:        flagHome,
		EnvHome:         envHome,
		CWD:             devDir,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pHomeSplit.LabDir != flagHome ||
		pHomeSplit.ArchsDir != filepath.Join(sysStatic, "archs") ||
		pHomeSplit.RuntimeDir != filepath.Join(sysStatic, "runtime") ||
		pHomeSplit.ISODir != pveISO {
		t.Fatalf("--home senza sottocartelle statiche inatteso: %+v", pHomeSplit)
	}

	// Con iso/, archs/, runtime/ presenti in envHome (e senza --home) -> sovrascrive anche quelli
	for _, sub := range []string{"iso", "archs", "runtime"} {
		if err := os.MkdirAll(filepath.Join(envHome, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pEnvFull, err := ResolvePathsWith(ResolveOptions{
		EnvHome:         envHome,
		CWD:             devDir,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pEnvFull.LabDir != envHome ||
		pEnvFull.ArchsDir != filepath.Join(envHome, "archs") ||
		pEnvFull.RuntimeDir != filepath.Join(envHome, "runtime") ||
		pEnvFull.ISODir != filepath.Join(envHome, "iso") {
		t.Fatalf("PENGUINS_LAB_HOME completo inatteso: %+v", pEnvFull)
	}

	// 5. PENGUINS_LAB_ISO_DIR forza sempre la directory delle ISO
	forcedISO := filepath.Join(tmp, "forced-iso")
	pForcedISO, err := ResolvePathsWith(ResolveOptions{
		EnvHome:         envHome,
		EnvISODir:       forcedISO,
		CWD:             devDir,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pForcedISO.ISODir != forcedISO {
		t.Fatalf("PENGUINS_LAB_ISO_DIR non applicato: ottenuto %q, atteso %q", pForcedISO.ISODir, forcedISO)
	}
}
