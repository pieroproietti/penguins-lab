package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

func TestSHA512CryptKnownVectorsAndRoundTrip(t *testing.T) {
	// Official Ulrich Drepper SHA-crypt ($6$) reference test vectors
	vectors := []struct {
		password string
		encoded  string
	}{
		{
			"Hello world!",
			"$6$saltstring$svn8UoSVapNtMuq1ukKS4tPQd8iKwSMHWjl/O817G3uBnIFNjnQJuesI68u4OTLiBFdcbYEdFCoEOfaS35inz1",
		},
		{
			"Hello world!",
			"$6$rounds=10000$saltstringsaltst$OW1/O6BYHV6BcXZu8QVeXbDWra3Oeqh0sbHbbMCVNSnCM/UrjmM0Dp8vOuZeHBy/YTBmSK6H9qs/y3RnOaw5v.",
		},
		{
			"This is just a test",
			"$6$rounds=5000$toolongsaltstrin$lQ8jolhgVRVhY4b5pZKaysCLi0QBxGoNeKQzQ3glMhwllF7oGDZxUhx1yxdYcz/e1JSbq3y6JMxxl8audkUEm0",
		},
	}

	for _, tc := range vectors {
		if !VerifySHA512Crypt(tc.password, tc.encoded) {
			t.Errorf("VerifySHA512Crypt failed on valid Drepper vector: %s", tc.encoded)
		}
		if VerifySHA512Crypt(tc.password+"x", tc.encoded) {
			t.Errorf("VerifySHA512Crypt accepted wrong password for %s", tc.encoded)
		}
	}

	hash, err := HashSHA512Crypt("penguins-lab-secret")
	if err != nil {
		t.Fatalf("HashSHA512Crypt: %v", err)
	}
	if !strings.HasPrefix(hash, "$6$") {
		t.Fatalf("expected $6$ prefix, got %q", hash)
	}
	if !VerifySHA512Crypt("penguins-lab-secret", hash) {
		t.Fatalf("round-trip VerifySHA512Crypt failed for %q", hash)
	}
	if VerifySHA512Crypt("wrong", hash) {
		t.Fatalf("VerifySHA512Crypt accepted wrong password")
	}
}

func TestTicketCSRFAndAPITokenMiddlewareLifecycle(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	fullKeys, err := EnsureKeys(paths, "")
	if err != nil {
		t.Fatalf("EnsureKeys: %v", err)
	}

	// Unprivileged verifier keyring (like labproxy running as www-data, no PrivateKey)
	pubKeys, err := LoadVerifierKeys(paths)
	if err != nil {
		t.Fatalf("LoadVerifierKeys: %v", err)
	}
	if len(pubKeys.PrivateKey) != 0 {
		t.Fatalf("LoadVerifierKeys must not load PrivateKey")
	}
	if _, err := pubKeys.AssembleTicket("root@pam"); err == nil {
		t.Fatalf("AssembleTicket without private key must fail")
	}

	baseTime := time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)
	fullKeys.Now = func() time.Time { return baseTime }
	pubKeys.Now = func() time.Time { return baseTime.Add(15 * time.Minute) }

	ticket, err := fullKeys.AssembleTicket("artisan@pam")
	if err != nil {
		t.Fatalf("AssembleTicket: %v", err)
	}
	if !strings.HasPrefix(ticket, "PVE:artisan@pam:") || !strings.Contains(ticket, "::") {
		t.Fatalf("unexpected ticket format: %q", ticket)
	}
	csrf, err := fullKeys.AssembleCSRFToken("artisan@pam")
	if err != nil {
		t.Fatalf("AssembleCSRFToken: %v", err)
	}

	// 1. Verify ticket & CSRF via public-only keyring
	uid, age, err := pubKeys.VerifyTicket(ticket)
	if err != nil || uid != "artisan@pam" || age != 15*time.Minute {
		t.Fatalf("VerifyTicket = (%q, %v, %v), want artisan@pam, 15m, nil", uid, age, err)
	}
	if err := pubKeys.VerifyCSRFToken("artisan@pam", csrf); err != nil {
		t.Fatalf("VerifyCSRFToken valid failed: %v", err)
	}
	if err := pubKeys.VerifyCSRFToken("root@pam", csrf); err == nil {
		t.Fatalf("VerifyCSRFToken must reject token bound to a different user")
	}

	// 2. Expired ticket (> 2h) must fail
	expiredKeys := pubKeys
	expiredKeys.Now = func() time.Time { return baseTime.Add(2*time.Hour + time.Second) }
	if _, _, err := expiredKeys.VerifyTicket(ticket); err == nil {
		t.Fatalf("expected expired ticket (>2h) to be rejected")
	}

	// 3. HTTP request authentication: GET with PVEAuthCookie succeeds without CSRF; POST without CSRF fails on labproxy
	reqGet := httptest.NewRequest(http.MethodGet, "/api2/json/nodes", nil)
	reqGet.Header.Set("Cookie", "PVEAuthCookie="+url.QueryEscape(ticket))
	pGet, err := AuthenticateRequest(paths, pubKeys, reqGet, true)
	if err != nil || pGet.UserID != "artisan@pam" || pGet.Method != MethodTicket {
		t.Fatalf("GET with PVEAuthCookie failed: p=%+v err=%v", pGet, err)
	}

	reqPostNoCSRF := httptest.NewRequest(http.MethodPost, "/api2/json/nodes/fabrica/qemu/10/status/start", nil)
	reqPostNoCSRF.Header.Set("Cookie", "PVEAuthCookie="+url.QueryEscape(ticket))
	if _, err := AuthenticateRequest(paths, pubKeys, reqPostNoCSRF, true); err == nil {
		t.Fatalf("POST with cookie but missing CSRFPreventionToken must fail when requireCSRF=true")
	}
	// On labdaemon (requireCSRF=false, matching PVE euid==0), ticket alone is accepted
	if _, err := AuthenticateRequest(paths, pubKeys, reqPostNoCSRF, false); err != nil {
		t.Fatalf("POST on trusted labdaemon (requireCSRF=false) should verify ticket: %v", err)
	}

	reqPostWithCSRF := httptest.NewRequest(http.MethodPost, "/api2/json/nodes/fabrica/qemu/10/status/start", nil)
	reqPostWithCSRF.Header.Set("Cookie", "PVEAuthCookie="+url.QueryEscape(ticket))
	reqPostWithCSRF.Header.Set("CSRFPreventionToken", csrf)
	pPost, err := AuthenticateRequest(paths, pubKeys, reqPostWithCSRF, true)
	if err != nil || pPost.AuthID != "artisan@pam" {
		t.Fatalf("POST with cookie + CSRF failed: p=%+v err=%v", pPost, err)
	}

	// 4. Stateless API Token (`Authorization: PVEAPIToken=artisan@pam!ci=<secret>`) skips CSRF even on POST!
	createdTok, err := CreateAPIToken(paths, "artisan@pam", "ci", "CI automation", 0, "")
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	// Ensure tokens.json on disk never contains the plaintext secret value
	rawTokensJSON, err := os.ReadFile(TokensFilePath(paths))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawTokensJSON), createdTok.Value) {
		t.Fatalf("tokens.json must NEVER store plaintext token secret!")
	}

	reqTokenPost := httptest.NewRequest(http.MethodPost, "/api2/json/nodes/fabrica/qemu/10/status/start", nil)
	reqTokenPost.Header.Set("Authorization", "PVEAPIToken="+createdTok.FullTokenID+"="+createdTok.Value)
	pTok, err := AuthenticateRequest(paths, pubKeys, reqTokenPost, true)
	if err != nil || pTok.AuthID != "artisan@pam!ci" || pTok.UserID != "artisan@pam" || pTok.Method != MethodAPIToken {
		t.Fatalf("POST with PVEAPIToken failed: p=%+v err=%v", pTok, err)
	}

	// Wrong token secret -> 401
	reqBadTok := httptest.NewRequest(http.MethodGet, "/api2/json/nodes", nil)
	reqBadTok.Header.Set("Authorization", "PVEAPIToken="+createdTok.FullTokenID+"=wrong-secret")
	if _, err := AuthenticateRequest(paths, pubKeys, reqBadTok, true); err == nil {
		t.Fatalf("expected invalid token secret to fail")
	}

	// Delete token -> subsequent request fails
	if err := DeleteAPIToken(paths, createdTok.FullTokenID, ""); err != nil {
		t.Fatalf("DeleteAPIToken: %v", err)
	}
	if _, err := AuthenticateRequest(paths, pubKeys, reqTokenPost, true); err == nil {
		t.Fatalf("deleted API token must no longer authenticate")
	}

	// 5. Coexistence with Proxmox VE on :8006 (host-wide browser cookie jar shares PVEAuthCookie across ports):
	// FormatAuthCookie MUST emit LABAuthCookie, and a foreign PVEAuthCookie from PVE :8006 must never override
	// a valid LABAuthCookie, Authorization ticket, or Authorization PVEAPIToken.
	formattedCookie := FormatAuthCookie(ticket, true)
	if !strings.HasPrefix(formattedCookie, "LABAuthCookie=") {
		t.Fatalf("FormatAuthCookie must emit LABAuthCookie=..., got %q", formattedCookie)
	}

	foreignPVETicket := "PVE:root@pam:6954A800::foreignProxmoxVERSASignatureFromPort8006=="
	coexistCookie := "PVEAuthCookie=" + url.QueryEscape(foreignPVETicket) + "; LABAuthCookie=" + url.QueryEscape(ticket)

	reqCoexist := httptest.NewRequest(http.MethodPost, "/api2/json/nodes/fabrica/qemu/10/status/start", nil)
	reqCoexist.Header.Set("Cookie", coexistCookie)
	reqCoexist.Header.Set("CSRFPreventionToken", csrf)
	pCoexist, err := AuthenticateRequest(paths, pubKeys, reqCoexist, true)
	if err != nil || pCoexist.UserID != "artisan@pam" || pCoexist.Ticket != ticket {
		t.Fatalf("coexisting PVEAuthCookie + LABAuthCookie failed: p=%+v err=%v", pCoexist, err)
	}

	coexistTok, err := CreateAPIToken(paths, "artisan@pam", "coexist", "PVE coexist token", 0, "")
	if err != nil {
		t.Fatalf("CreateAPIToken(coexist): %v", err)
	}
	reqForeignCookiePlusToken := httptest.NewRequest(http.MethodPost, "/api2/json/nodes/fabrica/qemu/10/status/start", nil)
	reqForeignCookiePlusToken.Header.Set("Cookie", "PVEAuthCookie="+url.QueryEscape(foreignPVETicket))
	reqForeignCookiePlusToken.Header.Set("Authorization", "PVEAPIToken="+coexistTok.FullTokenID+"="+coexistTok.Value)
	pForeignTok, err := AuthenticateRequest(paths, pubKeys, reqForeignCookiePlusToken, true)
	if err != nil || pForeignTok.Method != MethodAPIToken || pForeignTok.AuthID != "artisan@pam!coexist" {
		t.Fatalf("foreign PVEAuthCookie must not shadow Authorization PVEAPIToken: p=%+v err=%v", pForeignTok, err)
	}
}

func TestAuthenticateUserLabAndPAMShadowRealms(t *testing.T) {
	paths := config.NewPaths(t.TempDir())

	// 1. @lab realm user lifecycle
	if _, err := UpsertLabUser(paths, "dev", "s3cr3tPass!", "Developer", true); err != nil {
		t.Fatalf("UpsertLabUser: %v", err)
	}
	uid, err := AuthenticateUser(paths, "dev", "lab", "s3cr3tPass!", PAMOptions{})
	if err != nil || uid != "dev@lab" {
		t.Fatalf("AuthenticateUser(@lab) = (%q, %v), want dev@lab, nil", uid, err)
	}
	if _, err := AuthenticateUser(paths, "dev@lab", "", "wrong", PAMOptions{}); err == nil {
		t.Fatalf("expected wrong @lab password to fail")
	}

	// Disabled @lab user must be rejected
	if _, err := UpsertLabUser(paths, "dev@lab", "s3cr3tPass!", "Disabled", false); err != nil {
		t.Fatal(err)
	}
	if _, err := AuthenticateUser(paths, "dev@lab", "", "s3cr3tPass!", PAMOptions{}); err == nil {
		t.Fatalf("disabled @lab user must not authenticate")
	}

	// 2. @pam realm against synthetic /etc/shadow (pure Go, zero CGO)
	pamHash, err := HashSHA512Crypt("pam-root-pass")
	if err != nil {
		t.Fatal(err)
	}
	shadowPath := filepath.Join(t.TempDir(), "shadow")
	shadowContent := strings.Join([]string{
		"root:" + pamHash + ":20000:0:99999:7:::",
		"locked:!" + pamHash + ":20000:0:99999:7:::",
		"expired:" + pamHash + ":20000:0:99999:7::10:",
	}, "\n") + "\n"
	if err := os.WriteFile(shadowPath, []byte(shadowContent), 0o600); err != nil {
		t.Fatal(err)
	}

	pamOpts := PAMOptions{ShadowFile: shadowPath}
	pamUID, err := AuthenticateUser(paths, "root", "pam", "pam-root-pass", pamOpts)
	if err != nil || pamUID != "root@pam" {
		t.Fatalf("AuthenticateUser(root@pam) = (%q, %v), want root@pam, nil", pamUID, err)
	}
	if _, err := AuthenticateUser(paths, "root@pam", "", "bad", pamOpts); err == nil {
		t.Fatalf("expected wrong @pam password to fail")
	}
	if _, err := AuthenticateUser(paths, "locked@pam", "", "pam-root-pass", pamOpts); err == nil {
		t.Fatalf("locked account (!hash) in shadow must be rejected")
	}
	if _, err := AuthenticateUser(paths, "expired@pam", "", "pam-root-pass", pamOpts); err == nil {
		t.Fatalf("expired account in shadow must be rejected")
	}
}
