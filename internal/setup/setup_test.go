package setup

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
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

func TestProxmoxGuardBlocksAptInstall(t *testing.T) {
	paths, osRel, kvmDev := setupTempLabForSetup(t)
	cmdCalled := false
	rootUID := 0

	var out bytes.Buffer
	err := Run(paths, Options{
		HostArch:  "amd64",
		OSRelease: osRel,
		KVMPath:   kvmDev,
		AssumeYes: true,
		EUID:      &rootUID,
		PkgChecker: func(pkg string) bool {
			return pkg == "pve-qemu-kvm"
		},
		RunCmd: func(name string, args []string, _ io.Reader, _, _ io.Writer) error {
			cmdCalled = true
			return nil
		},
	}, strings.NewReader(""), &out, &out)

	if err != nil {
		t.Fatalf("Run su Proxmox ha restituito errore: %v", err)
	}
	if cmdCalled {
		t.Fatalf("apt-get NON deve mai essere invocato su host Proxmox VE")
	}
	if !strings.Contains(out.String(), "Proxmox VE") {
		t.Errorf("output privo dell'avviso Proxmox VE: %s", out.String())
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
