package main

import (
	"bytes"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

func fakeSetupPayload() fstest.MapFS {
	return fstest.MapFS{
		"payload/.gitkeep":                &fstest.MapFile{Data: nil},
		"payload/lab":                     &fstest.MapFile{Data: []byte("#!/bin/sh\necho lab-bin\n"), Mode: 0o755},
		"payload/archs/amd64/arch.yaml":   &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-x86_64\n"), Mode: 0o644},
		"payload/archs/arm64/arch.yaml":   &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-aarch64\n"), Mode: 0o644},
		"payload/archs/loong64/arch.yaml": &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-loongarch64\n"), Mode: 0o644},
		"payload/archs/riscv64/arch.yaml": &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-riscv64\n"), Mode: 0o644},
	}
}

func TestVersionAndHelpDoNotRequireRoot(t *testing.T) {
	env := defaultSetupEnv("lab-setup-amd64")
	env.geteuid = func() int { return 1000 }
	env.payloadFS = fakeSetupPayload()

	for _, arg := range []string{"--version", "version", "--help", "help"} {
		var out, errOut bytes.Buffer
		code := dispatch([]string{arg}, env, &out, &errOut)
		if code != 0 {
			t.Fatalf("arg %q: atteso codice 0, ottenuto %d (stderr: %s)", arg, code, errOut.String())
		}
	}
	for _, sh := range []string{"bash", "zsh", "fish"} {
		var out, errOut bytes.Buffer
		code := dispatch([]string{"completion", sh}, env, &out, &errOut)
		if code != 0 || out.Len() == 0 {
			t.Fatalf("completion %s su lab-setup: code=%d len=%d stderr=%s", sh, code, out.Len(), errOut.String())
		}
	}

	var out, errOut bytes.Buffer
	dispatch([]string{"--version"}, env, &out, &errOut)
	expectedArch := runtime.GOOS + "/" + runtime.GOARCH
	if !strings.Contains(out.String(), expectedArch) || !strings.Contains(out.String(), "complete") {
		t.Fatalf("output version inatteso: %q", out.String())
	}
}

func TestRequiresRootForInstallAndUninstall(t *testing.T) {
	env := defaultSetupEnv("lab-setup-amd64")
	env.geteuid = func() int { return 1000 }
	env.payloadFS = fakeSetupPayload()

	cases := [][]string{
		nil,
		{"uninstall"},
		{"uninstall", "--purge"},
		{"--uninstall"},
		{"--purge"},
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		code := dispatch(args, env, &out, &errOut)
		if code != 1 {
			t.Fatalf("args %v: atteso codice 1 da utente non-root, ottenuto %d", args, code)
		}
		if !strings.Contains(errOut.String(), "sudo ./lab-setup-amd64") {
			t.Fatalf("args %v: atteso suggerimento sudo ./lab-setup-amd64, ottenuto %q", args, errOut.String())
		}
	}
}

func TestMissingPayloadFailsCleanlyOnStub(t *testing.T) {
	tmpRoot := t.TempDir()
	env := defaultSetupEnv("lab-setup-amd64")
	env.geteuid = func() int { return 0 }
	env.rootDir = tmpRoot
	env.defaultPrefix = filepath.Join(tmpRoot, "usr/local/bin")
	env.fallbackPrefix = filepath.Join(tmpRoot, "usr/bin")
	env.payloadFS = fstest.MapFS{
		"payload/.gitkeep": &fstest.MapFile{Data: nil},
	}

	var out, errOut bytes.Buffer
	code := dispatch(nil, env, &out, &errOut)
	if code != 1 {
		t.Fatalf("atteso codice 1 su payload incompleto, ottenuto %d", code)
	}
	if !strings.Contains(errOut.String(), "payload incompleto") {
		t.Fatalf("atteso messaggio payload incompleto, ottenuto %q", errOut.String())
	}
}

func TestFullInstallUninstallAndPurgeSubcommandAndFlags(t *testing.T) {
	tmpRoot := t.TempDir()
	localBin := filepath.Join(tmpRoot, "usr/local/bin")
	usrBin := filepath.Join(tmpRoot, "usr/bin")
	pveISO := filepath.Join(tmpRoot, "var/lib/vz/template/iso")
	sharedISO := filepath.Join(pveISO, "egg-of-debian-amd64.iso")

	if err := os.MkdirAll(pveISO, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sharedISO, []byte("shared-proxmox-iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	env := setupEnv{
		progName:  "lab-setup-amd64",
		payloadFS: fakeSetupPayload(),
		geteuid:   func() int { return 0 },
		getenv: func(k string) string {
			if k == "SUDO_USER" {
				return "artisan"
			}
			return localBin
		},
		lookupUser: func(name string) (*user.User, error) {
			return &user.User{
				Username: "artisan",
				Uid:      "1000",
				Gid:      "1000",
				HomeDir:  filepath.Join(tmpRoot, "home/artisan"),
			}, nil
		},
		lookupUID:   user.LookupId,
		lookupGroup: user.LookupGroup,
		chown:       func(string, int, int) error { return nil },
		runInteractive: func(in io.Reader, out, errOut io.Writer, bin string, args ...string) error {
			return nil
		},
		stdin:          strings.NewReader(""),
		rootDir:        tmpRoot,
		defaultPrefix:  localBin,
		fallbackPrefix: usrBin,
		goos:           "linux",
		goarch:         "amd64",
		hostGoarch:     "amd64",
	}

	// 1. Installazione FHS completa
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"--no-prerequisites"}, env, &out, &errOut); code != 0 {
		t.Fatalf("install fallito con codice %d: %s", code, errOut.String())
	}

	if _, err := os.Stat(filepath.Join(localBin, "lab")); err != nil {
		t.Fatalf("binario lab non installato: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "usr/lib/penguins-lab/archs/riscv64/arch.yaml")); err != nil {
		t.Fatalf("archs/riscv64/arch.yaml non installato: %v", err)
	}

	// Popola una VM fittizia in /var/lib/penguins-lab/vms
	vmDisk := filepath.Join(tmpRoot, "var/lib/penguins-lab/vms/amd64/dev/disk.qcow2")
	if err := os.MkdirAll(filepath.Dir(vmDisk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vmDisk, []byte("qcow2"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Sottocomando `lab-setup-amd64 uninstall` conserva /var/lib/penguins-lab e /var/lib/vz/template/iso
	out.Reset()
	errOut.Reset()
	if code := dispatch([]string{"uninstall"}, env, &out, &errOut); code != 0 {
		t.Fatalf("uninstall fallito con codice %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(localBin, "lab")); !os.IsNotExist(err) {
		t.Fatalf("binario lab doveva essere rimosso")
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("uninstall senza --purge deve conservare %s: %v", vmDisk, err)
	}

	// 3. `lab-setup-amd64 uninstall --purge` senza --yes chiede conferma: 'n' annulla
	env.stdin = strings.NewReader("n\n")
	out.Reset()
	errOut.Reset()
	if code := dispatch([]string{"uninstall", "--purge"}, env, &out, &errOut); code != 1 {
		t.Fatalf("atteso codice 1 su --purge rifiutato, ottenuto %d", code)
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("--purge rifiutato non deve cancellare %s", vmDisk)
	}

	// 4. `lab-setup-amd64 uninstall --purge` con risposta 'y' rimuove /var/lib/penguins-lab ma MAI /var/lib/vz/template/iso
	env.stdin = strings.NewReader("y\n")
	out.Reset()
	errOut.Reset()
	if code := dispatch([]string{"uninstall", "--purge"}, env, &out, &errOut); code != 0 {
		t.Fatalf("uninstall --purge confermato fallito (%d): %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "var/lib/penguins-lab")); !os.IsNotExist(err) {
		t.Fatalf("/var/lib/penguins-lab doveva essere rimosso")
	}
	if _, err := os.Stat(sharedISO); err != nil {
		t.Fatalf("/var/lib/vz/template/iso non deve mai essere toccata: %v", err)
	}
}
