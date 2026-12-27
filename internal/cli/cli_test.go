package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func setupCLITestLab(t *testing.T) config.Paths {
	t.Helper()
	tmp := t.TempDir()
	paths := config.NewPaths(tmp)
	for _, d := range []string{paths.ArchsDir, paths.ProfilesDir, paths.VMsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	archs := map[string]string{
		"amd64":   "qemu_bin: qemu-system-x86_64\nmachine: q35\ncpu: max\nssh_port: 2267\nvnc_display: 4\nuefi_code: OVMF_CODE.fd\nuefi_vars_template: OVMF_VARS.fd\n",
		"riscv64": "qemu_bin: qemu-system-riscv64\nmachine: virt,acpi=off\ncpu: rv64\nssh_port: 2264\nvnc_display: 1\nuefi_code: RISCV_VIRT_CODE.fd\nuefi_vars_template: RISCV_VIRT_VARS.fd\n",
		"loong64": "qemu_bin: qemu-system-loongarch64\nmachine: virt\ncpu: la464\nssh_port: 2266\nvnc_display: 3\nuefi_code: LOONGARCH_VIRT_CODE.fd\nuefi_vars_template: LOONGARCH_VIRT_VARS.fd\n",
	}
	for name, body := range archs {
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
	}
	for name, body := range profs {
		if err := os.WriteFile(filepath.Join(paths.ProfilesDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := config.EnsureVM(paths, "amd64", "furnace", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := config.EnsureVM(paths, "riscv64", "test", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := config.EnsureVM(paths, "loong64", "furnace", 0); err != nil {
		t.Fatal(err)
	}
	return paths
}

func TestCLIResolutionByVMIDAndRetrocompatibility(t *testing.T) {
	paths := setupCLITestLab(t)
	if _, _, err := config.EnsureVM(paths, "amd64", "test", 5); err != nil {
		t.Fatal(err)
	}

	// 1. Start tramite vmid default amd64 ("10") + ISO
	opts, err := ResolveStartArgs(paths, []string{"10", "iso/debian-amd64.iso"}, "", 0)
	if err != nil {
		t.Fatalf("ResolveStartArgs('10') fallito: %v", err)
	}
	if opts.Arch != "amd64" || opts.Profile != "furnace" || opts.VMID != 10 || opts.ISOArg != "iso/debian-amd64.iso" {
		t.Fatalf("risoluzione start '10' inattesa: %+v", opts)
	}

	// 2. Start tramite vmid esplicito con o senza zero iniziale ("05" e "5")
	for _, tok := range []string{"05", "5"} {
		opts, err = ResolveStartArgs(paths, []string{tok}, "", 0)
		if err != nil || opts.Arch != "amd64" || opts.Profile != "test" || opts.VMID != 5 {
			t.Fatalf("risoluzione start %q inattesa: opts=%+v err=%v", tok, opts, err)
		}
	}

	// 3. Retrocompatibilità start <arch> <profilo> <iso>
	opts, err = ResolveStartArgs(paths, []string{"riscv64", "test", "live.iso"}, "", 0)
	if err != nil || opts.Arch != "riscv64" || opts.Profile != "test" || opts.ISOArg != "live.iso" {
		t.Fatalf("retrocompatibilità start <arch> <profilo> fallita: opts=%+v err=%v", opts, err)
	}

	// 4. Rifiuto vmid fuori range (100) o non esistente (15)
	if _, err := ResolveStartArgs(paths, []string{"100"}, "", 0); err == nil {
		t.Fatalf("atteso errore per vmid 100 fuori range")
	}
	if _, err := ResolveStartArgs(paths, []string{"15"}, "", 0); err == nil {
		t.Fatalf("atteso errore per vmid 15 non configurato")
	}

	// 5. Reset / destroy tramite vmid ("40") e tramite <arch> <profilo>
	arch, prof, err := ResolveResetArgs(paths, []string{"40"})
	if err != nil || arch != "riscv64" || prof != "test" {
		t.Fatalf("ResolveResetArgs('40') = (%s, %s, %v), atteso (riscv64, test, nil)", arch, prof, err)
	}
	arch, prof, err = ResolveResetArgs(paths, []string{"loong64", "furnace"})
	if err != nil || arch != "loong64" || prof != "furnace" {
		t.Fatalf("ResolveResetArgs('loong64', 'furnace') fallito: %s %s %v", arch, prof, err)
	}

	// 6. Logs tramite vmid ("30" -> loong64)
	logArch, err := ResolveLogsTarget(paths, "30")
	if err != nil || logArch != "loong64" {
		t.Fatalf("ResolveLogsTarget('30') = (%s, %v), atteso (loong64, nil)", logArch, err)
	}
}

func TestStatusOutputShowsTwoDigitVMIDColumn(t *testing.T) {
	paths := setupCLITestLab(t)

	var buf bytes.Buffer
	if err := printStatusTable(paths, &buf); err != nil {
		t.Fatalf("printStatusTable fallito: %v", err)
	}
	out := buf.String()
	for _, token := range []string{"VMID", "10", "30", "40", "amd64", "loong64", "riscv64"} {
		if !strings.Contains(out, token) {
			t.Fatalf("colonna o valore %q mancante in './lab status':\n%s", token, out)
		}
	}
}

func TestCobraCommandsByVMID(t *testing.T) {
	paths := setupCLITestLab(t)
	t.Setenv("PENGUINS_LAB_DIR", paths.LabDir)

	// Verifica `./lab stop 10` quando non attiva
	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"stop", "10"})
	if err := root.Execute(); err != nil {
		t.Fatalf("'lab stop 10' fallito: %v", err)
	}
	if !strings.Contains(out.String(), "vmid 10 - amd64/furnace") {
		t.Fatalf("output 'lab stop 10' inatteso:\n%s", out.String())
	}

	// Verifica `./lab destroy 40` (alias di reset su profilo test non protetto)
	out.Reset()
	root = NewRootCmd()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"destroy", "40"})
	if err := root.Execute(); err != nil {
		t.Fatalf("'lab destroy 40' fallito: %v", err)
	}
	if _, err := config.ResolveVMID(paths, 40); err == nil {
		t.Fatalf("la VM 40 doveva essere rimossa dopo 'lab destroy 40'")
	}
}
