package auth

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

const (
	// CookieName is Penguins Lab's primary browser session cookie name (isolated from Proxmox VE's
	// PVEAuthCookie on :8006 because browsers share cookies across all ports on the same host).
	CookieName = "LABAuthCookie"
	// AltCookieName is accepted as a Proxmox VE-compatible fallback for direct API/CLI clients.
	AltCookieName = "PVEAuthCookie"
	// CSRFHeaderName matches Proxmox VE's CSRF header name.
	CSRFHeaderName = "CSRFPreventionToken"
	// APITokenPrefix matches Proxmox VE's Authorization header prefix.
	APITokenPrefix = "PVEAPIToken"
	// AltAPITokenPrefix is accepted as a penguins-lab alias for APITokenPrefix.
	AltAPITokenPrefix = "LABAPIToken"

	// TicketPrefix is the signed ticket prefix (PVE:<userid>:<ts_hex8>::<sig_b64>).
	TicketPrefix = "PVE"
	// DefaultTicketLifetime matches Proxmox VE's 2-hour ticket validity window.
	DefaultTicketLifetime = 2 * time.Hour
	// DefaultClockSkewGrace allows minor clock drift (-5 minutes), matching PVE::AccessControl.
	DefaultClockSkewGrace = -5 * time.Minute
)

// KeyRing holds the cryptographic keys for ticket verification/signing and CSRF tokens.
// `labdaemon` (root) loads both PrivateKey and PublicKey; `labproxy` (www-data) loads PublicKey and CSRFSecret.
type KeyRing struct {
	PrivateKey ed25519.PrivateKey
	PublicKey  ed25519.PublicKey
	CSRFSecret []byte
	Now        func() time.Time
}

func (k KeyRing) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// AuthPrivKeyPath returns <LabDir>/priv/authkey.key (0600 root:root).
func AuthPrivKeyPath(paths config.Paths) string {
	return filepath.Join(paths.PrivDirPath(), "authkey.key")
}

// AuthPubKeyPath returns <LabDir>/authkey.pub (0644 root:root).
func AuthPubKeyPath(paths config.Paths) string {
	return filepath.Join(paths.LabDir, "authkey.pub")
}

// CSRFKeyPath returns <LabDir>/pve-www.key (0640 root:www-data).
func CSRFKeyPath(paths config.Paths) string {
	return filepath.Join(paths.LabDir, "pve-www.key")
}

// EnsureKeys generates (if missing) the Ed25519 ticket keypair and CSRF secret on disk,
// configuring group readability on pve-www.key and tokens.json for proxyGroup (e.g. "www-data") when running as root.
func EnsureKeys(paths config.Paths, proxyGroup string) (KeyRing, error) {
	_, labDirStatErr := os.Stat(paths.LabDir)
	if err := os.MkdirAll(paths.LabDir, 0o755); err != nil {
		return KeyRing{}, fmt.Errorf("create lab dir: %w", err)
	}
	if errors.Is(labDirStatErr, os.ErrNotExist) {
		_ = os.Chmod(paths.LabDir, 0o755)
	} else if os.Geteuid() == 0 && filepath.Clean(paths.LabDir) == filepath.Clean(config.DefaultSystemDataDir) {
		if st, stErr := os.Stat(paths.LabDir); stErr == nil && st.Mode().Perm()&0o005 != 0o005 {
			_ = os.Chmod(paths.LabDir, st.Mode()|0o005)
		}
	}
	if err := os.MkdirAll(paths.PrivDirPath(), 0o700); err != nil {
		return KeyRing{}, fmt.Errorf("create priv dir: %w", err)
	}
	_ = os.Chmod(paths.PrivDirPath(), 0o700)

	privPath := AuthPrivKeyPath(paths)
	pubPath := AuthPubKeyPath(paths)
	csrfPath := CSRFKeyPath(paths)

	var priv ed25519.PrivateKey
	var pub ed25519.PublicKey

	if rawPriv, err := os.ReadFile(privPath); err == nil {
		decoded, decErr := hex.DecodeString(strings.TrimSpace(string(rawPriv)))
		if decErr == nil && len(decoded) == ed25519.PrivateKeySize {
			priv = ed25519.PrivateKey(decoded)
			pub = priv.Public().(ed25519.PublicKey)
		}
	}

	if len(priv) == 0 {
		var err error
		pub, priv, err = ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return KeyRing{}, fmt.Errorf("generate ed25519 key: %w", err)
		}
		if err := os.WriteFile(privPath, []byte(hex.EncodeToString(priv)+"\n"), 0o600); err != nil {
			return KeyRing{}, fmt.Errorf("write %s: %w", privPath, err)
		}
		_ = os.Chmod(privPath, 0o600)
	}

	pubHex := hex.EncodeToString(pub) + "\n"
	if curPub, err := os.ReadFile(pubPath); err != nil || string(curPub) != pubHex {
		if err := os.WriteFile(pubPath, []byte(pubHex), 0o644); err != nil {
			return KeyRing{}, fmt.Errorf("write %s: %w", pubPath, err)
		}
	}
	_ = os.Chmod(pubPath, 0o644)

	var csrfSecret []byte
	if rawCSRF, err := os.ReadFile(csrfPath); err == nil && len(strings.TrimSpace(string(rawCSRF))) >= 32 {
		sum := sha256.Sum256([]byte(strings.TrimSpace(string(rawCSRF))))
		csrfSecret = sum[:]
	} else {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return KeyRing{}, fmt.Errorf("generate csrf key: %w", err)
		}
		if err := os.WriteFile(csrfPath, []byte(hex.EncodeToString(buf)+"\n"), 0o640); err != nil {
			return KeyRing{}, fmt.Errorf("write %s: %w", csrfPath, err)
		}
		_ = os.Chmod(csrfPath, 0o640)
		sum := sha256.Sum256([]byte(hex.EncodeToString(buf)))
		csrfSecret = sum[:]
	}

	setProxyGroupReadable(csrfPath, proxyGroup)
	if _, err := os.Stat(TokensFilePath(paths)); err == nil {
		setProxyGroupReadable(TokensFilePath(paths), proxyGroup)
	}
	if st, err := os.Stat(paths.PeersConfigPath()); err == nil && !st.IsDir() && st.Mode().Perm()&0o004 == 0 {
		setProxyGroupReadable(paths.PeersConfigPath(), proxyGroup)
	}

	return KeyRing{
		PrivateKey: priv,
		PublicKey:  pub,
		CSRFSecret: csrfSecret,
	}, nil
}

// LoadVerifierKeys loads only the public ticket verification key (authkey.pub) and CSRF key (pve-www.key),
// suitable for unprivileged `labproxy` (`www-data`).
func LoadVerifierKeys(paths config.Paths) (KeyRing, error) {
	rawPub, err := os.ReadFile(AuthPubKeyPath(paths))
	if err != nil {
		return KeyRing{}, fmt.Errorf("read %s: %w", AuthPubKeyPath(paths), err)
	}
	pubBytes, err := hex.DecodeString(strings.TrimSpace(string(rawPub)))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return KeyRing{}, fmt.Errorf("invalid public key in %s", AuthPubKeyPath(paths))
	}

	rawCSRF, err := os.ReadFile(CSRFKeyPath(paths))
	if err != nil {
		return KeyRing{}, fmt.Errorf("read %s: %w", CSRFKeyPath(paths), err)
	}
	trimmedCSRF := strings.TrimSpace(string(rawCSRF))
	if len(trimmedCSRF) < 32 {
		return KeyRing{}, fmt.Errorf("invalid csrf key in %s", CSRFKeyPath(paths))
	}
	sum := sha256.Sum256([]byte(trimmedCSRF))

	return KeyRing{
		PublicKey:  ed25519.PublicKey(pubBytes),
		CSRFSecret: sum[:],
	}, nil
}

// AssembleTicket creates a Proxmox VE-compatible signed ticket:
// `PVE:<escaped_userid>:<TIMESTAMP_HEX8>::<base64_ed25519_sig>`.
func (k KeyRing) AssembleTicket(userID string) (string, error) {
	if len(k.PrivateKey) != ed25519.PrivateKeySize {
		return "", errors.New("ticket signing requires labdaemon private key")
	}
	cleanUser := strings.TrimSpace(userID)
	if cleanUser == "" {
		return "", errors.New("empty userid")
	}
	ts := fmt.Sprintf("%08X", uint32(k.now().Unix()))
	escapedUser := escapeTicketUser(cleanUser)
	plain := fmt.Sprintf("%s:%s:%s", TicketPrefix, escapedUser, ts)
	sig := ed25519.Sign(k.PrivateKey, []byte(plain))
	return plain + "::" + base64.StdEncoding.EncodeToString(sig), nil
}

// VerifyTicket validates the Ed25519 signature and 2-hour age window of a ticket, returning the userID (`<user>@<realm>`).
func (k KeyRing) VerifyTicket(ticket string) (userID string, age time.Duration, err error) {
	if len(k.PublicKey) != ed25519.PublicKeySize {
		return "", 0, errors.New("ticket public key not initialized")
	}
	t := strings.TrimSpace(ticket)
	sep := strings.Index(t, "::")
	if sep <= 0 {
		return "", 0, ErrAuthenticationFailed
	}
	plain := t[:sep]
	sigB64 := t[sep+2:]
	if sigB64 == "" || strings.ContainsAny(sigB64, ": \t\r\n") {
		return "", 0, ErrAuthenticationFailed
	}

	sig, decErr := base64.StdEncoding.DecodeString(sigB64)
	if decErr != nil || len(sig) != ed25519.SignatureSize {
		return "", 0, ErrAuthenticationFailed
	}
	if !ed25519.Verify(k.PublicKey, []byte(plain), sig) {
		return "", 0, ErrAuthenticationFailed
	}

	parts := strings.Split(plain, ":")
	if len(parts) != 3 || (parts[0] != "PVE" && parts[0] != "LAB") {
		return "", 0, ErrAuthenticationFailed
	}
	escapedUser, tsHex := parts[1], parts[2]
	if len(tsHex) != 8 {
		return "", 0, ErrAuthenticationFailed
	}
	tsSec, parseErr := strconv.ParseUint(tsHex, 16, 64)
	if parseErr != nil {
		return "", 0, ErrAuthenticationFailed
	}

	unescaped, uErr := unescapeTicketUser(escapedUser)
	if uErr != nil || strings.TrimSpace(unescaped) == "" {
		return "", 0, ErrAuthenticationFailed
	}

	age = k.now().Sub(time.Unix(int64(tsSec), 0))
	if age <= DefaultClockSkewGrace || age >= DefaultTicketLifetime {
		return "", 0, ErrAuthenticationFailed
	}
	return unescaped, age, nil
}

// AssembleCSRFToken builds `<TIMESTAMP_HEX8>:<base64_hmac_sha256(timestamp:userid, secret)>` (matching PVE::Ticket).
func (k KeyRing) AssembleCSRFToken(userID string) (string, error) {
	if len(k.CSRFSecret) == 0 {
		return "", errors.New("CSRF secret not initialized")
	}
	ts := fmt.Sprintf("%08X", uint32(k.now().Unix()))
	mac := hmac.New(sha256.New, k.CSRFSecret)
	mac.Write([]byte(ts + ":" + userID))
	digest := base64.RawStdEncoding.EncodeToString(mac.Sum(nil))
	return ts + ":" + digest, nil
}

// VerifyCSRFToken validates `<TIMESTAMP_HEX8>:<hmac>` against userID and the ticket lifetime window.
func (k KeyRing) VerifyCSRFToken(userID, token string) error {
	if len(k.CSRFSecret) == 0 {
		return ErrAuthenticationFailed
	}
	tok := strings.TrimSpace(token)
	colon := strings.IndexByte(tok, ':')
	if colon != 8 {
		return ErrAuthenticationFailed
	}
	tsHex := tok[:8]
	sig := tok[9:]
	tsSec, err := strconv.ParseUint(tsHex, 16, 64)
	if err != nil {
		return ErrAuthenticationFailed
	}

	mac := hmac.New(sha256.New, k.CSRFSecret)
	mac.Write([]byte(tsHex + ":" + userID))
	expectedRaw := base64.RawStdEncoding.EncodeToString(mac.Sum(nil))
	expectedPadded := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	matchRaw := subtle.ConstantTimeCompare([]byte(sig), []byte(expectedRaw)) == 1
	matchPad := subtle.ConstantTimeCompare([]byte(sig), []byte(expectedPadded)) == 1
	if !matchRaw && !matchPad {
		return ErrAuthenticationFailed
	}

	age := k.now().Sub(time.Unix(int64(tsSec), 0))
	if age <= DefaultClockSkewGrace || age >= DefaultTicketLifetime {
		return ErrAuthenticationFailed
	}
	return nil
}

func escapeTicketUser(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, ":", "%3A")
	return s
}

func unescapeTicketUser(s string) (string, error) {
	// Match PVE::Ticket security rule: only %25 and %3A are valid escapes.
	for i := 0; i < len(s); i++ {
		if s[i] == '%' {
			if i+2 >= len(s) {
				return "", ErrAuthenticationFailed
			}
			code := strings.ToUpper(s[i+1 : i+3])
			if code != "25" && code != "3A" {
				return "", ErrAuthenticationFailed
			}
			i += 2
		}
	}
	return url.PathUnescape(s)
}

func setProxyGroupReadable(filePath, groupName string) {
	if os.Geteuid() != 0 {
		return
	}
	if strings.TrimSpace(groupName) == "" {
		groupName = "www-data"
	}
	grp, err := user.LookupGroup(groupName)
	if err != nil || grp == nil {
		return
	}
	gid, err := strconv.Atoi(grp.Gid)
	if err != nil || gid < 0 {
		return
	}
	_ = os.Chown(filePath, 0, gid)
	_ = os.Chmod(filePath, 0o640)
}
