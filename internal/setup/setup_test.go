package setup

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func repoRoot(t *testing.T) config.Paths {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("impossibile determinare il percorso del test")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return config.NewPaths(root)
}

func writeFakeOSRelease(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInspectMissingPackagesAndInstallOnlyMissing(t *testing.T) {
	paths := repoRoot(t)
	osRel := writeFakeOSRelease(t, "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n")
	fakeKVM := filepath.Join(t.TempDir(), "kvm")
	if err := os.WriteFile(fakeKVM, []byte{}, 0o660); err != nil {
		t.Fatal(err)
	}

	installed := map[string]bool{
		"openssh-client":            true,
		"qemu-utils":                true,
		"qemu-system-data":          true,
		"qemu-system-modules-spice": true,
		"virt-viewer":               true,
	}

	euid := 1000
	var executed [][]string

	opts := Options{
		Archs:     []string{"amd64"},
		OSRelease: osRel,
		KVMPath:   fakeKVM,
		EUID:      &euid,
		PkgChecker: func(pkg string) bool {
			return installed[pkg]
		},
		LookPath: func(file string) (string, error) {
			return "/usr/bin/" + file, nil
		},
		RunCmd: func(name string, args []string, in io.Reader, out, errOut io.Writer) error {
			executed = append(executed, append([]string{name}, args...))
			return nil
		},
	}

	rep, err := Inspect(paths, opts)
	if err != nil {
		t.Fatalf("Inspect fallito: %v", err)
	}
	if !rep.IsDebianLike || rep.IsProxmox {
		t.Fatalf("rilevamento OS inatteso: %+v", rep)
	}
	if !slices.Equal(rep.MissingPkgs, []string{"qemu-system-x86", "ovmf"}) {
		t.Fatalf("attesi solo [qemu-system-x86 ovmf] mancanti, ottenuti: %v", rep.MissingPkgs)
	}
	if !rep.KVM.Exists || !rep.KVM.ReadWrite {
		t.Fatalf("atteso fake /dev/kvm accessibile: %+v", rep.KVM)
	}

	var out bytes.Buffer
	if err := Run(paths, opts, strings.NewReader("y\n"), &out, &out); err != nil {
		t.Fatalf("Run fallito: %v", err)
	}

	if len(executed) != 2 {
		t.Fatalf("attesi 2 comandi (update + install), eseguiti: %v", executed)
	}
	if !slices.Equal(executed[0], []string{"sudo", "apt-get", "update"}) {
		t.Fatalf("comando update inatteso: %v", executed[0])
	}
	if !slices.Equal(executed[1], []string{"sudo", "apt-get", "install", "-y", "qemu-system-x86", "ovmf"}) {
		t.Fatalf("comando install inatteso (deve installare solo i mancanti): %v", executed[1])
	}
}

func TestAssumeYesAndNoGUI(t *testing.T) {
	paths := repoRoot(t)
	osRel := writeFakeOSRelease(t, "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n")
	euid := 1000
	var executed [][]string

	opts := Options{
		Archs:     []string{"x86_64"},
		AssumeYes: true,
		NoGUI:     true,
		OSRelease: osRel,
		KVMPath:   filepath.Join(t.TempDir(), "no-kvm"),
		EUID:      &euid,
		PkgChecker: func(pkg string) bool {
			if pkg == "pve-qemu-kvm" || pkg == "proxmox-ve" || pkg == "qemu-server" {
				return false
			}
			return pkg != "ovmf"
		},
		LookPath: func(file string) (string, error) {
			return "/usr/bin/" + file, nil
		},
		RunCmd: func(name string, args []string, in io.Reader, out, errOut io.Writer) error {
			executed = append(executed, append([]string{name}, args...))
			return nil
		},
	}

	rep, err := Inspect(paths, opts)
	if err != nil {
		t.Fatalf("Inspect con alias x86_64 fallito: %v", err)
	}
	for _, p := range rep.Packages {
		if p.Name == "virt-viewer" {
			t.Fatalf("virt-viewer non deve essere richiesto con --no-gui")
		}
	}

	var out bytes.Buffer
	if err := Run(paths, opts, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("Run -y fallito: %v", err)
	}
	if len(executed) != 2 || !slices.Equal(executed[1], []string{"sudo", "apt-get", "install", "-y", "ovmf"}) {
		t.Fatalf("attesa installazione automatica del solo pacchetto 'ovmf', ottenuto: %v", executed)
	}
}

func TestProxmoxSafetyGuard(t *testing.T) {
	paths := repoRoot(t)
	osRel := writeFakeOSRelease(t, "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n")
	euid := 0
	called := false

	opts := Options{
		AssumeYes: true,
		OSRelease: osRel,
		KVMPath:   filepath.Join(t.TempDir(), "no-kvm"),
		EUID:      &euid,
		PkgChecker: func(pkg string) bool {
			return pkg == "qemu-server"
		},
		RunCmd: func(name string, args []string, in io.Reader, out, errOut io.Writer) error {
			called = true
			return nil
		},
	}

	var out bytes.Buffer
	if err := Run(paths, opts, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("Run su Proxmox non deve restituire errore fatale: %v", err)
	}
	if called {
		t.Fatalf("apt-get NON deve essere eseguito su un host Proxmox VE")
	}
	if !strings.Contains(out.String(), "Proxmox VE") {
		t.Fatalf("atteso avviso Proxmox VE nell'output:\n%s", out.String())
	}
}

func TestSetupMultiArchHosts(t *testing.T) {
	paths := repoRoot(t)
	osRel := writeFakeOSRelease(t, "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n")
	euid := 1000

	cases := []struct {
		hostInput     string
		wantHost      string
		wantNativePkg string
		wantKVMHint   string
	}{
		{"amd64", "amd64", "qemu-system-x86", "VT-x/AMD-V"},
		{"arm64", "arm64", "qemu-system-arm", "EL2/VHE"},
		{"riscv64", "riscv64", "qemu-system-riscv", "Hypervisor (H)"},
		{"loongarch64", "loong64", "qemu-system-misc", "LVZ"},
	}

	for _, tc := range cases {
		opts := Options{
			Archs:     []string{"all"},
			CheckOnly: true,
			NoGUI:     true,
			HostArch:  tc.hostInput,
			OSRelease: osRel,
			KVMPath:   filepath.Join(t.TempDir(), "missing-kvm"),
			EUID:      &euid,
			PkgChecker: func(pkg string) bool {
				return false
			},
			LookPath: func(file string) (string, error) {
				return "/usr/bin/" + file, nil
			},
		}

		rep, err := Inspect(paths, opts)
		if err != nil {
			t.Fatalf("Inspect su host %s fallito: %v", tc.hostInput, err)
		}
		if rep.HostArch != tc.wantHost {
			t.Fatalf("HostArch = %q, atteso %q", rep.HostArch, tc.wantHost)
		}

		foundNative := false
		for _, p := range rep.Packages {
			if !strings.HasPrefix(p.Name, "qemu-system-") || p.Name == "qemu-system-data" || p.Name == "qemu-system-modules-spice" {
				continue
			}
			if p.Name == tc.wantNativePkg {
				foundNative = true
				if !strings.Contains(p.Description, "KVM nativo su host "+tc.wantHost) {
					t.Fatalf("pacchetto nativo %s su host %s privo di nota KVM nativo: %q", p.Name, tc.wantHost, p.Description)
				}
			} else if !strings.Contains(p.Description, "emulazione TCG") {
				t.Fatalf("pacchetto non nativo %s su host %s doveva indicare TCG: %q", p.Name, tc.wantHost, p.Description)
			}
		}
		if !foundNative {
			t.Fatalf("pacchetto nativo %s non trovato nel report per host %s", tc.wantNativePkg, tc.wantHost)
		}

		var out bytes.Buffer
		if err := Run(paths, opts, strings.NewReader(""), &out, &out); err != nil {
			t.Fatalf("Run --check su host %s fallito: %v", tc.hostInput, err)
		}
		if !strings.Contains(out.String(), tc.wantKVMHint) {
			t.Fatalf("atteso suggerimento KVM specifico %q per host %s nell'output:\n%s", tc.wantKVMHint, tc.wantHost, out.String())
		}

		// Verifica anche il selettore 'host' ('./lab setup host')
		hostOnlyOpts := opts
		hostOnlyOpts.Archs = []string{"host"}
		hostRep, err := Inspect(paths, hostOnlyOpts)
		if err != nil {
			t.Fatalf("Inspect 'host' su %s fallito: %v", tc.hostInput, err)
		}
		if !slices.Equal(hostRep.Archs, []string{tc.wantHost}) {
			t.Fatalf("selettore 'host' su %s ha risolto %v, atteso [%s]", tc.hostInput, hostRep.Archs, tc.wantHost)
		}
	}
}
