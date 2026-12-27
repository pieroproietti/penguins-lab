package setup

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func setupTempLabForSetup(t *testing.T) (config.Paths, string, string) {
	t.Helper()
	root := t.TempDir()
	paths := config.NewPaths(root)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("lettura arch.yaml per %s: %v", arch, err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}

	osRel := filepath.Join(root, "os-release")
	_ = os.WriteFile(osRel, []byte("PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n"), 0o644)

	kvmDev := filepath.Join(root, "kvm")
	_ = os.WriteFile(kvmDev, []byte{}, 0o660)

	return paths, osRel, kvmDev
}

func TestProxmoxGuardBlocksAptInstallAndExtractsIsolatedRuntime(t *testing.T) {
	paths, osRel, kvmDev := setupTempLabForSetup(t)
	rootUID := 0

	var downloadDirs []string
	var executed []string

	fakeLook := func(file string) (string, error) {
		return "/usr/bin/" + file, nil
	}

	var out bytes.Buffer
	err := Run(paths, Options{
		Archs:     []string{"riscv64"},
		HostArch:  "amd64",
		OSRelease: osRel,
		KVMPath:   kvmDev,
		EUID:      &rootUID,
		LookPath:  fakeLook,
		PkgChecker: func(pkg string) bool {
			return pkg == "pve-qemu-kvm" || pkg == "qemu-server"
		},
		DepResolver: func(pkgs []string, isSatisfied func(string) bool) ([]string, error) {
			res := append([]string(nil), pkgs...)
			if !isSatisfied("libcapstone5") {
				res = append(res, "libcapstone5")
			}
			return res, nil
		},
		RunCmdInDir: func(dir, name string, args []string, _ io.Reader, _, _ io.Writer) error {
			executed = append(executed, name+" "+strings.Join(args, " "))
			if name == "apt-get" && slices.Contains(args, "install") {
				t.Fatalf("apt-get install NON deve MAI essere invocato su host Proxmox VE: %v", args)
			}
			if name == "apt-get" && len(args) == 2 && args[0] == "download" {
				downloadDirs = append(downloadDirs, dir)
				pkg := args[1]
				debFile := filepath.Join(dir, pkg+"_1.0_amd64.deb")
				return os.WriteFile(debFile, []byte("fake-deb-"+pkg), 0o644)
			}
			return nil
		},
		RunCmd: func(name string, args []string, _ io.Reader, _, _ io.Writer) error {
			executed = append(executed, name+" "+strings.Join(args, " "))
			if name == "apt-get" && slices.Contains(args, "install") {
				t.Fatalf("apt-get install NON deve MAI essere invocato su host Proxmox VE: %v", args)
			}
			if name == "dpkg-deb" && len(args) == 3 && args[0] == "-x" {
				debBase := filepath.Base(args[1])
				dest := args[2]
				switch {
				case strings.HasPrefix(debBase, "qemu-system-riscv_"):
					bin := filepath.Join(dest, "usr", "bin", "qemu-system-riscv64")
					_ = os.MkdirAll(filepath.Dir(bin), 0o700)
					_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700)
					share := filepath.Join(dest, "usr", "share", "qemu")
					_ = os.MkdirAll(share, 0o700)
					// Simula un symlink assoluto interno al .deb per verificare la conversione relativa
					_ = os.Symlink("/usr/lib/riscv64-linux-gnu/opensbi/generic/fw_dynamic.bin",
						filepath.Join(share, "opensbi-riscv64-generic-fw_dynamic.bin"))
				case strings.HasPrefix(debBase, "qemu-efi-riscv64_"):
					fwDir := filepath.Join(dest, "usr", "share", "qemu-efi-riscv64")
					_ = os.MkdirAll(fwDir, 0o700)
					_ = os.WriteFile(filepath.Join(fwDir, "RISCV_VIRT_CODE.fd"), []byte("CODE"), 0o600)
					_ = os.WriteFile(filepath.Join(fwDir, "RISCV_VIRT_VARS.fd"), []byte("VARS"), 0o600)
				case strings.HasPrefix(debBase, "opensbi_"):
					sbi := filepath.Join(dest, "usr", "lib", "riscv64-linux-gnu", "opensbi", "generic", "fw_dynamic.bin")
					_ = os.MkdirAll(filepath.Dir(sbi), 0o700)
					_ = os.WriteFile(sbi, []byte("OPENSBI"), 0o600)
				case strings.HasPrefix(debBase, "qemu-system-modules-spice_"):
					modDir := filepath.Join(dest, "usr", "lib", "x86_64-linux-gnu", "qemu")
					_ = os.MkdirAll(modDir, 0o700)
					_ = os.WriteFile(filepath.Join(modDir, "ui-spice-core.so"), []byte("SO"), 0o600)
					_ = os.WriteFile(filepath.Join(modDir, "chardev-spice.so"), []byte("SO"), 0o600)
				case strings.HasPrefix(debBase, "libcapstone5_"):
					libDir := filepath.Join(dest, "usr", "lib", "x86_64-linux-gnu")
					_ = os.MkdirAll(libDir, 0o700)
					_ = os.WriteFile(filepath.Join(libDir, "libcapstone.so.5"), []byte("LIB"), 0o600)
				}
			}
			return nil
		},
	}, strings.NewReader(""), &out, &out)

	if err != nil {
		t.Fatalf("Run su Proxmox ha restituito errore: %v\nOutput:\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Proxmox VE") {
		t.Errorf("output privo dell'avviso guardia Proxmox VE:\n%s", out.String())
	}
	if len(downloadDirs) == 0 {
		t.Fatalf("atteso almeno un download .deb in directory temporanea")
	}

	// Verifica rimozione directory temporanea .deb al termine
	for _, d := range downloadDirs {
		if _, stErr := os.Stat(d); !os.IsNotExist(stErr) {
			t.Fatalf("la directory temporanea %s doveva essere rimossa al termine", d)
		}
	}

	// Verifica che non siano stati richiesti pacchetti client host (openssh-client / virt-viewer) nel runtime
	for _, cmd := range executed {
		if strings.Contains(cmd, "virt-viewer") || strings.Contains(cmd, "openssh-client") {
			t.Errorf("pacchetto client host non doveva essere scaricato nel runtime isolato: %s", cmd)
		}
	}

	// Verifica permessi leggibili/eseguibili anche per utente non-root (SUDO_USER)
	binInfo, err := os.Stat(filepath.Join(paths.RuntimeDir, "usr", "bin", "qemu-system-riscv64"))
	if err != nil || binInfo.Mode().Perm() != 0o755 {
		t.Fatalf("binario estratto deve avere permessi 0755: info=%v err=%v", binInfo, err)
	}
	fwInfo, err := os.Stat(filepath.Join(paths.RuntimeDir, "usr", "share", "qemu-efi-riscv64", "RISCV_VIRT_CODE.fd"))
	if err != nil || fwInfo.Mode().Perm() != 0o644 {
		t.Fatalf("firmware estratto deve avere permessi 0644: info=%v err=%v", fwInfo, err)
	}
	libInfo, err := os.Stat(filepath.Join(paths.RuntimeDir, "usr", "lib", "x86_64-linux-gnu", "libcapstone.so.5"))
	if err != nil || libInfo.Mode().Perm() != 0o755 {
		t.Fatalf("libreria condivisa estratta deve avere permessi 0755: info=%v err=%v", libInfo, err)
	}

	// Verifica che il symlink assoluto interno sia stato convertito in relativo al runtime
	linkTarget, err := os.Readlink(filepath.Join(paths.RuntimeDir, "usr", "share", "qemu", "opensbi-riscv64-generic-fw_dynamic.bin"))
	if err != nil || filepath.IsAbs(linkTarget) {
		t.Fatalf("atteso symlink relativo nel runtime isolato, ottenuto %q (err=%v)", linkTarget, err)
	}

	// Verifica che vm.ResolveRuntime trovi il runtime appena estratto
	riscvCfg, err := config.LoadArch(paths, "riscv64")
	if err != nil {
		t.Fatal(err)
	}
	rt, ok := vm.ResolveRuntime(paths, riscvCfg)
	if !ok || rt.Source != "local" {
		t.Fatalf("vm.ResolveRuntime doveva risolvere il runtime estratto: ok=%v rt=%+v", ok, rt)
	}

	// Seconda esecuzione idempotente: non deve riscaricare nulla
	executed = nil
	out.Reset()
	err = Run(paths, Options{
		Archs:     []string{"riscv64"},
		HostArch:  "amd64",
		OSRelease: osRel,
		KVMPath:   kvmDev,
		EUID:      &rootUID,
		LookPath:  fakeLook,
		PkgChecker: func(pkg string) bool {
			return pkg == "pve-qemu-kvm"
		},
		RunCmdInDir: func(dir, name string, args []string, _ io.Reader, _, _ io.Writer) error {
			executed = append(executed, name+" "+strings.Join(args, " "))
			return nil
		},
		RunCmd: func(name string, args []string, _ io.Reader, _, _ io.Writer) error {
			executed = append(executed, name+" "+strings.Join(args, " "))
			return nil
		},
	}, strings.NewReader(""), &out, &out)
	if err != nil {
		t.Fatalf("seconda esecuzione Run fallita: %v", err)
	}
	if len(executed) != 0 {
		t.Fatalf("seconda esecuzione su runtime già popolato non doveva eseguire comandi, eseguiti: %v", executed)
	}
}

func TestProxmoxGuardCheckOnlyAndTempCleanupOnError(t *testing.T) {
	paths, osRel, kvmDev := setupTempLabForSetup(t)
	rootUID := 0

	// 1. --check su Proxmox VE non invoca alcun comando
	cmdCalled := false
	var out bytes.Buffer
	err := Run(paths, Options{
		Archs:     []string{"loong64"},
		CheckOnly: true,
		HostArch:  "amd64",
		OSRelease: osRel,
		KVMPath:   kvmDev,
		EUID:      &rootUID,
		PkgChecker: func(pkg string) bool {
			return pkg == "qemu-server"
		},
		RunCmd: func(name string, args []string, _ io.Reader, _, _ io.Writer) error {
			cmdCalled = true
			return nil
		},
	}, strings.NewReader(""), &out, &out)
	if err != nil {
		t.Fatalf("Run --check su Proxmox fallito: %v", err)
	}
	if cmdCalled {
		t.Fatalf("--check non deve eseguire alcun comando esterno")
	}

	// 2. Errore durante apt-get download -> la directory temporanea viene comunque rimossa (defer os.RemoveAll)
	var capturedTmp string
	err = Run(paths, Options{
		Archs:     []string{"loong64"},
		HostArch:  "amd64",
		OSRelease: osRel,
		KVMPath:   kvmDev,
		EUID:      &rootUID,
		LookPath:  func(file string) (string, error) { return "/usr/bin/" + file, nil },
		PkgChecker: func(pkg string) bool {
			return pkg == "pve-qemu-kvm"
		},
		RunCmdInDir: func(dir, name string, args []string, _ io.Reader, _, _ io.Writer) error {
			capturedTmp = dir
			_ = os.WriteFile(filepath.Join(dir, "partial.deb"), []byte("x"), 0o644)
			return errors.New("errore rete simulato")
		},
	}, strings.NewReader(""), &out, &out)
	if err == nil {
		t.Fatalf("atteso errore su fallimento apt-get download")
	}
	if capturedTmp == "" {
		t.Fatalf("directory temporanea non catturata")
	}
	if _, stErr := os.Stat(capturedTmp); !os.IsNotExist(stErr) {
		t.Fatalf("la directory temporanea %s doveva essere rimossa anche in caso di errore", capturedTmp)
	}
}

func TestExpandMissingDepsBFSAndAptCacheParser(t *testing.T) {
	mockCache := map[string]string{
		"qemu-system-riscv": `qemu-system-riscv
  Depends: libc6
  Depends: libcapstone5
  Depends: qemu-system-common
  Depends: opensbi
`,
		"qemu-system-modules-spice": `qemu-system-modules-spice
  Depends: libspice-server1
  Depends: qemu-system-modules-opengl
  Depends: <qemu-system-any>
    qemu-system-arm
    qemu-system-riscv
    qemu-system-x86
`,
		"qemu-system-common": `qemu-system-common
  |Depends: debconf
  Depends: <debconf-2.0>
    cdebconf
    debconf
  Depends: libbrlapi0.8
`,
	}

	installedOnHost := map[string]bool{
		"libc6":            true,
		"libspice-server1": true,
		"debconf":          true,
		"pve-qemu-kvm":     true,
	}

	got, err := expandMissingDepsBFS(
		[]string{"qemu-system-riscv", "qemu-system-modules-spice"},
		func(pkg string) bool { return installedOnHost[pkg] },
		func(pkgs []string) (string, error) {
			var b strings.Builder
			for _, p := range pkgs {
				b.WriteString(mockCache[p])
			}
			return b.String(), nil
		},
	)
	if err != nil {
		t.Fatalf("expandMissingDepsBFS fallito: %v", err)
	}

	want := []string{
		"qemu-system-riscv",
		"qemu-system-modules-spice",
		"libcapstone5",
		"qemu-system-common",
		"opensbi",
		"qemu-system-modules-opengl",
		"libbrlapi0.8",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("chiusura dipendenze inattesa:\n got: %v\nwant: %v", got, want)
	}
}

func TestDebianInspectNoGUIAndAptInstall(t *testing.T) {
	paths, osRel, kvmDev := setupTempLabForSetup(t)

	installed := map[string]bool{
		"qemu-utils":                true,
		"qemu-system-data":          true,
		"qemu-system-modules-spice": true,
		"openssh-client":            true,
	}

	rep, err := Inspect(paths, Options{
		Archs:      []string{"amd64"},
		NoGUI:      true,
		HostArch:   "amd64",
		OSRelease:  osRel,
		KVMPath:    kvmDev,
		PkgChecker: func(pkg string) bool { return installed[pkg] },
	})
	if err != nil {
		t.Fatalf("Inspect fallito: %v", err)
	}
	for _, p := range rep.Packages {
		if p.Name == "virt-viewer" {
			t.Errorf("virt-viewer non deve essere richiesto con --no-gui")
		}
	}
	if !slices.Equal(rep.MissingPkgs, []string{"qemu-system-x86", "ovmf"}) {
		t.Fatalf("pacchetti mancanti inattesi: %v", rep.MissingPkgs)
	}

	var executed []string
	rootUID := 0
	var out bytes.Buffer
	err = Run(paths, Options{
		Archs:      []string{"amd64"},
		NoGUI:      true,
		AssumeYes:  true,
		HostArch:   "amd64",
		OSRelease:  osRel,
		KVMPath:    kvmDev,
		EUID:       &rootUID,
		PkgChecker: func(pkg string) bool { return installed[pkg] },
		LookPath:   func(file string) (string, error) { return "/usr/bin/" + file, nil },
		RunCmd: func(name string, args []string, _ io.Reader, _, _ io.Writer) error {
			executed = append(executed, name+" "+strings.Join(args, " "))
			return nil
		},
	}, strings.NewReader(""), &out, &out)
	if err != nil {
		t.Fatalf("Run apt-get fallito: %v", err)
	}
	if len(executed) != 2 || executed[0] != "apt-get update" || executed[1] != "apt-get install -y qemu-system-x86 ovmf" {
		t.Fatalf("comandi apt eseguiti inattesi: %v", executed)
	}
}
