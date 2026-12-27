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
			t.Fatalf("lettura arch.yaml: %v", err)
		}
		dst := filepath.Join(paths.ArchsDir, arch)
		_ = os.MkdirAll(dst, 0o755)
		_ = os.WriteFile(filepath.Join(dst, "arch.yaml"), data, 0o644)
	}

	// Crea mock qemu-img nel runtime isolato <runtime>/usr/bin/qemu-img così 'lab create' funziona in isolamento
	rtBin := filepath.Join(paths.RuntimeDir, "usr", "bin")
	_ = os.MkdirAll(rtBin, 0o755)
	mockQemuImg := "#!/bin/sh\n# args: create -f qcow2 <path> <size>\n: > \"$4\"\n"
	_ = os.WriteFile(filepath.Join(rtBin, "qemu-img"), []byte(mockQemuImg), 0o755)

	var out, errBuf bytes.Buffer
	app := App{
		PathsFinder: func() (config.Paths, error) { return paths, nil },
		Geteuid:     func() int { return 0 },
		In:          strings.NewReader(""),
		Out:         &out,
		Err:         &errBuf,
	}

	if err := app.Run([]string{"create", "amd64", "eggs"}); err != nil {
		t.Fatalf("cli create amd64 eggs: %v", err)
	}
	if err := app.Run([]string{"create", "loongarch64", "test", "--vmid", "35"}); err != nil {
		t.Fatalf("cli create loongarch64 test --vmid 35: %v", err)
	}

	out.Reset()
	if err := app.Run([]string{"list"}); err != nil {
		t.Fatalf("cli list: %v", err)
	}
	table := out.String()
	for _, want := range []string{"VMID", "ARCH", "PROFILE", "STATUS", "ACCEL", "SSH", "SPICE", "10", "amd64", "eggs", "35", "loong64", "test"} {
		if !strings.Contains(table, want) {
			t.Errorf("tabella 'lab list' priva di %q:\n%s", want, table)
		}
	}

	// Verifica conferma interattiva rifiutata su destroy senza --yes
	app.In = strings.NewReader("n\n")
	if err := app.Run([]string{"destroy", "10"}); err == nil {
		t.Fatalf("destroy senza conferma doveva annullare l'operazione")
	}

	// Destroy con --yes sia per <vmid> sia per <arch> <profilo>
	if err := app.Run([]string{"destroy", "10", "--yes"}); err != nil {
		t.Fatalf("destroy 10 --yes: %v", err)
	}
	if err := app.Run([]string{"destroy", "loongarch64", "test", "-y"}); err != nil {
		t.Fatalf("destroy loongarch64 test -y: %v", err)
	}

	// 'lab stop' senza argomenti gestisce il demone Web (anche con PID stantio) senza errori
	_ = os.MkdirAll(paths.RunDir, 0o755)
	staleWebPID := filepath.Join(paths.RunDir, "web.pid")
	_ = os.WriteFile(staleWebPID, []byte("99999998\n"), 0o644)
	out.Reset()
	if err := app.Run([]string{"stop"}); err != nil {
		t.Fatalf("cli stop (demone web stantio): %v", err)
	}
	if _, err := os.Stat(staleWebPID); !os.IsNotExist(err) {
		t.Fatalf("attesa pulizia %s da 'lab stop'", staleWebPID)
	}

	// Validazione conflitto flag tra modalità demone Web e modalità VM
	if err := app.Run([]string{"start", "--iso", "test.iso"}); err == nil {
		t.Fatalf("atteso errore per 'lab start --iso ...' senza target VM")
	}
	if err := app.Run([]string{"start", "10", "--addr", "127.0.0.1:7006"}); err == nil {
		t.Fatalf("atteso errore per 'lab start <vmid> --addr ...'")
	}
}

func TestCLIGlobalHomeFlag(t *testing.T) {
	customHome := t.TempDir()
	realArchs := filepath.Join("..", "..", "archs")
	for _, arch := range []string{"amd64", "arm64", "loong64", "riscv64"} {
		data, err := os.ReadFile(filepath.Join(realArchs, arch, "arch.yaml"))
		if err != nil {
			t.Fatalf("lettura arch.yaml: %v", err)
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
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
	}

	if err := app.Run([]string{"--home", customHome, "create", "amd64", "fhs"}); err != nil {
		t.Fatalf("create con --home fallito: %v", err)
	}
	if _, err := os.Stat(filepath.Join(customHome, "qemu-server", "10.conf")); err != nil {
		t.Fatalf("qemu-server/10.conf non creato in --home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(customHome, "vms", "10", "disk.qcow2")); err != nil {
		t.Fatalf("vms/10/disk.qcow2 non creato in --home: %v", err)
	}

	out.Reset()
	if err := app.Run([]string{"list", "--home=" + customHome}); err != nil {
		t.Fatalf("list con --home= fallito: %v", err)
	}
	if !strings.Contains(out.String(), "fhs") {
		t.Fatalf("VM creata non trovata in 'lab list --home=...':\n%s", out.String())
	}

	if err := app.Run([]string{"--home"}); err == nil {
		t.Fatalf("atteso errore per --home senza valore")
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
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
	}

	// Su root=/ senza privilegi root deve rifiutare e suggerire 'sudo lab uninstall'
	if err := app.Run([]string{"uninstall"}); err == nil || !strings.Contains(err.Error(), "sudo lab uninstall") {
		t.Fatalf("atteso errore permessi root con suggerimento sudo, ottenuto: %v", err)
	}

	// Uninstall senza --purge su --root <tmpRoot>: rimuove lab e /usr/lib/penguins-lab, conserva VM e ISO
	app.Geteuid = func() int { return 0 }
	if err := app.Run([]string{"uninstall", "--root", tmpRoot}); err != nil {
		t.Fatalf("lab uninstall fallito: %v", err)
	}
	if _, err := os.Stat(filepath.Join(binDir, "lab")); !os.IsNotExist(err) {
		t.Fatalf("attesa rimozione binario lab")
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "usr/lib/penguins-lab")); !os.IsNotExist(err) {
		t.Fatalf("attesa rimozione /usr/lib/penguins-lab")
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("lab uninstall senza --purge deve conservare %s: %v", vmDisk, err)
	}

	// lab uninstall --purge senza --yes chiede conferma: 'n' annulla
	app.In = strings.NewReader("n\n")
	if err := app.Run([]string{"uninstall", "--purge", "--root", tmpRoot}); err == nil {
		t.Fatalf("atteso annullamento su --purge senza conferma")
	}
	if _, err := os.Stat(vmDisk); err != nil {
		t.Fatalf("VM non doveva essere eliminata dopo risposta 'n'")
	}

	// lab uninstall --purge --yes rimuove /var/lib/penguins-lab ma conserva /var/lib/vz/template/iso
	app.In = strings.NewReader("")
	if err := app.Run([]string{"uninstall", "--purge", "--yes", "--root", tmpRoot}); err != nil {
		t.Fatalf("lab uninstall --purge --yes fallito: %v", err)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("attesa rimozione %s con --purge --yes", stateDir)
	}
	if _, err := os.Stat(sharedISO); err != nil {
		t.Fatalf("/var/lib/vz/template/iso non deve mai essere toccata: %v", err)
	}

	// Verifica sottocomando 'lab completion' (bash/zsh/fish e --install --root)
	for _, sh := range []string{"bash", "zsh", "fish"} {
		out.Reset()
		if err := app.Run([]string{"completion", sh}); err != nil {
			t.Fatalf("lab completion %s fallito: %v", sh, err)
		}
		if !strings.Contains(out.String(), "lab") {
			t.Errorf("output completion %s inatteso", sh)
		}
	}
	compRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(compRoot, "usr/share/fish"), 0o755)
	out.Reset()
	if err := app.Run([]string{"completion", "--install", "--root", compRoot}); err != nil {
		t.Fatalf("lab completion --install --root fallito: %v", err)
	}
	if _, err := os.Stat(filepath.Join(compRoot, "usr/share/bash-completion/completions/lab")); err != nil {
		t.Fatalf("completion bash non installata: %v", err)
	}
	if err := app.Run([]string{"uninstall", "--root", compRoot}); err != nil {
		t.Fatalf("lab uninstall pulizia completion fallito: %v", err)
	}
	if _, err := os.Stat(filepath.Join(compRoot, "usr/share/bash-completion/completions/lab")); !os.IsNotExist(err) {
		t.Fatalf("completion bash doveva essere rimossa da lab uninstall")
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
		In:          strings.NewReader(""),
		Out:         &out,
		Err:         &errBuf,
	}

	// 1. Comandi privilegiati devono fallire subito con requireRoot e suggerire 'sudo lab <cmd>'
	privilegedCases := []struct {
		args []string
		want string
	}{
		{[]string{"setup", "riscv64"}, "'setup' richiede privilegi di root. Esegui: sudo lab setup riscv64"},
		{[]string{"uninstall"}, "'uninstall' richiede privilegi di root. Esegui: sudo lab uninstall"},
		{[]string{"create", "amd64", "test"}, "'create' richiede privilegi di root. Esegui: sudo lab create amd64 test"},
		{[]string{"start", "10"}, "'start' richiede privilegi di root. Esegui: sudo lab start 10"},
		{[]string{"start"}, "'start' richiede privilegi di root. Esegui: sudo lab start"},
		{[]string{"stop", "10"}, "'stop' richiede privilegi di root. Esegui: sudo lab stop 10"},
		{[]string{"stop"}, "'stop' richiede privilegi di root. Esegui: sudo lab stop"},
		{[]string{"reboot", "10"}, "'reboot' richiede privilegi di root. Esegui: sudo lab reboot 10"},
		{[]string{"destroy", "10"}, "'destroy' richiede privilegi di root. Esegui: sudo lab destroy 10"},
	}
	for _, tc := range privilegedCases {
		err := app.Run(tc.args)
		if err == nil || err.Error() != tc.want {
			t.Errorf("Run(%v) da utente non-root = %v, atteso %q", tc.args, err, tc.want)
		}
	}

	// 2. Comandi di sola lettura / help / completion devono restare liberi senza sudo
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
		{"setup", "--help"},
		{"uninstall", "--help"},
	}
	for _, args := range unprivilegedCases {
		out.Reset()
		if err := app.Run(args); err != nil {
			t.Errorf("Run(%v) senza sudo doveva riuscire, ottenuto errore: %v", args, err)
		}
	}

	// 3. Verifica raggruppamento, annotazioni [sudo] e percorsi FHS in 'lab --help'
	out.Reset()
	if err := app.Run([]string{"--help"}); err != nil {
		t.Fatalf("lab --help fallito: %v", err)
	}
	helpText := out.String()
	for _, want := range []string{
		"Gestione VM",
		"Demone Web",
		"Sistema:",
		"[sudo]",
		"/usr/lib/penguins-lab/",
		"/var/lib/penguins-lab/",
		"/var/lib/vz/template/iso/",
	} {
		if !strings.Contains(helpText, want) {
			t.Errorf("output 'lab --help' privo di %q:\n%s", want, helpText)
		}
	}
}
