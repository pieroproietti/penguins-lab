package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func setupWebTestLab(t *testing.T) (config.Paths, string) {
	t.Helper()
	tmp := t.TempDir()
	paths := config.NewPaths(tmp)
	for _, d := range []string{paths.ArchsDir, paths.ProfilesDir, paths.VMsDir, filepath.Join(tmp, "iso")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	archs := map[string]string{
		"amd64":   "description: AMD64\nqemu_bin: qemu-system-x86_64\nmachine: q35\ncpu: max\nhost_arch: amd64\nkvm_cpu: host\nssh_port: 2267\nvnc_display: 4\nuefi_code: OVMF_CODE.fd\nuefi_vars_template: OVMF_VARS.fd\n",
		"arm64":   "description: ARM64\nqemu_bin: qemu-system-aarch64\nmachine: virt\nkvm_machine: virt,gic-version=max\ncpu: cortex-a72\nhost_arch: arm64\nkvm_cpu: host\nssh_port: 2265\nvnc_display: 2\nuefi_code: AAVMF_CODE.fd\nuefi_vars_template: AAVMF_VARS.fd\n",
		"loong64": "description: Loong64\nqemu_bin: qemu-system-loongarch64\nmachine: virt\ncpu: la464\nhost_arch: loong64\nkvm_cpu: host\nssh_port: 2266\nvnc_display: 3\nuefi_code: LOONGARCH_VIRT_CODE.fd\nuefi_vars_template: LOONGARCH_VIRT_VARS.fd\n",
		"riscv64": "description: RISCV64\nqemu_bin: qemu-system-riscv64\nmachine: virt,acpi=off\ncpu: rv64\nhost_arch: riscv64\nkvm_cpu: host\nssh_port: 2264\nvnc_display: 1\ncdrom_bus: virtio-blk\nuefi_code: RISCV_VIRT_CODE.fd\nuefi_vars_template: RISCV_VIRT_VARS.fd\n",
	}
	for name, body := range archs {
		dir := filepath.Join(paths.ArchsDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "arch.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	profs := map[string]string{
		"default.yaml": "smp: 6\nram: 4G\ndisk_size: 32G\nvnc_host: 127.0.0.1\nssh_bind: 0.0.0.0\ndefault_ssh_user: artisan\ndisplay_res: 1280x720\ndisplay_device: bochs-display\n",
		"furnace.yaml": "auto_create: false\nprotect_reset: true\n",
		"test.yaml":    "auto_create: true\nprotect_reset: false\n",
	}
	for name, body := range profs {
		if err := os.WriteFile(filepath.Join(paths.ProfilesDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	fakeKVM := filepath.Join(tmp, "fake-kvm")
	if err := os.WriteFile(fakeKVM, []byte{}, 0o660); err != nil {
		t.Fatal(err)
	}
	return paths, fakeKVM
}

func TestAPIHostHandler(t *testing.T) {
	paths, fakeKVM := setupWebTestLab(t)

	srv, err := NewServer(paths, Options{
		HostArch: "arm64",
		KVMPath:  fakeKVM,
	})
	if err != nil {
		t.Fatalf("NewServer fallito: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/host", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status /api/host = %d, atteso 200: %s", rec.Code, rec.Body.String())
	}

	var got HostResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("parsing JSON /api/host fallito: %v", err)
	}

	if got.HostArch != "arm64" || !got.KVMAvailable {
		t.Fatalf("risposta /api/host inattesa: %+v", got)
	}
	if len(got.Archs) != 4 {
		t.Fatalf("attese 4 architetture in /api/host, ottenute %d", len(got.Archs))
	}

	for _, a := range got.Archs {
		if a.Name == "arm64" {
			if a.Accel != "kvm" || !a.NativeHost || a.CPU != "host" || a.Machine != "virt,gic-version=max" {
				t.Fatalf("atteso KVM nativo per arm64 su host arm64, ottenuto: %+v", a)
			}
		} else if a.Accel != "tcg" || a.NativeHost {
			t.Fatalf("atteso TCG non nativo per %s su host arm64, ottenuto: %+v", a.Name, a)
		}
	}
}

func TestAPIVMsSortedAndAccelDetection(t *testing.T) {
	paths, fakeKVM := setupWebTestLab(t)

	// Crea VM fuori ordine di VMID (40, 10, 05, 30) per verificare l'ordinamento 01-99
	if _, _, err := config.EnsureVM(paths, "riscv64", "test", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := config.EnsureVM(paths, "amd64", "furnace", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := config.EnsureVM(paths, "arm64", "test", 5); err != nil {
		t.Fatal(err)
	}
	if _, _, err := config.EnsureVM(paths, "loong64", "furnace", 0); err != nil {
		t.Fatal(err)
	}

	// Simula un file disco per la VM 10 (amd64/furnace)
	disk10 := filepath.Join(paths.VMsDir, "amd64", "furnace", "disk.qcow2")
	if err := os.WriteFile(disk10, make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(paths, Options{
		HostArch: "amd64",
		KVMPath:  fakeKVM,
	})
	if err != nil {
		t.Fatalf("NewServer fallito: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/vms", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status /api/vms = %d, atteso 200: %s", rec.Code, rec.Body.String())
	}

	var vms []VMItem
	if err := json.Unmarshal(rec.Body.Bytes(), &vms); err != nil {
		t.Fatalf("parsing JSON /api/vms fallito: %v", err)
	}

	if len(vms) != 4 {
		t.Fatalf("attese 4 VM, ottenute %d: %+v", len(vms), vms)
	}

	wantOrder := []int{5, 10, 30, 40}
	wantFormatted := []string{"05", "10", "30", "40"}
	for i, v := range vms {
		if v.VMID != wantOrder[i] || v.VMIDFormatted != wantFormatted[i] {
			t.Fatalf("ordine VM[%d] = (%d, %q), atteso (%d, %q)", i, v.VMID, v.VMIDFormatted, wantOrder[i], wantFormatted[i])
		}
		if v.Status != "stopped" || v.Running {
			t.Fatalf("attesa VM %s ferma, ottenuto: %+v", v.VMIDFormatted, v)
		}
	}

	// Verifica KVM su amd64 (VM 10) e TCG sulle altre tre
	if vms[1].Arch != "amd64" || vms[1].Accel != "kvm" || vms[1].SSHPort != 2267 || vms[1].SpicePort != 5904 || !vms[1].HasDisk || vms[1].DiskBytes != 4096 {
		t.Fatalf("metadati VM 10 (amd64) inattesi: %+v", vms[1])
	}
	if vms[0].Arch != "arm64" || vms[0].Accel != "tcg" || vms[2].Accel != "tcg" || vms[3].Accel != "tcg" {
		t.Fatalf("accelerazione TCG inattesa sulle VM non native: %+v", vms)
	}
}

func TestAPIISOsStaticAssetsAndStopEndpoints(t *testing.T) {
	paths, fakeKVM := setupWebTestLab(t)
	if _, _, err := config.EnsureVM(paths, "amd64", "furnace", 10); err != nil {
		t.Fatal(err)
	}

	isoFile := filepath.Join(paths.LabDir, "iso", "penguins-egg-debian-riscv64.iso")
	if err := os.WriteFile(isoFile, []byte("fake-iso-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(paths, Options{
		HostArch: "amd64",
		KVMPath:  fakeKVM,
	})
	if err != nil {
		t.Fatalf("NewServer fallito: %v", err)
	}

	// 1. GET /api/isos
	reqISO := httptest.NewRequest(http.MethodGet, "/api/isos", nil)
	recISO := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recISO, reqISO)
	if recISO.Code != http.StatusOK {
		t.Fatalf("status /api/isos = %d, atteso 200", recISO.Code)
	}
	var isos []ISOItem
	if err := json.Unmarshal(recISO.Body.Bytes(), &isos); err != nil {
		t.Fatalf("parsing JSON /api/isos fallito: %v", err)
	}
	if len(isos) != 1 || isos[0].RelPath != "iso/penguins-egg-debian-riscv64.iso" || isos[0].ArchHint != "riscv64" {
		t.Fatalf("risposta /api/isos inattesa: %+v", isos)
	}

	// 2. POST /api/vms/10/stop e POST /api/vms/amd64/furnace/stop
	for _, endpoint := range []string{"/api/vms/10/stop", "/api/vms/amd64/furnace/stop"} {
		reqStop := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(`{}`))
		recStop := httptest.NewRecorder()
		srv.Handler().ServeHTTP(recStop, reqStop)
		if recStop.Code != http.StatusOK {
			t.Fatalf("POST %s status = %d, atteso 200: %s", endpoint, recStop.Code, recStop.Body.String())
		}
	}

	// 3. Asset statici embeddati (/, /style.css, /app.js, /xterm.min.js, /xterm.min.css)
	for _, asset := range []string{"/", "/style.css", "/app.js", "/xterm.min.js", "/xterm.min.css"} {
		reqAsset := httptest.NewRequest(http.MethodGet, asset, nil)
		recAsset := httptest.NewRecorder()
		srv.Handler().ServeHTTP(recAsset, reqAsset)
		if recAsset.Code != http.StatusOK || recAsset.Body.Len() == 0 {
			t.Fatalf("GET %s fallito: status=%d len=%d", asset, recAsset.Code, recAsset.Body.Len())
		}
	}
}
