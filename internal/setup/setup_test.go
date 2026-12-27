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
			t.Fatalf("read arch.yaml for %s: %v", arch, err)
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
				t.Fatalf("apt-get install MUST NEVER be called on a Proxmox VE host: %v", args)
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
				t.Fatalf("apt-get install MUST NEVER be called on a Proxmox VE host: %v", args)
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
					// Simulate an internal absolute symlink inside the .deb to verify relative conversion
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
		t.Fatalf("Run on Proxmox returned error: %v\nOutput:\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Proxmox VE") {
		t.Errorf("output missing Proxmox VE guard notice:\n%s", out.String())
	}
	if len(downloadDirs) == 0 {
		t.Fatalf("expected at least one .deb download in a temporary directory")
	}

	// Verify temporary .deb directory removal upon completion
	for _, d := range downloadDirs {
		if _, stErr := os.Stat(d); !os.IsNotExist(stErr) {
			t.Fatalf("temporary directory %s should have been removed upon completion", d)
		}
	}

	// Verify that host client packages (openssh-client / virt-viewer) were not downloaded into the runtime
	for _, cmd := range executed {
		if strings.Contains(cmd, "virt-viewer") || strings.Contains(cmd, "openssh-client") {
			t.Errorf("host client package should not be downloaded into the isolated runtime: %s", cmd)
		}
	}

	// Verify permissions readable/executable for non-root users (SUDO_USER)
	binInfo, err := os.Stat(filepath.Join(paths.RuntimeDir, "usr", "bin", "qemu-system-riscv64"))
	if err != nil || binInfo.Mode().Perm() != 0o755 {
		t.Fatalf("extracted binary must have 0755 permissions: info=%v err=%v", binInfo, err)
	}
	fwInfo, err := os.Stat(filepath.Join(paths.RuntimeDir, "usr", "share", "qemu-efi-riscv64", "RISCV_VIRT_CODE.fd"))
	if err != nil || fwInfo.Mode().Perm() != 0o644 {
		t.Fatalf("extracted firmware must have 0644 permissions: info=%v err=%v", fwInfo, err)
	}
	libInfo, err := os.Stat(filepath.Join(paths.RuntimeDir, "usr", "lib", "x86_64-linux-gnu", "libcapstone.so.5"))
	if err != nil || libInfo.Mode().Perm() != 0o755 {
		t.Fatalf("extracted shared library must have 0755 permissions: info=%v err=%v", libInfo, err)
	}

	// Verify that the internal absolute symlink was converted to runtime-relative
	linkTarget, err := os.Readlink(filepath.Join(paths.RuntimeDir, "usr", "share", "qemu", "opensbi-riscv64-generic-fw_dynamic.bin"))
	if err != nil || filepath.IsAbs(linkTarget) {
		t.Fatalf("expected relative symlink in isolated runtime, got %q (err=%v)", linkTarget, err)
	}

	// Verify that vm.ResolveRuntime locates the newly extracted runtime
	riscvCfg, err := config.LoadArch(paths, "riscv64")
	if err != nil {
		t.Fatal(err)
	}
	rt, ok := vm.ResolveRuntime(paths, riscvCfg)
	if !ok || rt.Source != "local" {
		t.Fatalf("vm.ResolveRuntime should resolve the extracted runtime: ok=%v rt=%+v", ok, rt)
	}

	// Second idempotent run: must not re-download anything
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
		t.Fatalf("second Run execution failed: %v", err)
	}
	if len(executed) != 0 {
		t.Fatalf("second run on already-populated runtime should not execute commands, executed: %v", executed)
	}
}

func TestProxmoxGuardCheckOnlyAndTempCleanupOnError(t *testing.T) {
	paths, osRel, kvmDev := setupTempLabForSetup(t)
	rootUID := 0

	// 1. --check on Proxmox VE invokes no external commands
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
		t.Fatalf("Run --check on Proxmox failed: %v", err)
	}
	if cmdCalled {
		t.Fatalf("--check must not execute any external command")
	}

	// 2. Error during apt-get download -> temporary directory is still removed (defer os.RemoveAll)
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
			return errors.New("simulated network error")
		},
	}, strings.NewReader(""), &out, &out)
	if err == nil {
		t.Fatalf("expected error on apt-get download failure")
	}
	if capturedTmp == "" {
		t.Fatalf("temporary directory not captured")
	}
	if _, stErr := os.Stat(capturedTmp); !os.IsNotExist(stErr) {
		t.Fatalf("temporary directory %s should have been removed even on error", capturedTmp)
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
		t.Fatalf("expandMissingDepsBFS failed: %v", err)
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
		t.Fatalf("unexpected dependency closure:\n got: %v\nwant: %v", got, want)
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
		t.Fatalf("Inspect failed: %v", err)
	}
	for _, p := range rep.Packages {
		if p.Name == "virt-viewer" {
			t.Errorf("virt-viewer must not be required with --no-gui")
		}
	}
	if !slices.Equal(rep.MissingPkgs, []string{"qemu-system-x86", "ovmf"}) {
		t.Fatalf("unexpected missing packages: %v", rep.MissingPkgs)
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
		t.Fatalf("Run apt-get failed: %v", err)
	}
	if len(executed) != 2 || executed[0] != "apt-get update" || executed[1] != "apt-get install -y qemu-system-x86 ovmf" {
		t.Fatalf("unexpected apt commands executed: %v", executed)
	}
}
