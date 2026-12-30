package install

import (
	"bytes"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func fakeLabPayload(withRuntime bool) fstest.MapFS {
	m := fstest.MapFS{
		"payload/.gitkeep":                &fstest.MapFile{Data: nil},
		"payload/lab":                     &fstest.MapFile{Data: []byte("#!/bin/sh\necho lab-binary\n"), Mode: 0o755},
		"payload/labdaemon":               &fstest.MapFile{Data: []byte("#!/bin/sh\necho labdaemon-binary\n"), Mode: 0o755},
		"payload/labproxy":                &fstest.MapFile{Data: []byte("#!/bin/sh\necho labproxy-binary\n"), Mode: 0o755},
		"payload/archs/amd64/arch.yaml":   &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-x86_64\n"), Mode: 0o644},
		"payload/archs/arm64/arch.yaml":   &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-aarch64\n"), Mode: 0o644},
		"payload/archs/loong64/arch.yaml": &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-loongarch64\n"), Mode: 0o644},
		"payload/archs/riscv64/arch.yaml": &fstest.MapFile{Data: []byte("qemu_bin: qemu-system-riscv64\n"), Mode: 0o644},
	}
	if withRuntime {
		m["payload/runtime/usr/bin/qemu-system-loongarch64"] = &fstest.MapFile{Data: []byte("#!/bin/sh\n"), Mode: 0o755}
		m["payload/runtime/usr/share/qemu-efi-loongarch64/QEMU_EFI.fd"] = &fstest.MapFile{Data: []byte("uefi-fw"), Mode: 0o644}
	}
	return m
}

func TestInstallAndUninstallLifecycleWithProxmoxISOGuard(t *testing.T) {
	tmpRoot := t.TempDir()
	localBin := filepath.Join(tmpRoot, "usr/local/bin")
	usrBin := filepath.Join(tmpRoot, "usr/bin")

	// Simulate pre-existing /var/lib/vz/template/iso with a shared Proxmox VE ISO and /usr/share/fish present
	pveISO := filepath.Join(tmpRoot, "var/lib/vz/template/iso")
	if err := os.MkdirAll(pveISO, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmpRoot, "usr/share/fish"), 0o755); err != nil {
		t.Fatal(err)
	}
	sharedISO := filepath.Join(pveISO, "egg-of-debian-trixie-amd64.iso")
	if err := os.WriteFile(sharedISO, []byte("iso-data-never-delete"), 0o644); err != nil {
		t.Fatal(err)
	}

	type chownCall struct {
		path string
		uid  int
		gid  int
	}
	var chowns []chownCall

	var out, errOut bytes.Buffer
	err := Install(InstallOptions{
		PayloadFS:       fakeLabPayload(true),
		TargetPrefix:    localBin,
		FallbackPrefix:  usrBin,
		RootDir:         tmpRoot,
		AppVersion:      "v26.12.27",
		GOOS:            "linux",
		GOARCH:          "amd64",
		HostGOARCH:      "amd64",
		NoPrerequisites: true,
		Geteuid:         func() int { return 0 },
		Getenv: func(k string) string {
			if k == "SUDO_USER" {
				return "artisan"
			}
			return localBin
		},
		LookupUser: func(name string) (*user.User, error) {
			if name == "artisan" {
				return &user.User{
					Username: "artisan",
					Uid:      "1000",
					Gid:      "1000",
					HomeDir:  filepath.Join(tmpRoot, "home/artisan"),
				}, nil
			}
			return nil, user.UnknownUserError(name)
		},
		LookupGroup: func(name string) (*user.Group, error) {
			if name == "www-data" {
				return &user.Group{Name: "www-data", Gid: "33"}, nil
			}
			return nil, user.UnknownGroupError(name)
		},
		Chown: func(p string, uid, gid int) error {
			chowns = append(chowns, chownCall{path: p, uid: uid, gid: gid})
			return nil
		},
	}, &out, &errOut)
	if err != nil {
		t.Fatalf("Install failed: %v (stderr: %s)", err, errOut.String())
	}

	// Verify /usr/local/bin/{lab,labdaemon,labproxy} binaries with 0755 permissions and systemd units
	binPath := filepath.Join(localBin, "lab")
	for _, bName := range []string{"lab", "labdaemon", "labproxy"} {
		bp := filepath.Join(localBin, bName)
		info, statErr := os.Stat(bp)
		if statErr != nil {
			t.Fatalf("binary %s not installed: %v", bp, statErr)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("binary %s permissions = %o, want 0755", bp, info.Mode().Perm())
		}
	}

	daemonUnit, err := os.ReadFile(filepath.Join(tmpRoot, "usr/lib/systemd/system/labdaemon.service"))
	if err != nil || !strings.Contains(string(daemonUnit), "User=root\n") || !strings.Contains(string(daemonUnit), "127.0.0.1:7085") {
		t.Fatalf("unexpected labdaemon.service: err=%v\n%s", err, string(daemonUnit))
	}
	proxyUnit, err := os.ReadFile(filepath.Join(tmpRoot, "usr/lib/systemd/system/labproxy.service"))
	if err != nil || !strings.Contains(string(proxyUnit), "User=www-data\n") || !strings.Contains(string(proxyUnit), "After=network.target labdaemon.service") || !strings.Contains(string(proxyUnit), "0.0.0.0:7006") {
		t.Fatalf("unexpected labproxy.service: err=%v\n%s", err, string(proxyUnit))
	}

	// Verify /usr/lib/penguins-lab/archs, runtime, and system completions (bash, zsh, fish)
	for _, rel := range []string{
		"usr/lib/penguins-lab/archs/amd64/arch.yaml",
		"usr/lib/penguins-lab/archs/loong64/arch.yaml",
		"usr/lib/penguins-lab/runtime/usr/bin/qemu-system-loongarch64",
		"usr/lib/penguins-lab/runtime/usr/share/qemu-efi-loongarch64/QEMU_EFI.fd",
		"usr/share/bash-completion/completions/lab",
		"usr/local/share/zsh/site-functions/_lab",
		"usr/share/fish/vendor_completions.d/lab.fish",
	} {
		p := filepath.Join(tmpRoot, rel)
		st, statErr := os.Stat(p)
		if statErr != nil {
			t.Fatalf("missing static asset %s: %v", p, statErr)
		}
		if strings.Contains(rel, "runtime/usr/bin/") && st.Mode().Perm() != 0o755 {
			t.Fatalf("runtime binary %s permissions = %o, want 0755", p, st.Mode().Perm())
		}
	}

	// Verify /var/lib/penguins-lab/{qemu-server,vms,run} chowned to SUDO_USER (1000:1000) with mode 0775,
	// and /var/lib/penguins-lab/ssl chowned to root:www-data (0:33) with mode 0750
	stateDir := filepath.Join(tmpRoot, "var/lib/penguins-lab")
	sslDir := filepath.Join(stateDir, "ssl")
	if len(chowns) != 5 {
		t.Fatalf("expected 5 chown calls for stateDir/qemu-server/vms/run + ssl (pveISO already exists), got %d: %+v", len(chowns), chowns)
	}
	foundSSLChown := false
	for _, c := range chowns {
		if c.path == sslDir {
			foundSSLChown = true
			if c.uid != 0 || c.gid != 33 {
				t.Fatalf("unexpected chown for %s: %d:%d, want 0:33 (root:www-data)", c.path, c.uid, c.gid)
			}
			continue
		}
		if c.uid != 1000 || c.gid != 1000 {
			t.Fatalf("unexpected chown for %s: %d:%d", c.path, c.uid, c.gid)
		}
	}
	if !foundSSLChown {
		t.Fatalf("expected chown call on %s", sslDir)
	}
	for _, sub := range []string{"", "qemu-server", "vms", "run", "ssl"} {
		st, statErr := os.Stat(filepath.Join(stateDir, sub))
		if statErr != nil {
			t.Fatalf("missing state directory: %v", statErr)
		}
		wantPerm := os.FileMode(0o775)
		switch sub {
		case "run":
			wantPerm = 0o700
		case "ssl":
			wantPerm = 0o750
		}
		if st.Mode().Perm() != wantPerm {
			t.Fatalf("permissions on %s = %o, want %04o", filepath.Join(stateDir, sub), st.Mode().Perm(), wantPerm)
		}
	}

	// Simulate a created VM in /var/lib/penguins-lab/vms and user data in ~/.local/share/penguins-lab
	vmDisk := filepath.Join(stateDir, "vms/amd64/eggs/disk.qcow2")
	if err := os.MkdirAll(filepath.Dir(vmDisk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vmDisk, []byte("qcow2-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	userData := filepath.Join(tmpRoot, "home/artisan/.local/share/penguins-lab")
	if err := os.MkdirAll(filepath.Join(userData, "vms"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Standard uninstall (without --purge): removes /usr/local/bin/lab and /usr/lib/penguins-lab,
	//    PRESERVES /var/lib/penguins-lab, ~/.local/share/penguins-lab, and /var/lib/vz/template/iso.
	out.Reset()
	err = Uninstall(UninstallOptions{
		TargetPrefix:   localBin,
		FallbackPrefix: usrBin,
		RootDir:        tmpRoot,
		Purge:          false,
	}, strings.NewReader(""), &out)
	if err != nil {
		t.Fatalf("standard Uninstall failed: %v", err)
	}
	for _, removedPath := range []string{
		binPath,
		filepath.Join(localBin, "labdaemon"),
		filepath.Join(localBin, "labproxy"),
		filepath.Join(tmpRoot, "usr/lib/systemd/system/labdaemon.service"),
		filepath.Join(tmpRoot, "usr/lib/systemd/system/labproxy.service"),
	} {
		if _, err := os.Stat(removedPath); !os.IsNotExist(err) {
			t.Fatalf("%s should have been removed by Uninstall", removedPath)
		}
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "usr/lib/penguins-lab")); !os.IsNotExist(err) {
		t.Fatalf("/usr/lib/penguins-lab should have been removed")
	}
	for _, compRel := range []string{
		"usr/share/bash-completion/completions/lab",
		"usr/local/share/zsh/site-functions/_lab",
		"usr/share/fish/vendor_completions.d/lab.fish",
	} {
		if _, err := os.Stat(filepath.Join(tmpRoot, compRel)); !os.IsNotExist(err) {
			t.Fatalf("completion %s should have been removed by Uninstall", compRel)
		}
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("Uninstall without --purge MUST NOT remove %s: %v", vmDisk, err)
	}
	if _, err := os.Stat(userData); err != nil {
		t.Fatalf("Uninstall without --purge MUST NOT remove %s: %v", userData, err)
	}
	if _, err := os.Stat(sharedISO); err != nil {
		t.Fatalf("shared ISO %s must remain intact: %v", sharedISO, err)
	}
	if !strings.Contains(out.String(), "[KEPT]") {
		t.Fatalf("expected [KEPT] in uninstall output: %s", out.String())
	}

	// 2. Uninstall --purge without --yes and 'n' answer must abort BEFORE deleting data.
	out.Reset()
	err = Uninstall(UninstallOptions{
		TargetPrefix:   localBin,
		FallbackPrefix: usrBin,
		RootDir:        tmpRoot,
		Purge:          true,
		AssumeYes:      false,
	}, strings.NewReader("n\n"), &out)
	if !errors.Is(err, ErrAborted) {
		t.Fatalf("expected ErrAborted on declined confirmation, got: %v", err)
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("aborted --purge should not have deleted %s: %v", vmDisk, err)
	}

	// 3. Uninstall --purge with 'y' confirmation removes /var/lib/penguins-lab and ~/.local/share/penguins-lab
	//    while NEVER touching /var/lib/vz/template/iso!
	out.Reset()
	err = Uninstall(UninstallOptions{
		TargetPrefix:   localBin,
		FallbackPrefix: usrBin,
		RootDir:        tmpRoot,
		Purge:          true,
		AssumeYes:      false,
	}, strings.NewReader("y\n"), &out)
	if err != nil {
		t.Fatalf("confirmed Uninstall --purge failed: %v", err)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("%s should have been removed with --purge", stateDir)
	}
	if _, err := os.Stat(userData); !os.IsNotExist(err) {
		t.Fatalf("%s should have been removed with --purge", userData)
	}
	if _, err := os.Stat(sharedISO); err != nil {
		t.Fatalf("CRITICAL: /var/lib/vz/template/iso (%s) MUST NEVER be removed by --purge: %v", sharedISO, err)
	}
}

func TestInstallCreatesFallbackISODirWhenProxmoxISOMissing(t *testing.T) {
	tmpRoot := t.TempDir()
	localBin := filepath.Join(tmpRoot, "usr/local/bin")

	var out, errOut bytes.Buffer
	err := Install(InstallOptions{
		PayloadFS:       fakeLabPayload(false),
		TargetPrefix:    localBin,
		RootDir:         tmpRoot,
		NoPrerequisites: true,
		Geteuid:         func() int { return 0 },
		Chown:           func(string, int, int) error { return nil },
	}, &out, &errOut)
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	fallbackISO := filepath.Join(tmpRoot, "var/lib/penguins-lab/iso")
	if st, err := os.Stat(fallbackISO); err != nil || !st.IsDir() {
		t.Fatalf("expected fallback ISO directory creation at %s: %v", fallbackISO, err)
	}
	sslDir := filepath.Join(tmpRoot, "var/lib/penguins-lab/ssl")
	if st, err := os.Stat(sslDir); err != nil || !st.IsDir() || st.Mode().Perm() != 0o750 {
		t.Fatalf("expected ssl directory at %s with mode 0750: err=%v", sslDir, err)
	}
}
