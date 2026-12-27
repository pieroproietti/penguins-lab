package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func TestDefaultAddrLoopbackOnly(t *testing.T) {
	if DefaultAddr != "127.0.0.1:7006" {
		t.Fatalf("DefaultAddr = %q, atteso 127.0.0.1:7006", DefaultAddr)
	}
}

func TestResolveHostShell(t *testing.T) {
	tmp := t.TempDir()
	customShell := filepath.Join(tmp, "custom-sh")
	if err := os.WriteFile(customShell, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	gotCustom := resolveHostShell(func(k string) string {
		if k == "SHELL" {
			return customShell
		}
		return ""
	})
	if gotCustom != customShell {
		t.Fatalf("resolveHostShell con $SHELL valido = %q, atteso %q", gotCustom, customShell)
	}

	gotFallback := resolveHostShell(func(k string) string {
		if k == "SHELL" {
			return filepath.Join(tmp, "non-existent-shell")
		}
		return ""
	})
	if gotFallback != "/bin/bash" && gotFallback != "/bin/sh" {
		t.Fatalf("resolveHostShell fallback = %q, atteso /bin/bash o /bin/sh", gotFallback)
	}
}

func readWSUntil(t *testing.T, conn *websocket.Conn, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var acc strings.Builder
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("lettura WebSocket fallita cercando %q (ricevuto finora: %q): %v", substr, acc.String(), err)
		}
		acc.Write(msg)
		if strings.Contains(acc.String(), substr) {
			return acc.String()
		}
	}
	t.Fatalf("timeout aspettando %q su WebSocket (ricevuto: %q)", substr, acc.String())
	return ""
}

func TestTerminalHostWebSocketPTYResizeAndCleanup(t *testing.T) {
	paths, fakeKVM := setupWebTestLab(t)
	srv, err := NewServer(paths, Options{
		HostArch: "amd64",
		KVMPath:  fakeKVM,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.shellBin = "/bin/sh"
	t.Cleanup(srv.Close)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/terminal/host?cols=92&rows=31"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("connessione WebSocket /api/terminal/host fallita: %v", err)
	}
	defer conn.Close()

	// Verifica PID della shell PTY e dimensioni iniziali (rows cols = 31 92).
	// Usa printf spezzato così l'echo locale del PTY non matcha il marker prima dell'esecuzione.
	cmdInit := "printf 'SHELLPID=%s\\n' \"$$\"; stty size; printf 'INIT_%s\\n' DONE\n"
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte(cmdInit)); err != nil {
		t.Fatalf("invio comando iniziale fallito: %v", err)
	}

	outInit := readWSUntil(t, conn, "INIT_DONE", 5*time.Second)
	if !strings.Contains(outInit, "31 92") {
		t.Fatalf("dimensione PTY iniziale non applicata, output: %q", outInit)
	}

	rePID := regexp.MustCompile(`SHELLPID=(\d+)`)
	matches := rePID.FindStringSubmatch(outInit)
	if len(matches) < 2 {
		t.Fatalf("impossibile estrarre SHELLPID dall'output: %q", outInit)
	}
	shellPID, err := strconv.Atoi(matches[1])
	if err != nil || shellPID <= 0 {
		t.Fatalf("SHELLPID non valido %q: %v", matches[1], err)
	}

	// Invia messaggio JSON di resize e verifica con `stty size`
	resizeJSON := `{"type":"resize","cols":132,"rows":43}`
	if err := conn.WriteMessage(websocket.TextMessage, []byte(resizeJSON)); err != nil {
		t.Fatalf("invio resize JSON fallito: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("stty size; printf 'RESIZE_%s\\n' DONE\n")); err != nil {
		t.Fatalf("invio verifica resize fallito: %v", err)
	}

	outResize := readWSUntil(t, conn, "RESIZE_DONE", 5*time.Second)
	if !strings.Contains(outResize, "43 132") {
		t.Fatalf("resize PTY non applicato (atteso '43 132'), output: %q", outResize)
	}

	// Chiudi il client WebSocket e verifica la terminazione pulita del processo PTY
	_ = conn.Close()

	deadline := time.Now().Add(3 * time.Second)
	terminated := false
	for time.Now().Before(deadline) {
		kErr := syscall.Kill(shellPID, 0)
		if errors.Is(kErr, syscall.ESRCH) {
			terminated = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !terminated {
		t.Fatalf("il processo PTY (PID %d) è ancora attivo dopo la disconnessione WebSocket", shellPID)
	}
}

func TestTerminalVMWebSocketSSHAndValidation(t *testing.T) {
	paths, fakeKVM := setupWebTestLab(t)
	if _, _, err := config.EnsureVM(paths, "amd64", "furnace", 10); err != nil {
		t.Fatal(err)
	}

	// Crea un finto binario ssh per verificare porta, utente@host e interazione PTY
	fakeSSH := filepath.Join(t.TempDir(), "fake-ssh")
	script := "#!/bin/sh\n" +
		"echo \"FAKE_SSH_ARGS:$* :END_ARGS\"\n" +
		"IFS= read -r line\n" +
		"echo \"ECHO_BACK:$line\"\n"
	if err := os.WriteFile(fakeSSH, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(paths, Options{
		HostArch: "amd64",
		KVMPath:  fakeKVM,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.sshBin = fakeSSH
	t.Cleanup(srv.Close)

	// 1. VMID non valido -> 400
	reqBad := httptest.NewRequest(http.MethodGet, "/api/terminal/vm/abc", nil)
	recBad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/terminal/vm/abc status = %d, atteso 400", recBad.Code)
	}

	// 2. VMID inesistente -> 404
	reqMissing := httptest.NewRequest(http.MethodGet, "/api/terminal/vm/99", nil)
	recMissing := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("GET /api/terminal/vm/99 status = %d, atteso 404", recMissing.Code)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	// 3. Protezione Origin cross-site -> 403
	badHdr := http.Header{}
	badHdr.Set("Origin", "https://evil.example")
	_, respForbidden, err := websocket.DefaultDialer.Dial(wsBase+"/api/terminal/vm/10", badHdr)
	if err == nil {
		t.Fatalf("atteso rifiuto cross-origin WebSocket, ma la connessione è riuscita")
	}
	if respForbidden == nil || respForbidden.StatusCode != http.StatusForbidden {
		t.Fatalf("status cross-origin = %v, atteso 403", respForbidden)
	}

	// 4. Connessione SSH interattiva verso VM 10 (amd64/furnace -> artisan@127.0.0.1:2267)
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/terminal/vm/10?cols=100&rows=30", nil)
	if err != nil {
		t.Fatalf("connessione WebSocket /api/terminal/vm/10 fallita: %v", err)
	}
	defer conn.Close()

	outArgs := readWSUntil(t, conn, ":END_ARGS", 5*time.Second)
	if !strings.Contains(outArgs, "FAKE_SSH_ARGS:") || !strings.Contains(outArgs, "-p 2267") || !strings.Contains(outArgs, "artisan@127.0.0.1") {
		t.Fatalf("argomenti SSH inattesi per VM 10: %q", outArgs)
	}

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("ping-guest\n")); err != nil {
		t.Fatalf("scrittura su PTY SSH fallita: %v", err)
	}
	outEcho := readWSUntil(t, conn, "ECHO_BACK:ping-guest", 5*time.Second)
	if !strings.Contains(outEcho, "ECHO_BACK:ping-guest") {
		t.Fatalf("risposta interattiva PTY SSH inattesa: %q", outEcho)
	}
}
