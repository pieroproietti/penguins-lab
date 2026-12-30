package apiclient

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
	"github.com/pieroproietti/penguins-lab/internal/proxy"
)

func TestClientOverUnixSocketAndOverRemoteHTTPSAPIToken(t *testing.T) {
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

	dInst, err := daemon.Start(paths, daemon.Options{
		Addr:        "127.0.0.1:0",
		SocketPath:  paths.DaemonSocketPath(),
		RequireRoot: false,
		NodeName:    "fabrica",
		HostArch:    "amd64",
		DiskCreator: func(diskPath, _ string, _ io.Writer) error {
			return os.WriteFile(diskPath, []byte("qcow2"), 0o644)
		},
	})
	if err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	pInst, err := proxy.Start(paths, proxy.Options{
		Addr:       "127.0.0.1:0",
		DaemonAddr: dInst.TCPAddr,
		NodeName:   "fabrica",
	})
	if err != nil {
		t.Fatalf("proxy.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = pInst.Shutdown(ctx)
		_ = dInst.Shutdown(ctx)
	})

	// 1. Local client over labdaemon.sock (SO_PEERCRED)
	localCli, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatalf("New(local unix): %v", err)
	}
	if localCli.baseURL != "http://unix" {
		t.Fatalf("expected unix socket transport, got %q", localCli.baseURL)
	}

	ctx := context.Background()
	var out bytes.Buffer
	if err := localCli.CreateVM(ctx, api2.CreateVMRequest{Arch: "amd64", Name: "eggs"}, &out); err != nil {
		t.Fatalf("CreateVM over unix socket: %v", err)
	}
	if !strings.Contains(out.String(), "Created VM 10") {
		t.Errorf("expected streamed UPID log output 'Created VM 10', got %q", out.String())
	}

	// 2. Remote client over HTTPS :7006 using PVEAPIToken
	tok, err := auth.CreateAPIToken(paths, "root@pam", "cli", "remote test", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	remoteCli, err := New(Options{
		Paths:    paths,
		APIURL:   "https://" + pInst.Addr,
		APIToken: tok.FullTokenID + "=" + tok.Value,
		Insecure: true,
	})
	if err != nil {
		t.Fatalf("New(remote HTTPS): %v", err)
	}
	vms, err := remoteCli.ListVMs(ctx)
	if err != nil || len(vms) != 1 || vms[0].VMID != 10 || vms[0].Name != "eggs" {
		t.Fatalf("remote ListVMs = (%+v, %v), want 1 VM (10/eggs)", vms, err)
	}
	newName := "remote-renamed"
	if err := remoteCli.UpdateVMConfig(ctx, 10, api2.UpdateVMConfigRequest{Name: &newName}); err != nil {
		t.Fatalf("remote UpdateVMConfig: %v", err)
	}
	cfg, err := remoteCli.GetVMConfig(ctx, 10)
	if err != nil || cfg.Name != "remote-renamed" {
		t.Fatalf("remote GetVMConfig = (%+v, %v), want Name=remote-renamed", cfg, err)
	}
	if err := remoteCli.DestroyVM(ctx, 10, false, &out); err != nil {
		t.Fatalf("remote DestroyVM: %v", err)
	}
}
