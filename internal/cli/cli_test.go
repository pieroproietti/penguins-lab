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

	// Crea mock qemu-img locale in ./runtime/bin/qemu-img così 'lab create' funziona in isolamento
	rtBin := filepath.Join(paths.RuntimeDir, "bin")
	_ = os.MkdirAll(rtBin, 0o755)
	mockQemuImg := "#!/bin/sh\n# args: create -f qcow2 <path> <size>\n: > \"$4\"\n"
	_ = os.WriteFile(filepath.Join(rtBin, "qemu-img"), []byte(mockQemuImg), 0o755)

	var out, errBuf bytes.Buffer
	app := App{
		PathsFinder: func() (config.Paths, error) { return paths, nil },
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
}
