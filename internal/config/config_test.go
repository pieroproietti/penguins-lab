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
			t.Fatalf("read real arch.yaml for %s: %v", arch, err)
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
			t.Errorf("NormalizeArch(%q) = %q, want %q", in, got, want)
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
			t.Fatalf("LoadArch(%q) unexpected error: %v", alias, err)
		}
		if cfg.Name != canonical {
			t.Errorf("LoadArch(%q).Name = %q, want %q", alias, cfg.Name, canonical)
		}
	}
}

func TestVMIDValidationAndFormatting(t *testing.T) {
	for _, valid := range []int{1, 9, 10, 49, 99} {
		if err := ValidateVMID(valid); err != nil {
			t.Errorf("ValidateVMID(%d) failed: %v", valid, err)
		}
	}
	for _, invalid := range []int{-10, 0, 100, 101, 999} {
		if err := ValidateVMID(invalid); err == nil {
			t.Errorf("ValidateVMID(%d) should have failed", invalid)
		}
	}

	if got := FormatVMID(1); got != "01" {
		t.Errorf("FormatVMID(1) = %q, want \"01\"", got)
	}
	if got := FormatVMID(42); got != "42" {
		t.Errorf("FormatVMID(42) = %q, want \"42\"", got)
	}

	if id, isID, err := ParseVMIDArg("01"); err != nil || !isID || id != 1 {
		t.Errorf("ParseVMIDArg(\"01\") = (%d, %v, %v), want (1, true, nil)", id, isID, err)
	}
	if _, isID, err := ParseVMIDArg("amd64"); err != nil || isID {
		t.Errorf("ParseVMIDArg(\"amd64\") should return isVMID=false, err=nil")
	}
	if _, isID, err := ParseVMIDArg("100"); !isID || err == nil {
		t.Errorf("ParseVMIDArg(\"100\") should return isVMID=true with out-of-range error")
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
			t.Fatalf("AllocateVMID(%s, %s) failed: %v", tc.arch, tc.profile, err)
		}
		if id != tc.wantID {
			t.Fatalf("AllocateVMID(%s, %s) = %d, want %d", tc.arch, tc.profile, id, tc.wantID)
		}
		canon := NormalizeArch(tc.arch)
		cfgPath := VMConfPath(paths, id)
		if err := SaveVMConfig(cfgPath, VMConfig{VMID: id, Arch: canon, Profile: tc.profile}); err != nil {
			t.Fatalf("SaveVMConfig: %v", err)
		}
	}

	// Already-used explicit VMID must fail
	if _, err := AllocateVMID(paths, "amd64", "other", 10); err == nil {
		t.Fatalf("expected error for duplicate explicit VMID 10")
	}

	// Existing arch/profile pair must fail
	if _, err := AllocateVMID(paths, "x86_64", "eggs", 0); err == nil {
		t.Fatalf("expected error for duplicate arch/profile pair")
	}

	// Target resolution both by <vmid> ("01"/"10") and by <arch> <profile> with aliases
	inst1, rem1, err := ResolveTarget(paths, []string{"30", "extra"})
	if err != nil || inst1.Arch != "loong64" || inst1.Profile != "furnace" || len(rem1) != 1 {
		t.Fatalf("invalid ResolveTarget for vmid 30: inst=%+v rem=%v err=%v", inst1, rem1, err)
	}
	inst2, rem2, err := ResolveTarget(paths, []string{"loongarch64", "furnace"})
	if err != nil || inst2.VMID != 30 || len(rem2) != 0 {
		t.Fatalf("invalid ResolveTarget for arch/profile alias: inst=%+v rem=%v err=%v", inst2, rem2, err)
	}

	// Check duplicate VMID detection in qemu-server (e.g. 01.conf and 1.conf present together)
	dupA := filepath.Join(paths.QemuServerDir, "1.conf")
	dupB := filepath.Join(paths.QemuServerDir, "01.conf")
	_ = os.WriteFile(dupA, []byte("arch: amd64\nname: one\n"), 0o644)
	_ = os.WriteFile(dupB, []byte("arch: amd64\nname: one-dup\n"), 0o644)
	if _, err := LoadAllVMs(paths); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("LoadAllVMs should detect duplicate VMID, got: %v", err)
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

	// 1. Standard FHS mode without /var/lib/vz/template/iso -> data in /var/lib/penguins-lab, fallback ISO in /var/lib/penguins-lab/iso
	p1, err := ResolvePathsWith(ResolveOptions{
		CWD:             emptyCWD,
		UserHomeDir:     userHome,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatalf("ResolvePathsWith FHS without pveISO failed: %v", err)
	}
	if p1.LabDir != sysData ||
		p1.QemuServerDir != filepath.Join(sysData, "qemu-server") ||
		p1.VMsDir != filepath.Join(sysData, "vms") ||
		p1.RunDir != filepath.Join(sysData, "run") ||
		p1.ArchsDir != filepath.Join(sysStatic, "archs") ||
		p1.RuntimeDir != filepath.Join(sysStatic, "runtime") ||
		p1.ISODir != filepath.Join(sysData, "iso") {
		t.Fatalf("unexpected initial FHS paths: %+v", p1)
	}

	// 2. FHS mode with readable /var/lib/vz/template/iso -> always uses /var/lib/vz/template/iso and /var/lib/penguins-lab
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
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatalf("ResolvePathsWith full FHS failed: %v", err)
	}
	if p2.LabDir != sysData || p2.ISODir != pveISO || p2.ArchsDir != filepath.Join(sysStatic, "archs") {
		t.Fatalf("unexpected installed FHS paths: %+v", p2)
	}

	// 3. Even if CWD has local folders (archs/vms/iso), without --home the FHS layout always takes precedence
	cwdWithLocalDirs := filepath.Join(tmp, "some-repo-cwd")
	for _, sub := range []string{"archs", "vms", "iso"} {
		if err := os.MkdirAll(filepath.Join(cwdWithLocalDirs, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pFHSFromRepo, err := ResolvePathsWith(ResolveOptions{
		CWD:             cwdWithLocalDirs,
		UserHomeDir:     userHome,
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
		t.Fatalf("without --home the FHS layout must always apply, got: %+v", pFHSFromRepo)
	}

	// 4. --home and PENGUINS_LAB_HOME (precedence: --home > PENGUINS_LAB_HOME > FHS)
	envHome := filepath.Join(tmp, "env-home")
	flagHome := filepath.Join(tmp, "flag-home")
	if err := os.MkdirAll(envHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(flagHome, 0o755); err != nil {
		t.Fatal(err)
	}

	// Without archs/iso/runtime inside flagHome -> data in flagHome, static assets in sysStatic, ISOs in pveISO
	pHomeSplit, err := ResolvePathsWith(ResolveOptions{
		HomeFlag:        flagHome,
		EnvHome:         envHome,
		CWD:             cwdWithLocalDirs,
		UserHomeDir:     userHome,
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
		t.Fatalf("unexpected --home without static subfolders: %+v", pHomeSplit)
	}

	// With iso/, archs/, runtime/ inside envHome (and without --home) -> overrides those as well
	for _, sub := range []string{"iso", "archs", "runtime"} {
		if err := os.MkdirAll(filepath.Join(envHome, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pEnvFull, err := ResolvePathsWith(ResolveOptions{
		EnvHome:         envHome,
		CWD:             cwdWithLocalDirs,
		UserHomeDir:     userHome,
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
		t.Fatalf("unexpected full PENGUINS_LAB_HOME: %+v", pEnvFull)
	}

	// 5. PENGUINS_LAB_ISO_DIR always overrides the ISO directory
	forcedISO := filepath.Join(tmp, "forced-iso")
	pForcedISO, err := ResolvePathsWith(ResolveOptions{
		EnvHome:         envHome,
		EnvISODir:       forcedISO,
		CWD:             cwdWithLocalDirs,
		UserHomeDir:     userHome,
		SystemStaticDir: sysStatic,
		SystemDataDir:   sysData,
		ProxmoxISODir:   pveISO,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pForcedISO.ISODir != forcedISO {
		t.Fatalf("PENGUINS_LAB_ISO_DIR not applied: got %q, want %q", pForcedISO.ISODir, forcedISO)
	}
}

func TestPVEConfAlphabeticalSerializationAndParsing(t *testing.T) {
	if DefaultDiskSize != "16G" {
		t.Fatalf("DefaultDiskSize = %q, want \"16G\"", DefaultDiskSize)
	}
	cfg := VMConfig{
		VMID:    30,
		Arch:    "loongarch64",
		Profile: "furnace",
		SMP:     4,
		RAM:     "4G",
	}
	serialized, err := FormatPVEConf(cfg)
	if err != nil {
		t.Fatalf("FormatPVEConf failed: %v", err)
	}

	// Verify strict alphabetical key ordering and absence of default ssh_port/spice_port
	var keys []string
	for _, line := range strings.Split(strings.TrimSpace(serialized), "\n") {
		k, _, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("line missing ':': %q", line)
		}
		keys = append(keys, strings.TrimSpace(k))
	}
	wantKeys := []string{
		"arch", "bios", "boot", "cores", "cpu", "ide2", "memory",
		"name", "net0", "ostype", "scsi0", "scsihw", "sockets", "vga",
	}
	if strings.Join(keys, ",") != strings.Join(wantKeys, ",") {
		t.Fatalf("<vmid>.conf keys not sorted or unexpected:\n got: %v\nwant: %v\nraw:\n%s", keys, wantKeys, serialized)
	}
	if !strings.Contains(serialized, "ide2: none,media=cdrom\n") {
		t.Errorf("expected 'ide2: none,media=cdrom', got:\n%s", serialized)
	}
	if !strings.Contains(serialized, "memory: 4096\n") {
		t.Errorf("expected 'memory: 4096', got:\n%s", serialized)
	}
	if !strings.Contains(serialized, "scsi0: vms/30/disk.qcow2,size=16G\n") {
		t.Errorf("expected 'scsi0: vms/30/disk.qcow2,size=16G', got:\n%s", serialized)
	}

	// With custom ports and attached ISO -> ssh_port, spice_port, and ide2 with <iso>,media=cdrom
	cfgCustom := cfg
	cfgCustom.ISO = "iso/egg-loong64.iso"
	cfgCustom.SSHPort = 2299
	cfgCustom.SpicePort = 5999
	withCustom, err := FormatPVEConf(cfgCustom)
	if err != nil {
		t.Fatalf("FormatPVEConf custom failed: %v", err)
	}
	if !strings.Contains(withCustom, "ide2: iso/egg-loong64.iso,media=cdrom\n") ||
		!strings.Contains(withCustom, "spice_port: 5999\n") ||
		!strings.Contains(withCustom, "ssh_port: 2299\n") {
		t.Fatalf("unexpected custom port/ISO serialization:\n%s", withCustom)
	}

	// Parsing with # comments, empty lines, Proxmox local: storage prefix, and [PENDING] section
	rawPVE := `
# Proxmox VE-style RISC-V VM configuration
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
		t.Fatalf("ParsePVEConf failed: %v", err)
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
		t.Fatalf("unexpected ParsePVEConf fields: %+v", parsed)
	}
}
