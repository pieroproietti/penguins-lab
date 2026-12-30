package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func TestCLIListAndDestroyFlow(t *testing.T) {
	root := t.TempDir()
	paths := config.NewPaths(root)

	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("read arch.yaml: %v", err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}

	// Create mock qemu-img in the isolated runtime <runtime>/usr/bin/qemu-img so 'lab create' works in isolation
	rtBin := filepath.Join(paths.RuntimeDir, "usr", "bin")
	_ = os.MkdirAll(rtBin, 0o755)
	mockQemuImg := "#!/bin/sh\n# args: create -f qcow2 <path> <size>\n: > \"$4\"\n"
	_ = os.WriteFile(filepath.Join(rtBin, "qemu-img"), []byte(mockQemuImg), 0o755)

	var out, errBuf bytes.Buffer
	app := App{
		PathsFinder: func() (config.Paths, error) { return paths, nil },
		Geteuid:     func() int { return 0 },
		Getenv:      func(string) string { return "" },
		In:          strings.NewReader(""),
		Out:         &out,
		Err:         &errBuf,
	}

	if err := app.Run([]string{"create", "amd64", "eggs"}); err != nil {
		t.Fatalf("cli create amd64 eggs: %v", err)
	}
	conf10, err := os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if err != nil {
		t.Fatalf("read 10.conf: %v", err)
	}
	if !strings.Contains(string(conf10), "size=16G\n") {
		t.Errorf("expected default size=16G in 10.conf, got:\n%s", string(conf10))
	}

	if err := app.Run([]string{"create", "loongarch64", "test", "--vmid", "35", "--size", "24G"}); err != nil {
		t.Fatalf("cli create loongarch64 test --vmid 35 --size 24G: %v", err)
	}
	conf35, err := os.ReadFile(filepath.Join(paths.QemuServerDir, "35.conf"))
	if err != nil {
		t.Fatalf("read 35.conf: %v", err)
	}
	if !strings.Contains(string(conf35), "size=24G\n") {
		t.Errorf("expected custom size=24G in 35.conf, got:\n%s", string(conf35))
	}

	out.Reset()
	if err := app.Run([]string{"list"}); err != nil {
		t.Fatalf("cli list: %v", err)
	}
	table := out.String()
	for _, want := range []string{"VMID", "ARCH", "NAME", "STATUS", "ACCEL", "SSH", "SPICE", "10", "amd64", "eggs", "35", "loong64", "test"} {
		if !strings.Contains(table, want) {
			t.Errorf("'lab list' table missing %q:\n%s", want, table)
		}
	}

	// Proxmox 'qm set' / 'qm config' style VM name and option editing
	if err := app.Run([]string{"set", "10", "--name", "penguins-dev"}); err != nil {
		t.Fatalf("cli set 10 --name penguins-dev: %v", err)
	}
	out.Reset()
	if err := app.Run([]string{"config", "10"}); err != nil {
		t.Fatalf("cli config 10: %v", err)
	}
	if !strings.Contains(out.String(), "name: penguins-dev\n") {
		t.Fatalf("expected 'name: penguins-dev' in 'lab config 10', got:\n%s", out.String())
	}

	// Single-dash '-name' (qm style) and '--delete name' reset to vm-<vmid>
	if err := app.Run([]string{"set", "10", "-name", "trixie-x64"}); err != nil {
		t.Fatalf("cli set 10 -name trixie-x64: %v", err)
	}
	if err := app.Run([]string{"set", "10", "--delete", "name"}); err != nil {
		t.Fatalf("cli set 10 --delete name: %v", err)
	}
	conf10AfterReset, _ := os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(conf10AfterReset), "name: vm-10\n") {
		t.Fatalf("expected 'name: vm-10' after '--delete name', got:\n%s", string(conf10AfterReset))
	}

	// 'rename' alias and restoring 'eggs'
	if err := app.Run([]string{"rename", "10", "eggs"}); err != nil {
		t.Fatalf("cli rename 10 eggs: %v", err)
	}

	// Create without explicit name -> defaults to vm-<vmid>, and qm-style 'create <vmid> --name <name>'
	if err := app.Run([]string{"create", "amd64"}); err != nil {
		t.Fatalf("cli create amd64 (auto-name): %v", err)
	}
	conf11, err := os.ReadFile(filepath.Join(paths.QemuServerDir, "11.conf"))
	if err != nil || !strings.Contains(string(conf11), "name: vm-11\n") {
		t.Fatalf("expected 'name: vm-11' in 11.conf, got err=%v:\n%s", err, string(conf11))
	}
	if err := app.Run([]string{"create", "12", "--name", "qm-style"}); err != nil {
		t.Fatalf("cli create 12 --name qm-style: %v", err)
	}
	conf12, err := os.ReadFile(filepath.Join(paths.QemuServerDir, "12.conf"))
	if err != nil || !strings.Contains(string(conf12), "arch: amd64\n") || !strings.Contains(string(conf12), "name: qm-style\n") {
		t.Fatalf("expected amd64 + name: qm-style in 12.conf, got err=%v:\n%s", err, string(conf12))
	}
	_ = app.Run([]string{"destroy", "11", "--yes"})
	_ = app.Run([]string{"destroy", "12", "--yes"})

	// Verify declined interactive confirmation on destroy without --yes
	app.In = strings.NewReader("n\n")
	if err := app.Run([]string{"destroy", "10"}); err == nil {
		t.Fatalf("destroy without confirmation should have canceled the operation")
	}

	// Destroy with --yes both by <vmid> and by <arch> <profile>
	if err := app.Run([]string{"destroy", "10", "--yes"}); err != nil {
		t.Fatalf("destroy 10 --yes: %v", err)
	}
	if err := app.Run([]string{"destroy", "loongarch64", "test", "-y"}); err != nil {
		t.Fatalf("destroy loongarch64 test -y: %v", err)
	}

	// 'lab web stop' handles labproxy/labdaemon (even with stale PID files) without errors,
	// whereas 'lab start' and 'lab stop' without <vmid> must fail with a clear usage error.
	_ = os.MkdirAll(paths.RunDir, 0o755)
	staleWebPID := filepath.Join(paths.RunDir, "labproxy.pid")
	_ = os.WriteFile(staleWebPID, []byte("99999998\n"), 0o644)

	if err := app.Run([]string{"stop"}); err == nil || !strings.Contains(err.Error(), "<vmid>") {
		t.Fatalf("expected missing <vmid> usage error for 'lab stop' without arguments, got: %v", err)
	}
	if _, err := os.Stat(staleWebPID); err != nil {
		t.Fatalf("'lab stop' without <vmid> must not touch %s: %v", staleWebPID, err)
	}
	if err := app.Run([]string{"stop", "--force"}); err == nil || !strings.Contains(err.Error(), "<vmid>") {
		t.Fatalf("expected missing <vmid> usage error for 'lab stop --force' without target, got: %v", err)
	}
	if err := app.Run([]string{"start"}); err == nil || !strings.Contains(err.Error(), "<vmid>") {
		t.Fatalf("expected missing <vmid> usage error for 'lab start' without arguments, got: %v", err)
	}
	if err := app.Run([]string{"up"}); err == nil || !strings.Contains(err.Error(), "<vmid>") {
		t.Fatalf("expected missing <vmid> usage error for 'lab up' without arguments, got: %v", err)
	}

	out.Reset()
	if err := app.Run([]string{"web", "stop"}); err != nil {
		t.Fatalf("cli web stop (stale web daemon): %v", err)
	}
	if _, err := os.Stat(staleWebPID); !os.IsNotExist(err) {
		t.Fatalf("expected cleanup of %s by 'lab web stop'", staleWebPID)
	}

	// Validate flag conflicts between Web daemon mode and VM mode
	if err := app.Run([]string{"start", "--iso", "test.iso"}); err == nil || !strings.Contains(err.Error(), "<vmid>") {
		t.Fatalf("expected missing <vmid> error for 'lab start --iso ...' without VM target, got: %v", err)
	}
	if err := app.Run([]string{"start", "--bind", "127.0.0.1:7006"}); err == nil || !strings.Contains(err.Error(), "lab web start") {
		t.Fatalf("expected error pointing to 'lab web start' for 'lab start --bind ...', got: %v", err)
	}
	if err := app.Run([]string{"start", "10", "--addr", "127.0.0.1:7006"}); err == nil {
		t.Fatalf("expected error for 'lab start <vmid> --addr ...'")
	}
	if err := app.Run([]string{"start", "10", "--bind", "127.0.0.1:7006"}); err == nil {
		t.Fatalf("expected error for 'lab start <vmid> --bind ...'")
	}
	if err := app.Run([]string{"start", "10", "--host", "127.0.0.1"}); err == nil {
		t.Fatalf("expected error for 'lab start <vmid> --host ...'")
	}

	// Offline CLI CD-ROM insert, swap, and eject via 'lab cdrom' and 'lab eject'
	_ = os.MkdirAll(paths.ISODir, 0o755)
	isoOne := filepath.Join(paths.ISODir, "one.iso")
	isoTwo := filepath.Join(paths.ISODir, "two.iso")
	_ = os.WriteFile(isoOne, []byte("iso1"), 0o644)
	_ = os.WriteFile(isoTwo, []byte("iso2"), 0o644)

	if err := app.Run([]string{"create", "amd64", "cdtest"}); err != nil {
		t.Fatalf("cli create amd64 cdtest: %v", err)
	}
	if err := app.Run([]string{"cdrom", "10", "one.iso"}); err != nil {
		t.Fatalf("cli cdrom 10 one.iso: %v", err)
	}
	rawConf, _ := os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(rawConf), "ide2: iso/one.iso,media=cdrom\n") {
		t.Fatalf("expected iso/one.iso in 10.conf, got:\n%s", string(rawConf))
	}

	if err := app.Run([]string{"iso", "10", "--iso", isoTwo}); err != nil {
		t.Fatalf("cli iso 10 --iso two.iso: %v", err)
	}
	rawConf, _ = os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(rawConf), "ide2: iso/two.iso,media=cdrom\n") {
		t.Fatalf("expected iso/two.iso in 10.conf, got:\n%s", string(rawConf))
	}

	if err := app.Run([]string{"eject", "10"}); err != nil {
		t.Fatalf("cli eject 10: %v", err)
	}
	rawConf, _ = os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(rawConf), "ide2: none,media=cdrom\n") {
		t.Fatalf("expected ide2: none,media=cdrom after eject, got:\n%s", string(rawConf))
	}
	_ = app.Run([]string{"destroy", "10", "--yes"})

	// Verify '@lab' user and 'PVEAPIToken' management via 'lab user' and 'lab token'
	if err := app.Run([]string{"user", "add", "dev@lab", "--password", "secret123", "--comment", "CI user"}); err != nil {
		t.Fatalf("cli user add dev@lab: %v", err)
	}
	out.Reset()
	if err := app.Run([]string{"token", "create", "dev@lab", "bot", "--comment", "automation"}); err != nil {
		t.Fatalf("cli token create dev@lab bot: %v", err)
	}
	if !strings.Contains(out.String(), "PVEAPIToken=dev@lab!bot=") {
		t.Fatalf("expected PVEAPIToken output, got:\n%s", out.String())
	}
	out.Reset()
	if err := app.Run([]string{"token", "list", "dev@lab"}); err != nil {
		t.Fatalf("cli token list dev@lab: %v", err)
	}
	if !strings.Contains(out.String(), "dev@lab!bot") {
		t.Fatalf("expected dev@lab!bot in token list, got:\n%s", out.String())
	}
	if err := app.Run([]string{"token", "delete", "dev@lab!bot"}); err != nil {
		t.Fatalf("cli token delete dev@lab!bot: %v", err)
	}
	if err := app.Run([]string{"user", "delete", "dev@lab"}); err != nil {
		t.Fatalf("cli user delete dev@lab: %v", err)
	}
}

func TestCLIGlobalHomeFlag(t *testing.T) {
	customHome := t.TempDir()
	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("read arch.yaml: %v", err)
		}
		dst := filepath.Join(customHome, "archs", arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}
	rtBin := filepath.Join(customHome, "runtime", "usr", "bin")
	_ = os.MkdirAll(rtBin, 0o755)
	_ = os.WriteFile(filepath.Join(rtBin, "qemu-img"), []byte("#!/bin/sh\n: > \"$4\"\n"), 0o755)

	var out, errBuf bytes.Buffer
	app := App{
		Geteuid: func() int { return 0 },
		Getenv:  func(string) string { return "" },
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
	}

	if err := app.Run([]string{"--home", customHome, "create", "amd64", "fhs"}); err != nil {
		t.Fatalf("create with --home failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(customHome, "qemu-server", "10.conf")); err != nil {
		t.Fatalf("qemu-server/10.conf not created in --home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(customHome, "vms", "10", "disk.qcow2")); err != nil {
		t.Fatalf("vms/10/disk.qcow2 not created in --home: %v", err)
	}

	out.Reset()
	if err := app.Run([]string{"list", "--home=" + customHome}); err != nil {
		t.Fatalf("list with --home= failed: %v", err)
	}
	if !strings.Contains(out.String(), "fhs") {
		t.Fatalf("created VM not found in 'lab list --home=...':\n%s", out.String())
	}

	if err := app.Run([]string{"--home"}); err == nil {
		t.Fatalf("expected error for --home without value")
	}
}

func TestCLIUninstallAndPurgeConfirmation(t *testing.T) {
	tmpRoot := t.TempDir()
	binDir := filepath.Join(tmpRoot, "usr/local/bin")
	staticDir := filepath.Join(tmpRoot, "usr/lib/penguins-lab/archs/amd64")
	stateDir := filepath.Join(tmpRoot, "var/lib/penguins-lab")
	vmDisk := filepath.Join(stateDir, "vms/amd64/test/disk.qcow2")
	pveISO := filepath.Join(tmpRoot, "var/lib/vz/template/iso")
	sharedISO := filepath.Join(pveISO, "egg-test.iso")

	for _, d := range []string{binDir, staticDir, filepath.Dir(vmDisk), pveISO} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(binDir, "lab"), []byte("bin"), 0o755)
	_ = os.WriteFile(filepath.Join(staticDir, "arch.yaml"), []byte("qemu_bin: qemu-system-x86_64\n"), 0o644)
	_ = os.WriteFile(vmDisk, []byte("qcow2"), 0o644)
	_ = os.WriteFile(sharedISO, []byte("iso"), 0o644)

	var out, errBuf bytes.Buffer
	app := App{
		Geteuid: func() int { return 1000 },
		Getenv:  func(string) string { return "" },
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
	}

	// On root=/ without root privileges it must fail and suggest 'sudo lab uninstall'
	if err := app.Run([]string{"uninstall"}); err == nil || !strings.Contains(err.Error(), "sudo lab uninstall") {
		t.Fatalf("expected root permission error with sudo suggestion, got: %v", err)
	}

	// Uninstall without --purge on --root <tmpRoot>: removes lab and /usr/lib/penguins-lab, keeps VMs and ISOs
	app.Geteuid = func() int { return 0 }
	if err := app.Run([]string{"uninstall", "--root", tmpRoot}); err != nil {
		t.Fatalf("lab uninstall failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(binDir, "lab")); !os.IsNotExist(err) {
		t.Fatalf("expected lab binary removal")
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "usr/lib/penguins-lab")); !os.IsNotExist(err) {
		t.Fatalf("expected /usr/lib/penguins-lab removal")
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("lab uninstall without --purge must preserve %s: %v", vmDisk, err)
	}

	// lab uninstall --purge without --yes prompts for confirmation: 'n' aborts
	app.In = strings.NewReader("n\n")
	if err := app.Run([]string{"uninstall", "--purge", "--root", tmpRoot}); err == nil {
		t.Fatalf("expected abort on --purge without confirmation")
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("VM should not have been deleted after 'n' response")
	}

	// lab uninstall --purge --yes removes /var/lib/penguins-lab while preserving /var/lib/vz/template/iso
	app.In = strings.NewReader("")
	if err := app.Run([]string{"uninstall", "--purge", "--yes", "--root", tmpRoot}); err != nil {
		t.Fatalf("lab uninstall --purge --yes failed: %v", err)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("expected %s removal with --purge --yes", stateDir)
	}
	if _, err := os.Stat(sharedISO); err != nil {
		t.Fatalf("/var/lib/vz/template/iso must never be touched: %v", err)
	}

	// Verify subcommand 'lab completion' (bash/zsh/fish and --install --root)
	for _, sh := range []string{"bash", "zsh", "fish"} {
		out.Reset()
		if err := app.Run([]string{"completion", sh}); err != nil {
			t.Fatalf("lab completion %s failed: %v", sh, err)
		}
		if !strings.Contains(out.String(), "lab") {
			t.Errorf("unexpected completion %s output", sh)
		}
	}
	compRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(compRoot, "usr/share/fish"), 0o755)
	out.Reset()
	if err := app.Run([]string{"completion", "--install", "--root", compRoot}); err != nil {
		t.Fatalf("lab completion --install --root failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(compRoot, "usr/share/bash-completion/completions/lab")); err != nil {
		t.Fatalf("bash completion not installed: %v", err)
	}
	if err := app.Run([]string{"uninstall", "--root", compRoot}); err != nil {
		t.Fatalf("lab uninstall completion cleanup failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(compRoot, "usr/share/bash-completion/completions/lab")); !os.IsNotExist(err) {
		t.Fatalf("bash completion should have been removed by lab uninstall")
	}
}

func TestCLIRequireRootAndAnnotatedHelp(t *testing.T) {
	root := t.TempDir()
	paths := config.NewPaths(root)
	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}

	var out, errBuf bytes.Buffer
	app := App{
		PathsFinder: func() (config.Paths, error) { return paths, nil },
		Geteuid:     func() int { return 1000 },
		Getenv:      func(string) string { return "" },
		In:          strings.NewReader(""),
		Out:         &out,
		Err:         &errBuf,
	}

	// 1. Privileged commands must fail immediately with requireRoot and suggest 'sudo lab <cmd>'
	privilegedCases := []struct {
		args []string
		want string
	}{
		{[]string{"setup", "riscv64"}, "'setup' requires root privileges. Run: sudo lab setup riscv64"},
		{[]string{"uninstall"}, "'uninstall' requires root privileges. Run: sudo lab uninstall"},
		{[]string{"create", "amd64", "test"}, "'create' requires root privileges. Run: sudo lab create amd64 test"},
		{[]string{"set", "10", "--name", "foo"}, "'set' requires root privileges. Run: sudo lab set 10 --name foo"},
		{[]string{"rename", "10", "foo"}, "'rename' requires root privileges. Run: sudo lab rename 10 foo"},
		{[]string{"start", "10"}, "'start' requires root privileges. Run: sudo lab start 10"},
		{[]string{"stop", "10"}, "'stop' requires root privileges. Run: sudo lab stop 10"},
		{[]string{"web", "start"}, "'web start' requires root privileges. Run: sudo lab web start"},
		{[]string{"web", "start", "--bind", "127.0.0.1:7006"}, "'web start' requires root privileges. Run: sudo lab web start --bind 127.0.0.1:7006"},
		{[]string{"web", "stop"}, "'web stop' requires root privileges. Run: sudo lab web stop"},
		{[]string{"token", "list"}, "'token list' requires root privileges. Run: sudo lab token list"},
		{[]string{"user", "list"}, "'user list' requires root privileges. Run: sudo lab user list"},
		{[]string{"reboot", "10"}, "'reboot' requires root privileges. Run: sudo lab reboot 10"},
		{[]string{"destroy", "10"}, "'destroy' requires root privileges. Run: sudo lab destroy 10"},
	}
	for _, tc := range privilegedCases {
		err := app.Run(tc.args)
		if err == nil || err.Error() != tc.want {
			t.Errorf("Run(%v) as non-root = %v, want %q", tc.args, err, tc.want)
		}
	}

	// Missing <vmid> on 'start' / 'stop' must fail with usage error even without sudo (never suggesting 'sudo lab start' / 'sudo lab stop')
	for _, missingTargetArgs := range [][]string{{"start"}, {"up"}, {"stop"}} {
		err := app.Run(missingTargetArgs)
		if err == nil || !strings.Contains(err.Error(), "<vmid>") {
			t.Errorf("Run(%v) without target = %v, expected missing <vmid> usage error", missingTargetArgs, err)
		}
	}

	// 2. Read-only / help / completion commands must remain usable without sudo
	unprivilegedCases := [][]string{
		{"--help"},
		{"help"},
		{"version"},
		{"--version"},
		{"list"},
		{"status"},
		{"completion", "bash"},
		{"setup", "--check", "riscv64"},
		{"create", "--help"},
		{"set", "--help"},
		{"rename", "--help"},
		{"config", "--help"},
		{"start", "--help"},
		{"stop", "--help"},
		{"web", "--help"},
		{"web", "start", "--help"},
		{"web", "stop", "--help"},
		{"token", "--help"},
		{"user", "--help"},
		{"setup", "--help"},
		{"uninstall", "--help"},
	}
	for _, args := range unprivilegedCases {
		out.Reset()
		if err := app.Run(args); err != nil {
			t.Errorf("Run(%v) without sudo should have succeeded, got error: %v", args, err)
		}
	}

	out.Reset()
	if err := app.Run([]string{"create", "--help"}); err != nil {
		t.Fatalf("lab create --help failed: %v", err)
	}
	if !strings.Contains(out.String(), "[--size 16G]") {
		t.Errorf("'lab create --help' missing '[--size 16G]':\n%s", out.String())
	}

	// 3. Verify grouping, [sudo] annotations, and FHS paths in 'lab --help'
	out.Reset()
	if err := app.Run([]string{"--help"}); err != nil {
		t.Fatalf("lab --help failed: %v", err)
	}
	helpText := out.String()
	for _, want := range []string{
		"VM Management",
		"Web Daemon",
		"web start [--bind 0.0.0.0:7006]",
		"web stop",
		"web [--bind 0.0.0.0:7006]",
		"token <create|list|delete>",
		"System:",
		"[sudo]",
		"/usr/lib/penguins-lab/",
		"/var/lib/penguins-lab/",
		"/var/lib/vz/template/iso/",
	} {
		if !strings.Contains(helpText, want) {
			t.Errorf("'lab --help' output missing %q:\n%s", want, helpText)
		}
	}
	if strings.Contains(helpText, "  start [--bind") {
		t.Errorf("'lab --help' must not list 'start [--bind ...]' under Web Daemon:\n%s", helpText)
	}

	for _, helpCmd := range [][]string{{"web", "--help"}, {"web", "start", "--help"}} {
		out.Reset()
		if err := app.Run(helpCmd); err != nil {
			t.Fatalf("Run(%v) failed: %v", helpCmd, err)
		}
		gotHelp := out.String()
		for _, want := range []string{"--bind", "--host", "0.0.0.0:7006", "127.0.0.1:7006"} {
			if !strings.Contains(gotHelp, want) {
				t.Errorf("Run(%v) help output missing %q:\n%s", helpCmd, want, gotHelp)
			}
		}
	}

	out.Reset()
	if err := app.Run([]string{"start", "--help"}); err != nil {
		t.Fatalf("lab start --help failed: %v", err)
	}
	if strings.Contains(out.String(), "--bind") || !strings.Contains(out.String(), "<vmid | arch profile>") {
		t.Errorf("'lab start --help' should document VM start only, got:\n%s", out.String())
	}
}

func TestCLILangFlagAndEnvLocaleSupport(t *testing.T) {
	var out, errBuf bytes.Buffer
	env := map[string]string{}
	app := App{
		Geteuid: func() int { return 1000 },
		Getenv:  func(k string) string { return env[k] },
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
	}
	t.Cleanup(func() {
		env = map[string]string{}
		_ = app.Run([]string{"--lang", "en", "version"})
	})

	// 1. Verify --lang works for multiple locales while keeping command names, flags, [sudo], and FHS paths in English.
	cases := []struct {
		lang       string
		wantPhrase string
	}{
		{"de", "Verwendung:"},
		{"es", "Uso:"},
		{"fr", "Utilisation :"},
		{"it", "Gestione VM"},
		{"pl", "Użycie:"},
		{"pt", "Gerenciamento de VMs"},
		{"bg", "Употреба:"},
		{"ru", "Использование:"},
		{"uk", "Використання:"},
		{"ja", "使用方法:"},
		{"zh_CN.UTF-8", "用法:"},
		{"fa", "نحوه استفاده:"},
	}

	englishInvariants := []string{
		"create <arch> [name] [--vmid N]",
		"set <vmid> --name <name> [options]",
		"config <vmid>",
		"start <vmid> [--iso FILE]",
		"stop <vmid> [--force]",
		"web start [--bind 0.0.0.0:7006]",
		"web stop",
		"web [--bind 0.0.0.0:7006]",
		"uninstall [--purge] [--yes]",
		"--home <path> / PENGUINS_LAB_HOME",
		"--lang <code> / PENGUINS_LAB_LANG",
		"[sudo]",
		"/usr/local/bin/{lab,labdaemon,labproxy}",
		"/usr/lib/penguins-lab/",
		"/var/lib/penguins-lab/",
		"/var/lib/vz/template/iso/",
	}

	for _, tc := range cases {
		out.Reset()
		if err := app.Run([]string{"--lang", tc.lang, "--help"}); err != nil {
			t.Fatalf("lab --lang %s --help failed: %v", tc.lang, err)
		}
		got := out.String()
		if !strings.Contains(got, tc.wantPhrase) {
			t.Errorf("lab --lang %s --help missing localized %q:\n%s", tc.lang, tc.wantPhrase, got)
		}
		for _, inv := range englishInvariants {
			if !strings.Contains(got, inv) {
				t.Errorf("lab --lang %s --help must keep English token %q:\n%s", tc.lang, inv, got)
			}
		}
	}

	// 2. Verify environment variable precedence: --lang > PENGUINS_LAB_LANG > LC_ALL > LANG
	env["LANG"] = "pt_BR.UTF-8"
	out.Reset()
	if err := app.Run([]string{"help"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Gerenciamento de VMs") {
		t.Errorf("expected Portuguese from LANG=pt_BR.UTF-8, got:\n%s", out.String())
	}

	env["LC_ALL"] = "ja_JP.UTF-8"
	out.Reset()
	if err := app.Run([]string{"help"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "使用方法:") {
		t.Errorf("expected Japanese from LC_ALL=ja_JP.UTF-8 overriding LANG, got:\n%s", out.String())
	}

	env["PENGUINS_LAB_LANG"] = "zh_CN.UTF-8"
	out.Reset()
	if err := app.Run([]string{"help"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "用法:") {
		t.Errorf("expected Simplified Chinese from PENGUINS_LAB_LANG=zh_CN.UTF-8, got:\n%s", out.String())
	}

	out.Reset()
	if err := app.Run([]string{"help", "--lang=de"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Verwendung:") {
		t.Errorf("expected German from --lang=de overriding env vars, got:\n%s", out.String())
	}

	// 3. Missing value for --lang must return an error
	if err := app.Run([]string{"--lang"}); err == nil {
		t.Fatalf("expected error for --lang without value")
	}
}

func TestCLIVersionPrintsCalVerTagVerbatim(t *testing.T) {
	prev := AppVersion
	AppVersion = "v2026-12-28-0745"
	t.Cleanup(func() { AppVersion = prev })

	var out, errBuf bytes.Buffer
	app := App{
		Geteuid: func() int { return 1000 },
		Getenv:  func(string) string { return "" },
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
	}

	for _, flag := range []string{"--version", "-v", "version"} {
		out.Reset()
		if err := app.Run([]string{flag}); err != nil {
			t.Fatalf("lab %s failed: %v", flag, err)
		}
		if got, want := strings.TrimSpace(out.String()), "penguins-lab (lab) v2026-12-28-0745"; got != want {
			t.Errorf("lab %s = %q, want %q", flag, got, want)
		}
	}
}
