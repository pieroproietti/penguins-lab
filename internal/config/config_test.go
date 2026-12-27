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
		cfgPath := VMConfPath(paths, id)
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

	// Verifica rilevamento VMID duplicati in qemu-server (es. 01.conf e 1.conf presenti insieme)
	dupA := filepath.Join(paths.QemuServerDir, "1.conf")
	dupB := filepath.Join(paths.QemuServerDir, "01.conf")
	_ = os.WriteFile(dupA, []byte("arch: amd64\nname: one\n"), 0o644)
	_ = os.WriteFile(dupB, []byte("arch: amd64\nname: one-dup\n"), 0o644)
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

	// 3. Anche se CWD contiene cartelle locali (archs/vms/iso), senza --home vale sempre lo schema FHS
	cwdWithLocalDirs := filepath.Join(tmp, "some-repo-cwd")
	for _, sub := range []string{"archs", "vms", "iso"} {
		if err := os.MkdirAll(filepath.Join(cwdWithLocalDirs, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pFHSFromRepo, err := ResolvePathsWith(ResolveOptions{
		CWD:             cwdWithLocalDirs,
		UserHomeDir:     userHome,
		EUID:            &nonRootUID,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pFHSFromRepo.LabDir != sysData ||
		pFHSFromRepo.ArchsDir != filepath.Join(sysStatic, "archs") ||
		pFHSFromRepo.ISODir != pveISO {
		t.Fatalf("senza --home deve valere sempre lo schema FHS, ottenuto: %+v", pFHSFromRepo)
	}

	// 4. --home e PENGUINS_LAB_HOME (con precedenza --home > PENGUINS_LAB_HOME > FHS)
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
		CWD:             cwdWithLocalDirs,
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
		CWD:             cwdWithLocalDirs,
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
		CWD:             cwdWithLocalDirs,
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

func TestPVEConfAlphabeticalSerializationAndParsing(t *testing.T) {
	cfg := VMConfig{
		VMID:     30,
		Arch:     "loongarch64",
		Profile:  "furnace",
		SMP:      4,
		RAM:      "4G",
		DiskSize: "32G",
	}
	serialized, err := FormatPVEConf(cfg)
	if err != nil {
		t.Fatalf("FormatPVEConf fallito: %v", err)
	}

	// Verifica ordine alfabetico rigoroso delle chiavi e assenza di ssh_port/spice_port di default
	var keys []string
	for _, line := range strings.Split(strings.TrimSpace(serialized), "\n") {
		k, _, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("riga priva di ':': %q", line)
		}
		keys = append(keys, strings.TrimSpace(k))
	}
	wantKeys := []string{
		"arch", "bios", "boot", "cores", "cpu", "ide2", "memory",
		"name", "net0", "ostype", "scsi0", "scsihw", "sockets", "vga",
	}
	if strings.Join(keys, ",") != strings.Join(wantKeys, ",") {
		t.Fatalf("chiavi <vmid>.conf non ordinate o inattese:\n got: %v\nwant: %v\nraw:\n%s", keys, wantKeys, serialized)
	}
	if !strings.Contains(serialized, "ide2: none,media=cdrom\n") {
		t.Errorf("atteso 'ide2: none,media=cdrom', ottenuto:\n%s", serialized)
	}
	if !strings.Contains(serialized, "memory: 4096\n") {
		t.Errorf("atteso 'memory: 4096', ottenuto:\n%s", serialized)
	}
	if !strings.Contains(serialized, "scsi0: vms/30/disk.qcow2,size=32G\n") {
		t.Errorf("atteso 'scsi0: vms/30/disk.qcow2,size=32G', ottenuto:\n%s", serialized)
	}

	// Con porte personalizzate e ISO collegata -> ssh_port, spice_port e ide2 con <iso>,media=cdrom
	cfgCustom := cfg
	cfgCustom.ISO = "iso/egg-loong64.iso"
	cfgCustom.SSHPort = 2299
	cfgCustom.SpicePort = 5999
	withCustom, err := FormatPVEConf(cfgCustom)
	if err != nil {
		t.Fatalf("FormatPVEConf custom fallito: %v", err)
	}
	if !strings.Contains(withCustom, "ide2: iso/egg-loong64.iso,media=cdrom\n") ||
		!strings.Contains(withCustom, "spice_port: 5999\n") ||
		!strings.Contains(withCustom, "ssh_port: 2299\n") {
		t.Fatalf("serializzazione porte/ISO custom inattesa:\n%s", withCustom)
	}

	// Parsing con commenti #, righe vuote, storage prefix Proxmox local: e sezione [PENDING]
	rawPVE := `
# Configurazione VM RISC-V in stile Proxmox VE
arch: riscv64
bios: ovmf
boot: order=scsi0;ide2
cores: 2
cpu: cputype=rv64
ide2: local:iso/egg-riscv64.iso,media=cdrom
memory: 2048
name: trixie-rv

net0: virtio,mode=user
ostype: l26
scsi0: vms/42/disk.qcow2,size=64G
scsihw: virtio-scsi-pci
sockets: 2
spice_port: 5988
ssh_port: 2288
vga: virtio

[PENDING]
memory: 8192
`
	parsed, err := ParsePVEConf(42, []byte(rawPVE))
	if err != nil {
		t.Fatalf("ParsePVEConf fallito: %v", err)
	}
	if parsed.Arch != "riscv64" ||
		parsed.Profile != "trixie-rv" ||
		parsed.Cores != 2 ||
		parsed.Sockets != 2 ||
		parsed.SMP != 4 ||
		parsed.MemoryMB != 2048 ||
		parsed.RAM != "2G" ||
		parsed.CPU != "rv64" ||
		parsed.ISO != "iso/egg-riscv64.iso" ||
		parsed.DiskSize != "64G" ||
		parsed.DisplayDevice != "virtio-gpu-pci" ||
		parsed.SSHPort != 2288 ||
		parsed.SpicePort != 5988 {
		t.Fatalf("ParsePVEConf campi inattesi: %+v", parsed)
	}
}
