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
		"payload/labdaemon":               &fstest.MapFile{Data: []byte("#!/bin/sh\necho labdaemon-bin\n"), Mode: 0o755},
		"payload/labproxy":                &fstest.MapFile{Data: []byte("#!/bin/sh\necho labproxy-bin\n"), Mode: 0o755},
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
			t.Fatalf("arg %q: expected exit code 0, got %d (stderr: %s)", arg, code, errOut.String())
		}
	}
	for _, sh := range []string{"bash", "zsh", "fish"} {
		var out, errOut bytes.Buffer
		code := dispatch([]string{"completion", sh}, env, &out, &errOut)
		if code != 0 || out.Len() == 0 {
			t.Fatalf("completion %s on lab-setup: code=%d len=%d stderr=%s", sh, code, out.Len(), errOut.String())
		}
	}

	var out, errOut bytes.Buffer
	dispatch([]string{"--version"}, env, &out, &errOut)
	expectedArch := runtime.GOOS + "/" + runtime.GOARCH
	if !strings.Contains(out.String(), expectedArch) || !strings.Contains(out.String(), "complete") {
		t.Fatalf("unexpected version output: %q", out.String())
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
			t.Fatalf("args %v: expected exit code 1 for non-root user, got %d", args, code)
		}
		if !strings.Contains(errOut.String(), "sudo ./lab-setup-amd64") {
			t.Fatalf("args %v: expected sudo ./lab-setup-amd64 suggestion, got %q", args, errOut.String())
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
		t.Fatalf("expected exit code 1 on incomplete payload, got %d", code)
	}
	if !strings.Contains(errOut.String(), "incomplete payload") {
		t.Fatalf("expected incomplete payload message, got %q", errOut.String())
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

	// 1. Full FHS installation
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"--no-prerequisites"}, env, &out, &errOut); code != 0 {
		t.Fatalf("install failed with exit code %d: %s", code, errOut.String())
	}

	for _, binName := range []string{"lab", "labdaemon", "labproxy"} {
		if _, err := os.Stat(filepath.Join(localBin, binName)); err != nil {
			t.Fatalf("%s binary not installed: %v", binName, err)
		}
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "usr/lib/penguins-lab/archs/riscv64/arch.yaml")); err != nil {
		t.Fatalf("archs/riscv64/arch.yaml not installed: %v", err)
	}

	// Populate a dummy VM in /var/lib/penguins-lab/vms
	vmDisk := filepath.Join(tmpRoot, "var/lib/penguins-lab/vms/amd64/dev/disk.qcow2")
	if err := os.MkdirAll(filepath.Dir(vmDisk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vmDisk, []byte("qcow2"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Subcommand `lab-setup-amd64 uninstall` preserves /var/lib/penguins-lab and /var/lib/vz/template/iso
	out.Reset()
	errOut.Reset()
	if code := dispatch([]string{"uninstall"}, env, &out, &errOut); code != 0 {
		t.Fatalf("uninstall failed with exit code %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(localBin, "lab")); !os.IsNotExist(err) {
		t.Fatalf("lab binary should have been removed")
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("uninstall without --purge must preserve %s: %v", vmDisk, err)
	}

	// 3. `lab-setup-amd64 uninstall --purge` without --yes prompts for confirmation: 'n' aborts
	env.stdin = strings.NewReader("n\n")
	out.Reset()
	errOut.Reset()
	if code := dispatch([]string{"uninstall", "--purge"}, env, &out, &errOut); code != 1 {
		t.Fatalf("expected exit code 1 on declined --purge, got %d", code)
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("declined --purge must not delete %s", vmDisk)
	}

	// 4. `lab-setup-amd64 uninstall --purge` with 'y' removes /var/lib/penguins-lab but NEVER /var/lib/vz/template/iso
	env.stdin = strings.NewReader("y\n")
	out.Reset()
	errOut.Reset()
	if code := dispatch([]string{"uninstall", "--purge"}, env, &out, &errOut); code != 0 {
		t.Fatalf("confirmed uninstall --purge failed (%d): %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "var/lib/penguins-lab")); !os.IsNotExist(err) {
		t.Fatalf("/var/lib/penguins-lab should have been removed")
	}
	if _, err := os.Stat(sharedISO); err != nil {
		t.Fatalf("/var/lib/vz/template/iso must never be touched: %v", err)
	}
}
