package web

import (
	"bytes"
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func setupWebTestServer(t *testing.T) (*Server, config.Paths) {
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

	_ = os.MkdirAll(paths.ISODir, 0o755)
	_ = os.WriteFile(filepath.Join(paths.ISODir, "penguin-eggs-amd64.iso"), []byte("iso-data"), 0o644)

	kvmDev := filepath.Join(root, "kvm")
	_ = os.WriteFile(kvmDev, []byte{}, 0o660)

	srv, err := NewServer(paths, Options{
		HostArch: "amd64",
		KVMPath:  kvmDev,
		DiskCreator: func(diskPath, _ string, _ io.Writer) error {
			return os.WriteFile(diskPath, []byte("qcow2"), 0o644)
		},
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	return srv, paths
}

func TestWebAPIEndpointsHostVMsAndISOs(t *testing.T) {
	srv, _ := setupWebTestServer(t)
	h := srv.Handler()

	// 1. GET / (embedded static UI)
	reqUI := httptest.NewRequest(http.MethodGet, "/", nil)
	recUI := httptest.NewRecorder()
	h.ServeHTTP(recUI, reqUI)
	if recUI.Code != http.StatusOK || !strings.Contains(recUI.Body.String(), "Penguins Lab") {
		t.Fatalf("GET / failed: code=%d", recUI.Code)
	}

	// 2. GET /api/host
	reqHost := httptest.NewRequest(http.MethodGet, "/api/host", nil)
	recHost := httptest.NewRecorder()
	h.ServeHTTP(recHost, reqHost)
	if recHost.Code != http.StatusOK {
		t.Fatalf("GET /api/host code=%d", recHost.Code)
	}
	var hostResp HostResponse
	if err := json.Unmarshal(recHost.Body.Bytes(), &hostResp); err != nil {
		t.Fatalf("unmarshal /api/host: %v", err)
	}
	if hostResp.HostArch != "amd64" || !hostResp.KVMAvailable || len(hostResp.Archs) != 4 {
		t.Fatalf("unexpected HostResponse: %+v", hostResp)
	}
	for _, a := range hostResp.Archs {
		wantAccel := "TCG"
		if a.Name == "amd64" {
			wantAccel = "KVM"
		}
		if a.Accel != wantAccel {
			t.Errorf("arch %s accel=%s, want %s", a.Name, a.Accel, wantAccel)
		}
	}

	// 3. GET /api/vms initially empty
	reqVMs0 := httptest.NewRequest(http.MethodGet, "/api/vms", nil)
	recVMs0 := httptest.NewRecorder()
	h.ServeHTTP(recVMs0, reqVMs0)
	if recVMs0.Code != http.StatusOK || strings.TrimSpace(recVMs0.Body.String()) != "[]" {
		t.Fatalf("initial GET /api/vms expected [], got: %s", recVMs0.Body.String())
	}

	// 4. POST /api/vms (auto-VMID for amd64 -> 10 with default 16G disk, and riscv64 -> 40 with custom 48G disk)
	for _, payload := range []string{
		`{"arch":"riscv64","profile":"test","disk_size":"48G"}`,
		`{"arch":"x86_64","profile":"eggs"}`,
	} {
		reqCreate := httptest.NewRequest(http.MethodPost, "/api/vms", bytes.NewBufferString(payload))
		recCreate := httptest.NewRecorder()
		h.ServeHTTP(recCreate, reqCreate)
		if recCreate.Code != http.StatusCreated {
			t.Fatalf("POST /api/vms (%s) failed: code=%d body=%s", payload, recCreate.Code, recCreate.Body.String())
		}
	}

	// 5. GET /api/vms sorted by VMID (10 before 40)
	reqVMs := httptest.NewRequest(http.MethodGet, "/api/vms", nil)
	recVMs := httptest.NewRecorder()
	h.ServeHTTP(recVMs, reqVMs)
	var vms []vm.VMStatus
	if err := json.Unmarshal(recVMs.Body.Bytes(), &vms); err != nil {
		t.Fatalf("unmarshal /api/vms: %v", err)
	}
	if len(vms) != 2 || vms[0].VMID != 10 || vms[0].Accel != "KVM" || vms[0].DiskSize != "16G" ||
		vms[1].VMID != 40 || vms[1].Accel != "TCG" || vms[1].DiskSize != "48G" {
		t.Fatalf("unexpected VM list: %+v", vms)
	}
	if vms[0].Status != "stopped" || vms[0].CPUs != 4 || vms[0].MaxMem != 4*1024*1024*1024 || vms[0].MaxDisk != 16*1024*1024*1024 {
		t.Fatalf("unexpected Proxmox-aligned fields on VM 10: %+v", vms[0])
	}
	if vms[1].MaxDisk != 48*1024*1024*1024 || vms[1].Disk != vms[1].DiskBytes {
		t.Fatalf("unexpected Proxmox-aligned disk fields on VM 40: %+v", vms[1])
	}

	// 6. GET /api/isos
	reqISOs := httptest.NewRequest(http.MethodGet, "/api/isos", nil)
	recISOs := httptest.NewRecorder()
	h.ServeHTTP(recISOs, reqISOs)
	var isos []vm.ISOInfo
	if err := json.Unmarshal(recISOs.Body.Bytes(), &isos); err != nil || len(isos) != 1 || isos[0].ArchHint != "amd64" {
		t.Fatalf("unexpected GET /api/isos: %+v err=%v", isos, err)
	}

	// 7. DELETE /api/vms/10
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/vms/10", nil)
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE /api/vms/10 failed: code=%d body=%s", recDel.Code, recDel.Body.String())
	}
}

func TestWebISOSelectionPersistenceAndCanonicalPaths(t *testing.T) {
	srv, paths := setupWebTestServer(t)
	h := srv.Handler()

	// Simulate ./iso as a symlink to an external directory (e.g. /var/lib/vz/template/iso)
	_ = os.RemoveAll(paths.ISODir)
	extISODir := filepath.Join(t.TempDir(), "pve-template-iso")
	if err := os.MkdirAll(extISODir, 0o755); err != nil {
		t.Fatal(err)
	}
	isoA := "egg-of-debian-loong64.iso"
	isoB := "egg-of-alpine-amd64.iso"
	_ = os.WriteFile(filepath.Join(extISODir, isoA), []byte("iso-a"), 0o644)
	_ = os.WriteFile(filepath.Join(extISODir, isoB), []byte("iso-b"), 0o644)
	if err := os.Symlink(extISODir, paths.ISODir); err != nil {
		t.Fatalf("symlink iso dir: %v", err)
	}

	// GET /api/isos must return rel_path "iso/<name>"
	reqISOs := httptest.NewRequest(http.MethodGet, "/api/isos", nil)
	recISOs := httptest.NewRecorder()
	h.ServeHTTP(recISOs, reqISOs)
	var isos []vm.ISOInfo
	if err := json.Unmarshal(recISOs.Body.Bytes(), &isos); err != nil || len(isos) != 2 {
		t.Fatalf("GET /api/isos on symlink failed: len=%d err=%v", len(isos), err)
	}
	wantRelA := "iso/" + isoA
	wantRelB := "iso/" + isoB

	// POST /api/vms with "./iso/<name>" -> must store and return "iso/<name>" (matching rel_path)
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/vms",
		bytes.NewBufferString(`{"arch":"loong64","profile":"furnace","iso":"./iso/`+isoA+`"}`))
	recCreate := httptest.NewRecorder()
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("POST /api/vms failed: code=%d body=%s", recCreate.Code, recCreate.Body.String())
	}
	var createResp ActionResponse
	if err := json.Unmarshal(recCreate.Body.Bytes(), &createResp); err != nil {
		t.Fatal(err)
	}
	if createResp.VM == nil || createResp.VM.ISO != wantRelA {
		t.Fatalf("POST /api/vms ISO=%v, want %q", createResp.VM, wantRelA)
	}

	// PATCH /api/vms/30 with bare filename "<name>" -> normalized to "iso/<name>"
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/vms/30",
		bytes.NewBufferString(`{"iso":"`+isoB+`"}`))
	recPatch := httptest.NewRecorder()
	h.ServeHTTP(recPatch, reqPatch)
	if recPatch.Code != http.StatusOK {
		t.Fatalf("PATCH /api/vms/30 failed: code=%d body=%s", recPatch.Code, recPatch.Body.String())
	}
	var patchResp ActionResponse
	_ = json.Unmarshal(recPatch.Body.Bytes(), &patchResp)
	if patchResp.VM == nil || patchResp.VM.ISO != wantRelB {
		t.Fatalf("PATCH /api/vms/30 ISO=%v, want %q", patchResp.VM, wantRelB)
	}

	// PUT /api/vms/30 with resolved absolute symlink path -> still normalized to "iso/<name>"
	absSymlinkISO := filepath.ToSlash(filepath.Join(extISODir, isoA))
	reqPut := httptest.NewRequest(http.MethodPut, "/api/vms/30",
		bytes.NewBufferString(`{"iso":"`+absSymlinkISO+`"}`))
	recPut := httptest.NewRecorder()
	h.ServeHTTP(recPut, reqPut)
	if recPut.Code != http.StatusOK {
		t.Fatalf("PUT /api/vms/30 failed: code=%d body=%s", recPut.Code, recPut.Body.String())
	}

	// GET /api/vms must report wantRelA
	reqList := httptest.NewRequest(http.MethodGet, "/api/vms", nil)
	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, reqList)
	var vms []vm.VMStatus
	_ = json.Unmarshal(recList.Body.Bytes(), &vms)
	if len(vms) != 1 || vms[0].ISO != wantRelA {
		t.Fatalf("GET /api/vms ISO=%+v, want %q", vms, wantRelA)
	}

	// PATCH /api/vms/30 with {"iso":""} must clear the ISO cleanly
	reqClear := httptest.NewRequest(http.MethodPatch, "/api/vms/30",
		bytes.NewBufferString(`{"iso":""}`))
	recClear := httptest.NewRecorder()
	h.ServeHTTP(recClear, reqClear)
	if recClear.Code != http.StatusOK {
		t.Fatalf("PATCH clear ISO failed: code=%d body=%s", recClear.Code, recClear.Body.String())
	}
	var clearResp ActionResponse
	_ = json.Unmarshal(recClear.Body.Bytes(), &clearResp)
	if clearResp.VM == nil || clearResp.VM.ISO != "" {
		t.Fatalf("expected empty ISO after clear, got %+v", clearResp.VM)
	}
}

func TestEmbeddedFrontendAssetsSyntaxAndDOMBindings(t *testing.T) {
	srv, _ := setupWebTestServer(t)
	h := srv.Handler()

	fetchAsset := func(path string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s code=%d", path, rec.Code)
		}
		return rec.Body.String()
	}

	htmlSrc := fetchAsset("/")
	jsSrc := fetchAsset("/app.js")
	_ = fetchAsset("/style.css")

	if !strings.Contains(htmlSrc, "__labReportFatalError") {
		t.Errorf("index.html missing global error handler __labReportFatalError")
	}

	requiredStaticIDs := []string{
		"topbar-pills", "lang-select", "btn-refresh", "act-create",
		"sidebar-server-view", "resource-tree",
		"selected-label", "view-tabs", "status-banner", "content-pane",
		"act-start", "act-stop", "act-stop-caret", "stop-menu",
		"act-console", "act-delete",
		"task-panel", "task-toggle", "task-drawer", "task-tbody",
		"modal-backdrop", "modal-title", "modal-body", "modal-close",
	}
	for _, id := range requiredStaticIDs {
		if !strings.Contains(htmlSrc, `id="`+id+`"`) {
			t.Errorf("index.html missing element id=%q required by app.js", id)
		}
	}

	// Verify strictly 3 secondary sub-nav tabs: summary, hardware, logs
	tabRe := regexp.MustCompile(`data-tab="([^"]+)"`)
	tabMatches := tabRe.FindAllStringSubmatch(htmlSrc, -1)
	if len(tabMatches) != 3 || tabMatches[0][1] != "summary" || tabMatches[1][1] != "hardware" || tabMatches[2][1] != "logs" {
		t.Errorf("index.html expected strictly 3 tabs [summary, hardware, logs], got %v", tabMatches)
	}

	assertBalancedJSTokens(t, "app.js", jsSrc)

	if strings.Contains(jsSrc, "spice://") {
		t.Errorf("app.js must no longer depend on the spice:// URI scheme")
	}
	if !strings.Contains(jsSrc, "/spice") {
		t.Errorf("app.js must use the /api/vms/{vmid}/spice endpoint")
	}
	if !strings.Contains(jsSrc, `name="disk_size" value="16G"`) || strings.Contains(jsSrc, `"32G"`) {
		t.Errorf("app.js must default disk_size to 16G in the Create VM modal")
	}

	if start := strings.Index(htmlSrc, "<script>"); start >= 0 {
		body := htmlSrc[start+len("<script>"):]
		if end := strings.Index(body, "</script>"); end >= 0 {
			assertBalancedJSTokens(t, "index.html inline <script>", body[:end])
		}
	}

	// Verify header <select id="lang-select"> includes all 13 native labels and RTL/localStorage hooks in app.js
	for _, loc := range i18n.Locales() {
		wantOpt := `value="` + loc.Code + `"`
		if !strings.Contains(htmlSrc, wantOpt) || !strings.Contains(htmlSrc, loc.NativeLabel) {
			t.Errorf("index.html language <select> missing option %s (%s)", loc.Code, loc.NativeLabel)
		}
	}
	for _, hook := range []string{
		"navigator.language",
		"localStorage",
		"/api/i18n/",
		`document.documentElement.dir = code === "fa" ? "rtl" : "ltr"`,
	} {
		if !strings.Contains(jsSrc, hook) {
			t.Errorf("app.js missing i18n integration hook %q", hook)
		}
	}
}

func TestWebI18nCatalogEndpoint(t *testing.T) {
	srv, _ := setupWebTestServer(t)
	h := srv.Handler()

	enRef := i18n.Catalog("en")
	if len(enRef) == 0 {
		t.Fatal("empty reference en catalog")
	}

	for _, code := range append(i18n.Codes(), "zh-CN", "pt_BR", "unknown") {
		req := httptest.NewRequest(http.MethodGet, "/api/i18n/"+code, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/i18n/%s status = %d, want 200", code, rec.Code)
		}
		var got map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("GET /api/i18n/%s invalid JSON: %v", code, err)
		}
		if len(got) != len(enRef) {
			t.Errorf("GET /api/i18n/%s key count = %d, want %d", code, len(got), len(enRef))
		}
		if code == "unknown" && got["web.topbar.refresh"] != enRef["web.topbar.refresh"] {
			t.Errorf("GET /api/i18n/unknown did not fall back to en: got %q, want %q",
				got["web.topbar.refresh"], enRef["web.topbar.refresh"])
		}
	}

	// Verify every t("web....") lookup in app.js exists in en.json.
	reqJS := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	recJS := httptest.NewRecorder()
	h.ServeHTTP(recJS, reqJS)
	tCallRe := regexp.MustCompile(`\bt\(\s*"(web\.[a-zA-Z0-9_.]+)"`)
	matches := tCallRe.FindAllStringSubmatch(recJS.Body.String(), -1)
	if len(matches) == 0 {
		t.Fatal("expected t(\"web.*\") lookups in app.js")
	}
	for _, m := range matches {
		key := m[1]
		if _, ok := enRef[key]; !ok {
			t.Errorf("app.js references translation key %q missing from en.json", key)
		}
	}
}

func assertBalancedJSTokens(t *testing.T, name, src string) {
	t.Helper()

	type bracket struct {
		ch   byte
		line int
	}
	var stack []bracket
	line := 1
	prevSig := byte(0)

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if ch == '\n' {
			line++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			continue
		}
		// Single-line comment
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i+1 < len(src) && src[i+1] != '\n' {
				i++
			}
			continue
		}
		// Multi-line comment
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			startLine := line
			i += 2
			closed := false
			for i+1 < len(src) {
				if src[i] == '\n' {
					line++
				}
				if src[i] == '*' && src[i+1] == '/' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				t.Fatalf("%s:%d unclosed /* comment", name, startLine)
			}
			continue
		}
		// Strings and template literals
		if ch == '\'' || ch == '"' || ch == '`' {
			quote := ch
			startLine := line
			i++
			closed := false
			for i < len(src) {
				c := src[i]
				if c == '\\' {
					i += 2
					continue
				}
				if c == '\n' {
					if quote != '`' {
						t.Fatalf("%s:%d unterminated %c string before end of line", name, startLine, quote)
					}
					line++
				}
				if c == quote {
					closed = true
					break
				}
				i++
			}
			if !closed {
				t.Fatalf("%s:%d unclosed %c string", name, startLine, quote)
			}
			prevSig = 'S'
			continue
		}
		// Regex literal (e.g. .replace(/&/g, ...))
		if ch == '/' && strings.ContainsRune("(,=:!&|?{;", rune(prevSig)) {
			startLine := line
			i++
			inClass := false
			closed := false
			for i < len(src) {
				c := src[i]
				if c == '\\' {
					i += 2
					continue
				}
				if c == '\n' {
					t.Fatalf("%s:%d unterminated regex literal", name, startLine)
				}
				if c == '[' {
					inClass = true
				} else if c == ']' {
					inClass = false
				} else if c == '/' && !inClass {
					closed = true
					break
				}
				i++
			}
			if !closed {
				t.Fatalf("%s:%d unclosed regex literal", name, startLine)
			}
			prevSig = 'R'
			continue
		}

		switch ch {
		case '(', '[', '{':
			stack = append(stack, bracket{ch: ch, line: line})
		case ')', ']', '}':
			want := byte('(')
			if ch == ']' {
				want = '['
			} else if ch == '}' {
				want = '{'
			}
			if len(stack) == 0 || stack[len(stack)-1].ch != want {
				t.Fatalf("%s:%d unbalanced closing bracket %q", name, line, ch)
			}
			stack = stack[:len(stack)-1]
		}
		prevSig = ch
	}

	if len(stack) > 0 {
		top := stack[len(stack)-1]
		t.Fatalf("%s:%d unclosed bracket %q", name, top.line, top.ch)
	}
}

func TestWebSpiceVVDownloadEndpoint(t *testing.T) {
	srv, paths := setupWebTestServer(t)
	h := srv.Handler()

	// 1. Invalid VMID -> 400
	reqBad := httptest.NewRequest(http.MethodGet, "/api/vms/999/spice", nil)
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/vms/999/spice code=%d, want 400", recBad.Code)
	}

	// 2. Non-existent VM -> 404
	req404 := httptest.NewRequest(http.MethodGet, "/api/vms/01/spice", nil)
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("GET /api/vms/01/spice (missing) code=%d, want 404", rec404.Code)
	}

	// Create VM 01 (amd64/eggs)
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/vms",
		bytes.NewBufferString(`{"arch":"amd64","profile":"eggs","vmid":1}`))
	recCreate := httptest.NewRecorder()
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("POST /api/vms failed: code=%d body=%s", recCreate.Code, recCreate.Body.String())
	}

	// 3. Existing stopped VM -> 409 Conflict
	req409 := httptest.NewRequest(http.MethodGet, "/api/vms/01/spice", nil)
	rec409 := httptest.NewRecorder()
	h.ServeHTTP(rec409, req409)
	if rec409.Code != http.StatusConflict {
		t.Fatalf("GET /api/vms/01/spice (stopped) code=%d, want 409; body=%s", rec409.Code, rec409.Body.String())
	}

	// Simulate active QEMU process for VM 01
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatalf("sleep not found in PATH: %v", err)
	}
	fakeQemu := filepath.Join(t.TempDir(), "qemu-system-x86_64")
	if err := os.Symlink(sleepBin, fakeQemu); err != nil {
		t.Fatalf("symlink fake qemu: %v", err)
	}
	proc := exec.Command(fakeQemu, "60")
	if err := proc.Start(); err != nil {
		t.Fatalf("start mock qemu process: %v", err)
	}
	t.Cleanup(func() {
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
	})

	if err := os.MkdirAll(paths.RunDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.RunDir, "01.pid"), []byte(strconv.Itoa(proc.Process.Pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. Running VM -> 200 OK with virt-viewer INI headers and body
	for _, target := range []string{"/api/vms/01/spice", "/api/vms/1/spice"} {
		reqOK := httptest.NewRequest(http.MethodGet, target, nil)
		recOK := httptest.NewRecorder()
		h.ServeHTTP(recOK, reqOK)
		if recOK.Code != http.StatusOK {
			t.Fatalf("GET %s code=%d, want 200; body=%s", target, recOK.Code, recOK.Body.String())
		}

		if gotCT := recOK.Header().Get("Content-Type"); gotCT != "application/x-virt-viewer; charset=utf-8" {
			t.Errorf("Content-Type = %q, want %q", gotCT, "application/x-virt-viewer; charset=utf-8")
		}
		if gotCD := recOK.Header().Get("Content-Disposition"); gotCD != `attachment; filename="vm-01.vv"` {
			t.Errorf("Content-Disposition = %q, want %q", gotCD, `attachment; filename="vm-01.vv"`)
		}
		if gotCC := recOK.Header().Get("Cache-Control"); gotCC != "no-store" {
			t.Errorf("Cache-Control = %q, want %q", gotCC, "no-store")
		}

		wantBody := strings.Join([]string{
			"[virt-viewer]",
			"type=spice",
			"host=127.0.0.1",
			"port=5901",
			"title=VM 01 - eggs",
			"delete-this-file=1",
		}, "\n") + "\n"
		if recOK.Body.String() != wantBody {
			t.Errorf("unexpected .vv body:\ngot:\n%s\nwant:\n%s", recOK.Body.String(), wantBody)
		}
	}
}

func TestWebHardwareEditAndTasksEndpoint(t *testing.T) {
	srv, paths := setupWebTestServer(t)
	h := srv.Handler()

	// Create VM 10 (amd64/test)
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/vms",
		bytes.NewBufferString(`{"arch":"amd64","profile":"test"}`))
	recCreate := httptest.NewRecorder()
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("POST /api/vms failed: code=%d body=%s", recCreate.Code, recCreate.Body.String())
	}

	// Edit hardware specs while stopped: 6 cores, 8G RAM, 32G disk, SSH port 2299, disk-first boot
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"smp":6,"ram":"8G","disk_size":"32G","ssh_port":2299,"boot":"order=scsi0;ide2"}`))
	recPatch := httptest.NewRecorder()
	h.ServeHTTP(recPatch, reqPatch)
	if recPatch.Code != http.StatusOK {
		t.Fatalf("PATCH /api/vms/10 hardware failed: code=%d body=%s", recPatch.Code, recPatch.Body.String())
	}
	var patchResp ActionResponse
	if err := json.Unmarshal(recPatch.Body.Bytes(), &patchResp); err != nil {
		t.Fatal(err)
	}
	if patchResp.VM == nil || patchResp.VM.SMP != 6 || patchResp.VM.CPUs != 6 ||
		patchResp.VM.RAM != "8G" || patchResp.VM.MaxMem != 8*1024*1024*1024 ||
		patchResp.VM.DiskSize != "32G" || patchResp.VM.MaxDisk != 32*1024*1024*1024 ||
		patchResp.VM.SSHPort != 2299 || patchResp.VM.Boot != "order=scsi0;ide2" {
		t.Fatalf("unexpected updated VMStatus: %+v", patchResp.VM)
	}

	// Shrinking qcow2 disk must fail with 400 Bad Request
	reqShrink := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"disk_size":"16G"}`))
	recShrink := httptest.NewRecorder()
	h.ServeHTTP(recShrink, reqShrink)
	if recShrink.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when shrinking qcow2 disk, got %d (%s)", recShrink.Code, recShrink.Body.String())
	}

	// Simulate running QEMU process on VM 10 -> hardware edits must fail with 409 Conflict
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatalf("sleep not found: %v", err)
	}
	fakeQemu := filepath.Join(t.TempDir(), "qemu-system-x86_64")
	if err := os.Symlink(sleepBin, fakeQemu); err != nil {
		t.Fatalf("symlink fake qemu: %v", err)
	}
	proc := exec.Command(fakeQemu, "60")
	if err := proc.Start(); err != nil {
		t.Fatalf("start mock qemu: %v", err)
	}
	t.Cleanup(func() {
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
	})
	_ = os.MkdirAll(paths.RunDir, 0o755)
	_ = os.WriteFile(filepath.Join(paths.RunDir, "10.pid"), []byte(strconv.Itoa(proc.Process.Pid)+"\n"), 0o644)

	reqWhileRunning := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"smp":2}`))
	recWhileRunning := httptest.NewRecorder()
	h.ServeHTTP(recWhileRunning, reqWhileRunning)
	if recWhileRunning.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict editing running VM hardware, got %d (%s)", recWhileRunning.Code, recWhileRunning.Body.String())
	}

	// Verify running VM reports Proxmox status, pid, and uptime/mem metrics
	reqList := httptest.NewRequest(http.MethodGet, "/api/vms", nil)
	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, reqList)
	var vms []vm.VMStatus
	if err := json.Unmarshal(recList.Body.Bytes(), &vms); err != nil || len(vms) != 1 {
		t.Fatalf("GET /api/vms failed: %v", err)
	}
	if vms[0].Status != "running" || vms[0].PID != proc.Process.Pid || vms[0].Uptime < 0 {
		t.Fatalf("unexpected running VM metrics: %+v", vms[0])
	}

	// Verify live VM name editing (Proxmox fast_plug_option 'name') succeeds even while VM 10 is running
	reqLiveRename := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"name":"trixie-live"}`))
	recLiveRename := httptest.NewRecorder()
	h.ServeHTTP(recLiveRename, reqLiveRename)
	if recLiveRename.Code != http.StatusOK {
		t.Fatalf("expected 200 OK renaming running VM, got %d (%s)", recLiveRename.Code, recLiveRename.Body.String())
	}
	var renameResp ActionResponse
	if err := json.Unmarshal(recLiveRename.Body.Bytes(), &renameResp); err != nil {
		t.Fatal(err)
	}
	if renameResp.VM == nil || renameResp.VM.Name != "trixie-live" || renameResp.VM.Profile != "trixie-live" {
		t.Fatalf("expected VM name 'trixie-live', got %+v", renameResp.VM)
	}
	conf10Raw, _ := os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(conf10Raw), "name: trixie-live\n") {
		t.Fatalf("expected 'name: trixie-live' persisted in 10.conf, got:\n%s", string(conf10Raw))
	}

	// Proxmox-style PUT /api/vms/10/config with {"delete":"name"} resets name to vm-10 live
	reqResetName := httptest.NewRequest(http.MethodPut, "/api/vms/10/config",
		bytes.NewBufferString(`{"delete":"name"}`))
	recResetName := httptest.NewRecorder()
	h.ServeHTTP(recResetName, reqResetName)
	if recResetName.Code != http.StatusOK {
		t.Fatalf("PUT /api/vms/10/config delete=name failed: %d (%s)", recResetName.Code, recResetName.Body.String())
	}
	var resetResp ActionResponse
	_ = json.Unmarshal(recResetName.Body.Bytes(), &resetResp)
	if resetResp.VM == nil || resetResp.VM.Name != "vm-10" {
		t.Fatalf("expected default name 'vm-10' after delete=name, got %+v", resetResp.VM)
	}

	// Creating VMs without explicit name auto-assigns vm-11, vm-12 without collision
	reqAutoCreate := httptest.NewRequest(http.MethodPost, "/api/vms",
		bytes.NewBufferString(`{"arch":"amd64"}`))
	recAutoCreate := httptest.NewRecorder()
	h.ServeHTTP(recAutoCreate, reqAutoCreate)
	if recAutoCreate.Code != http.StatusCreated {
		t.Fatalf("POST /api/vms auto-name failed: %d (%s)", recAutoCreate.Code, recAutoCreate.Body.String())
	}
	var autoCreateResp ActionResponse
	_ = json.Unmarshal(recAutoCreate.Body.Bytes(), &autoCreateResp)
	if autoCreateResp.VM == nil || autoCreateResp.VM.VMID != 11 || autoCreateResp.VM.Name != "vm-11" {
		t.Fatalf("expected auto-named VM 11 ('vm-11'), got %+v", autoCreateResp.VM)
	}

	// Duplicate name on the same architecture must fail with 400 Bad Request
	reqDupRename := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"name":"vm-11"}`))
	recDupRename := httptest.NewRecorder()
	h.ServeHTTP(recDupRename, reqDupRename)
	if recDupRename.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for duplicate VM name on same arch, got %d (%s)", recDupRename.Code, recDupRename.Body.String())
	}

	// Re-trigger failed hardware edit while running so newest task check below remains deterministic
	reqWhileRunning2 := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"smp":2}`))
	recWhileRunning2 := httptest.NewRecorder()
	h.ServeHTTP(recWhileRunning2, reqWhileRunning2)
	if recWhileRunning2.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict editing running VM hardware, got %d", recWhileRunning2.Code)
	}

	// Verify GET /api/tasks recorded recent tasks newest-first
	reqTasks := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	recTasks := httptest.NewRecorder()
	h.ServeHTTP(recTasks, reqTasks)
	if recTasks.Code != http.StatusOK {
		t.Fatalf("GET /api/tasks code=%d", recTasks.Code)
	}
	var tasks []TaskEntry
	if err := json.Unmarshal(recTasks.Body.Bytes(), &tasks); err != nil {
		t.Fatalf("unmarshal /api/tasks: %v", err)
	}
	if len(tasks) < 3 {
		t.Fatalf("expected >= 3 tasks recorded, got %d: %+v", len(tasks), tasks)
	}
	if tasks[0].OK || !strings.HasPrefix(tasks[0].Status, "ERROR:") {
		t.Errorf("expected newest task to reflect failed edit while running, got %+v", tasks[0])
	}
	if !tasks[len(tasks)-1].OK || tasks[len(tasks)-1].Action != "create" {
		t.Errorf("expected earliest task to be OK create, got %+v", tasks[len(tasks)-1])
	}
}


func TestWebPageTitleAndLiveCDROMHotSwapEndpoints(t *testing.T) {
	srv, paths := setupWebTestServer(t)
	h := srv.Handler()

	// 1. Verify GET / renders "<hostname>: lab" as the page <title>
	wantTitle := "<title>" + srv.nodeName() + ": lab</title>"
	reqRoot := httptest.NewRequest(http.MethodGet, "/", nil)
	recRoot := httptest.NewRecorder()
	h.ServeHTTP(recRoot, reqRoot)
	if recRoot.Code != http.StatusOK || !strings.Contains(recRoot.Body.String(), wantTitle) {
		t.Fatalf("GET / expected title %q, got body snippet:\n%.300s", wantTitle, recRoot.Body.String())
	}

	// Verify app.js sets document.title = hostName + ": lab" and renders live CD-ROM controls
	reqJS := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	recJS := httptest.NewRecorder()
	h.ServeHTTP(recJS, reqJS)
	jsSrc := recJS.Body.String()
	for _, needle := range []string{
		`hostName + ": lab"`,
		`data-hw-eject="iso"`,
		`/cdrom/eject`,
	} {
		if !strings.Contains(jsSrc, needle) {
			t.Errorf("app.js missing expected token %q", needle)
		}
	}

	// Prepare two ISOs in paths.ISODir
	isoOne := "debian-live-amd64.iso"
	isoTwo := "rescue-amd64.iso"
	_ = os.WriteFile(filepath.Join(paths.ISODir, isoOne), []byte("iso-1"), 0o644)
	_ = os.WriteFile(filepath.Join(paths.ISODir, isoTwo), []byte("iso-2"), 0o644)

	// Create VM 10 (amd64/hotswap) without ISO
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/vms",
		bytes.NewBufferString(`{"arch":"amd64","profile":"hotswap"}`))
	recCreate := httptest.NewRecorder()
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("POST /api/vms failed: code=%d body=%s", recCreate.Code, recCreate.Body.String())
	}
	// JSON must explicitly include "iso":"" when no ISO is mounted
	if !strings.Contains(recCreate.Body.String(), `"iso":""`) {
		t.Errorf("expected explicit \"iso\":\"\" in VM JSON when ejected, got: %s", recCreate.Body.String())
	}

	// 2. Offline insert via POST /api/vms/10/cdrom and offline eject via POST /api/vms/10/cdrom/eject
	reqOffMount := httptest.NewRequest(http.MethodPost, "/api/vms/10/cdrom",
		bytes.NewBufferString(`{"iso":"`+isoOne+`"}`))
	recOffMount := httptest.NewRecorder()
	h.ServeHTTP(recOffMount, reqOffMount)
	if recOffMount.Code != http.StatusOK {
		t.Fatalf("offline POST /api/vms/10/cdrom failed: %d %s", recOffMount.Code, recOffMount.Body.String())
	}
	var offMountResp ActionResponse
	_ = json.Unmarshal(recOffMount.Body.Bytes(), &offMountResp)
	if offMountResp.VM == nil || offMountResp.VM.ISO != "iso/"+isoOne {
		t.Fatalf("offline mount ISO = %+v, want iso/%s", offMountResp.VM, isoOne)
	}

	reqOffEject := httptest.NewRequest(http.MethodPost, "/api/vms/10/cdrom/eject", nil)
	recOffEject := httptest.NewRecorder()
	h.ServeHTTP(recOffEject, reqOffEject)
	if recOffEject.Code != http.StatusOK {
		t.Fatalf("offline POST /api/vms/10/cdrom/eject failed: %d %s", recOffEject.Code, recOffEject.Body.String())
	}
	var offEjectResp ActionResponse
	_ = json.Unmarshal(recOffEject.Body.Bytes(), &offEjectResp)
	if offEjectResp.VM == nil || offEjectResp.VM.ISO != "" {
		t.Fatalf("offline eject ISO = %+v, want empty", offEjectResp.VM)
	}

	// 3. Simulate running VM 10 with mock QEMU PID and <run_dir>/10.qmp Unix socket
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatalf("sleep not found: %v", err)
	}
	// Use a short socket directory under /tmp because Unix domain socket paths have a 108-byte sun_path limit.
	shortRunDir, err := os.MkdirTemp("/tmp", "plab-qmp-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortRunDir) })
	srv.paths.RunDir = shortRunDir
	paths.RunDir = shortRunDir

	fakeQemu := filepath.Join(shortRunDir, "qemu-system-x86_64")
	if err := os.Symlink(sleepBin, fakeQemu); err != nil {
		t.Fatal(err)
	}
	proc := exec.Command(fakeQemu, "60")
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
	})
	_ = os.WriteFile(filepath.Join(paths.RunDir, "10.pid"), []byte(strconv.Itoa(proc.Process.Pid)+"\n"), 0o644)

	qmpSock := filepath.Join(paths.RunDir, "10.qmp")
	ln, err := net.Listen("unix", qmpSock)
	if err != nil {
		t.Fatalf("listen %s: %v", qmpSock, err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var (
		qmpMu      sync.Mutex
		liveMedium string
	)
	go func() {
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte(`{"QMP":{"version":{"qemu":{"major":11}}}}` + "\n"))
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req struct {
						Execute   string         `json:"execute"`
						Arguments map[string]any `json:"arguments"`
					}
					if json.Unmarshal(sc.Bytes(), &req) != nil {
						continue
					}
					switch req.Execute {
					case "qmp_capabilities":
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "query-status":
						_, _ = c.Write([]byte(`{"return":{"running":true,"status":"running"}}` + "\n"))
					case "blockdev-change-medium":
						qmpMu.Lock()
						liveMedium, _ = req.Arguments["filename"].(string)
						qmpMu.Unlock()
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "eject":
						qmpMu.Lock()
						liveMedium = ""
						qmpMu.Unlock()
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					case "query-block":
						qmpMu.Lock()
						cur := liveMedium
						qmpMu.Unlock()
						if cur == "" {
							_, _ = c.Write([]byte(`{"return":[{"device":"cdrom0","qdev":"cdrom0","removable":true,"tray_open":true}]}` + "\n"))
						} else {
							resp, _ := json.Marshal(map[string]any{
								"return": []map[string]any{{
									"device":    "cdrom0",
									"qdev":      "cdrom0",
									"removable": true,
									"inserted":  map[string]any{"file": cur, "ro": true},
								}},
							})
							_, _ = c.Write(append(resp, '\n'))
						}
					default:
						_, _ = c.Write([]byte(`{"return":{}}` + "\n"))
					}
				}
			}(conn)
		}
	}()

	// Live insert ISO 1 via PATCH /api/vms/10 while VM is running!
	reqLiveInsert := httptest.NewRequest(http.MethodPatch, "/api/vms/10",
		bytes.NewBufferString(`{"iso":"`+isoOne+`"}`))
	recLiveInsert := httptest.NewRecorder()
	h.ServeHTTP(recLiveInsert, reqLiveInsert)
	if recLiveInsert.Code != http.StatusOK {
		t.Fatalf("live PATCH /api/vms/10 ISO insert failed: %d %s", recLiveInsert.Code, recLiveInsert.Body.String())
	}
	var liveInsResp ActionResponse
	_ = json.Unmarshal(recLiveInsert.Body.Bytes(), &liveInsResp)
	if liveInsResp.VM == nil || !liveInsResp.VM.Running || liveInsResp.VM.ISO != "iso/"+isoOne {
		t.Fatalf("live insert response unexpected: %+v", liveInsResp.VM)
	}

	// Live swap to ISO 2 via POST /api/vms/10/cdrom while VM is running!
	reqLiveSwap := httptest.NewRequest(http.MethodPost, "/api/vms/10/cdrom",
		bytes.NewBufferString(`{"iso":"iso/`+isoTwo+`"}`))
	recLiveSwap := httptest.NewRecorder()
	h.ServeHTTP(recLiveSwap, reqLiveSwap)
	if recLiveSwap.Code != http.StatusOK {
		t.Fatalf("live POST /api/vms/10/cdrom swap failed: %d %s", recLiveSwap.Code, recLiveSwap.Body.String())
	}
	confRaw, _ := os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(confRaw), "ide2: iso/"+isoTwo+",media=cdrom\n") {
		t.Fatalf("expected 10.conf updated on live swap:\n%s", string(confRaw))
	}

	// Live eject via POST /api/vms/10/cdrom/eject while VM is running!
	reqLiveEject := httptest.NewRequest(http.MethodPost, "/api/vms/10/cdrom/eject", nil)
	recLiveEject := httptest.NewRecorder()
	h.ServeHTTP(recLiveEject, reqLiveEject)
	if recLiveEject.Code != http.StatusOK {
		t.Fatalf("live POST /api/vms/10/cdrom/eject failed: %d %s", recLiveEject.Code, recLiveEject.Body.String())
	}
	var liveEjResp ActionResponse
	_ = json.Unmarshal(recLiveEject.Body.Bytes(), &liveEjResp)
	if liveEjResp.VM == nil || liveEjResp.VM.ISO != "" || !strings.Contains(recLiveEject.Body.String(), `"iso":""`) {
		t.Fatalf("expected empty \"iso\":\"\" after live eject, got: %s", recLiveEject.Body.String())
	}
	confRaw, _ = os.ReadFile(filepath.Join(paths.QemuServerDir, "10.conf"))
	if !strings.Contains(string(confRaw), "ide2: none,media=cdrom\n") {
		t.Fatalf("expected 10.conf cleared on live eject:\n%s", string(confRaw))
	}

	// Verify Task drawer recorded the live CD-ROM tasks
	reqTasks := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	recTasks := httptest.NewRecorder()
	h.ServeHTTP(recTasks, reqTasks)
	var tasks []TaskEntry
	_ = json.Unmarshal(recTasks.Body.Bytes(), &tasks)
	if len(tasks) < 5 || !tasks[0].OK || !strings.Contains(tasks[0].Description, "Eject ISO") {
		t.Fatalf("expected newest task to be OK Eject ISO, got: %+v", tasks)
	}
}

func TestResolveListenAddrDefaultsStrictlyToLoopback(t *testing.T) {
	if DefaultHost != "127.0.0.1" || DefaultAddr != "127.0.0.1:7006" {
		t.Fatalf("unexpected defaults: host=%q addr=%q", DefaultHost, DefaultAddr)
	}

	cases := []struct {
		addr string
		host string
		port string
		want string
	}{
		{"", "", "", "127.0.0.1:7006"},
		{":7006", "", "", "127.0.0.1:7006"},
		{":8080", "", "", "127.0.0.1:8080"},
		{":0", "", "", "127.0.0.1:0"},
		{"", "", "9006", "127.0.0.1:9006"},
		{"127.0.0.1", "", "", "127.0.0.1:7006"},
		{"127.0.0.1:7006", "", "", "127.0.0.1:7006"},
		{"0.0.0.0", "", "", "0.0.0.0:7006"},
		{"0.0.0.0:8080", "", "", "0.0.0.0:8080"},
		{"", "0.0.0.0", "", "0.0.0.0:7006"},
		{"", "0.0.0.0", "8080", "0.0.0.0:8080"},
		{"::1", "", "", "[::1]:7006"},
		{"[::1]", "", "8080", "[::1]:8080"},
	}

	for _, tc := range cases {
		got, err := ResolveListenAddr(tc.addr, tc.host, tc.port)
		if err != nil {
			t.Fatalf("ResolveListenAddr(%q, %q, %q) error: %v", tc.addr, tc.host, tc.port, err)
		}
		if got != tc.want {
			t.Errorf("ResolveListenAddr(%q, %q, %q) = %q, want %q", tc.addr, tc.host, tc.port, got, tc.want)
		}
	}

	for _, bad := range [][3]string{
		{"127.0.0.1:99999", "", ""},
		{"", "", "99999"},
		{"", "", "notaport"},
		{"[]", "", ""},
	} {
		if got, err := ResolveListenAddr(bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("ResolveListenAddr(%v) = %q, expected error", bad, got)
		}
	}
}
