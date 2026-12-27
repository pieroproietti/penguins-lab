package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
		"topbar-pills", "lang-select", "resource-tree", "selected-label", "view-tabs",
		"status-banner", "content-pane", "btn-refresh",
		"act-start", "act-stop", "act-reboot", "act-connect",
		"act-ssh", "act-destroy", "act-create",
		"modal-backdrop", "modal-title", "modal-body", "modal-close",
	}
	for _, id := range requiredStaticIDs {
		if !strings.Contains(htmlSrc, `id="`+id+`"`) {
			t.Errorf("index.html missing element id=%q required by app.js", id)
		}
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
			"title=amd64-eggs (VM 01)",
			"delete-this-file=1",
		}, "\n") + "\n"
		if recOK.Body.String() != wantBody {
			t.Errorf("unexpected .vv body:\ngot:\n%s\nwant:\n%s", recOK.Body.String(), wantBody)
		}
	}
}
