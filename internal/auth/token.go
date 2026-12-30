package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

var (
	userNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	realmNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	tokenIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// TokenRecord stores metadata and the SHA-256 hash of an API token secret in <LabDir>/tokens.json.
// Plaintext secrets are returned only once at creation time and never written to disk.
type TokenRecord struct {
	FullTokenID  string `json:"full_tokenid"`
	UserID       string `json:"userid"`
	TokenID      string `json:"tokenid"`
	SecretSHA256 string `json:"secret_sha256"`
	Comment      string `json:"comment,omitempty"`
	Expire       int64  `json:"expire,omitempty"`
	CreatedAt    int64  `json:"created_at"`
}

// TokenInfo describes an API token without its secret hash (safe for API/CLI listings).
type TokenInfo struct {
	FullTokenID string `json:"full-tokenid"`
	UserID      string `json:"userid"`
	TokenID     string `json:"tokenid"`
	Comment     string `json:"comment,omitempty"`
	Expire      int64  `json:"expire,omitempty"`
	CreatedAt   int64  `json:"created_at"`
}

// CreatedToken is returned once when creating a new API token (`PVEAPIToken=<FullTokenID>=<Value>`).
type CreatedToken struct {
	FullTokenID string    `json:"full-tokenid"`
	Value       string    `json:"value"`
	Info        TokenInfo `json:"info"`
}

type tokensStoreFile struct {
	Tokens []TokenRecord `json:"tokens"`
}

// TokensFilePath returns <LabDir>/tokens.json (0640 root:www-data, hashes only).
func TokensFilePath(paths config.Paths) string {
	return filepath.Join(paths.LabDir, "tokens.json")
}

// NormalizeUserID validates `<username>@<realm>` (appending defaultRealm or "pam" if realm is omitted).
func NormalizeUserID(username, realm string) (userID, userPart, realmPart string, err error) {
	u := strings.TrimSpace(username)
	r := strings.ToLower(strings.TrimSpace(realm))

	if at := strings.IndexByte(u, '@'); at >= 0 {
		embeddedRealm := strings.ToLower(strings.TrimSpace(u[at+1:]))
		u = strings.TrimSpace(u[:at])
		if r != "" && embeddedRealm != "" && r != embeddedRealm {
			return "", "", "", fmt.Errorf("conflicting realm %q in userid and %q parameter", embeddedRealm, r)
		}
		if embeddedRealm != "" {
			r = embeddedRealm
		}
	}
	if r == "" {
		r = "pam"
	}
	if !userNameRe.MatchString(u) {
		return "", "", "", fmt.Errorf("invalid username %q", u)
	}
	if !realmNameRe.MatchString(r) || (r != "pam" && r != "lab") {
		return "", "", "", fmt.Errorf("unsupported realm %q (supported: pam, lab)", r)
	}
	return u + "@" + r, u, r, nil
}

// SplitFullTokenID parses `<user>@<realm>!<tokenid>` into (`<user>@<realm>`, `<tokenid>`).
func SplitFullTokenID(full string) (userID, tokenID string, err error) {
	s := strings.TrimSpace(full)
	bang := strings.IndexByte(s, '!')
	if bang <= 0 || bang == len(s)-1 {
		return "", "", fmt.Errorf("invalid full token ID %q (expected <user>@<realm>!<tokenid>)", full)
	}
	uid, _, _, uErr := NormalizeUserID(s[:bang], "")
	if uErr != nil {
		return "", "", uErr
	}
	tid := strings.TrimSpace(s[bang+1:])
	if !tokenIDRe.MatchString(tid) {
		return "", "", fmt.Errorf("invalid token ID %q", tid)
	}
	return uid, tid, nil
}

// CreateAPIToken generates a new random secret for `<user>@<realm>!<tokenid>`, persists its SHA-256 hash,
// and returns the one-time plaintext token value (`xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx`).
func CreateAPIToken(paths config.Paths, userID, tokenID, comment string, expire int64, proxyGroup string) (CreatedToken, error) {
	normUID, _, _, err := NormalizeUserID(userID, "")
	if err != nil {
		return CreatedToken{}, err
	}
	tid := strings.TrimSpace(tokenID)
	if !tokenIDRe.MatchString(tid) {
		return CreatedToken{}, fmt.Errorf("invalid tokenid %q", tokenID)
	}
	fullID := normUID + "!" + tid

	store, err := loadTokensStore(paths)
	if err != nil {
		return CreatedToken{}, err
	}
	for _, rec := range store.Tokens {
		if rec.FullTokenID == fullID {
			return CreatedToken{}, fmt.Errorf("API token %q already exists", fullID)
		}
	}

	secret, err := generateUUIDv4Token()
	if err != nil {
		return CreatedToken{}, err
	}
	sum := sha256.Sum256([]byte(secret))
	now := time.Now().Unix()

	rec := TokenRecord{
		FullTokenID:  fullID,
		UserID:       normUID,
		TokenID:      tid,
		SecretSHA256: hex.EncodeToString(sum[:]),
		Comment:      strings.TrimSpace(comment),
		Expire:       expire,
		CreatedAt:    now,
	}
	store.Tokens = append(store.Tokens, rec)
	sort.Slice(store.Tokens, func(i, j int) bool {
		return store.Tokens[i].FullTokenID < store.Tokens[j].FullTokenID
	})
	if err := saveTokensStore(paths, store, proxyGroup); err != nil {
		return CreatedToken{}, err
	}

	info := TokenInfo{
		FullTokenID: rec.FullTokenID,
		UserID:      rec.UserID,
		TokenID:     rec.TokenID,
		Comment:     rec.Comment,
		Expire:      rec.Expire,
		CreatedAt:   rec.CreatedAt,
	}
	return CreatedToken{
		FullTokenID: fullID,
		Value:       secret,
		Info:        info,
	}, nil
}

// ListAPITokens returns all configured API tokens (optionally filtered by userID if non-empty).
func ListAPITokens(paths config.Paths, filterUserID string) ([]TokenInfo, error) {
	var normFilter string
	if strings.TrimSpace(filterUserID) != "" {
		var err error
		normFilter, _, _, err = NormalizeUserID(filterUserID, "")
		if err != nil {
			return nil, err
		}
	}

	store, err := loadTokensStore(paths)
	if err != nil {
		return nil, err
	}
	out := make([]TokenInfo, 0, len(store.Tokens))
	for _, rec := range store.Tokens {
		if normFilter != "" && rec.UserID != normFilter {
			continue
		}
		out = append(out, TokenInfo{
			FullTokenID: rec.FullTokenID,
			UserID:      rec.UserID,
			TokenID:     rec.TokenID,
			Comment:     rec.Comment,
			Expire:      rec.Expire,
			CreatedAt:   rec.CreatedAt,
		})
	}
	return out, nil
}

// DeleteAPIToken removes an API token (`<user>@<realm>!<tokenid>`).
func DeleteAPIToken(paths config.Paths, fullTokenID string, proxyGroup string) error {
	uid, tid, err := SplitFullTokenID(fullTokenID)
	if err != nil {
		return err
	}
	want := uid + "!" + tid

	store, err := loadTokensStore(paths)
	if err != nil {
		return err
	}
	kept := make([]TokenRecord, 0, len(store.Tokens))
	found := false
	for _, rec := range store.Tokens {
		if rec.FullTokenID == want {
			found = true
			continue
		}
		kept = append(kept, rec)
	}
	if !found {
		return fmt.Errorf("API token %q not found", want)
	}
	store.Tokens = kept
	return saveTokensStore(paths, store, proxyGroup)
}

// VerifyAPIToken validates `<user>@<realm>!<tokenid>=<secret>` in constant time and returns `<user>@<realm>!<tokenid>`.
func VerifyAPIToken(paths config.Paths, rawAPIToken string, nowFn func() time.Time) (fullTokenID string, userID string, err error) {
	s := strings.TrimSpace(rawAPIToken)
	eq := strings.IndexByte(s, '=')
	if eq <= 0 || eq == len(s)-1 {
		return "", "", ErrAuthenticationFailed
	}
	idPart := strings.TrimSpace(s[:eq])
	secretPart := strings.TrimSpace(s[eq+1:])
	if secretPart == "" {
		return "", "", ErrAuthenticationFailed
	}

	uid, tid, splitErr := SplitFullTokenID(idPart)
	if splitErr != nil {
		return "", "", ErrAuthenticationFailed
	}
	canonicalID := uid + "!" + tid

	store, loadErr := loadTokensStore(paths)
	if loadErr != nil {
		return "", "", ErrAuthenticationFailed
	}

	sum := sha256.Sum256([]byte(secretPart))
	sumHex := hex.EncodeToString(sum[:])

	nowUnix := time.Now().Unix()
	if nowFn != nil {
		nowUnix = nowFn().Unix()
	}

	for _, rec := range store.Tokens {
		if rec.FullTokenID != canonicalID {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(rec.SecretSHA256), []byte(sumHex)) != 1 {
			return "", "", ErrAuthenticationFailed
		}
		if rec.Expire > 0 && nowUnix >= rec.Expire {
			return "", "", ErrAuthenticationFailed
		}
		return canonicalID, uid, nil
	}
	return "", "", ErrAuthenticationFailed
}

func loadTokensStore(paths config.Paths) (tokensStoreFile, error) {
	fp := TokensFilePath(paths)
	raw, err := os.ReadFile(fp)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return tokensStoreFile{}, nil
		}
		return tokensStoreFile{}, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return tokensStoreFile{}, nil
	}
	var st tokensStoreFile
	if err := json.Unmarshal(raw, &st); err != nil {
		return tokensStoreFile{}, fmt.Errorf("parse %s: %w", fp, err)
	}
	return st, nil
}

func saveTokensStore(paths config.Paths, st tokensStoreFile, proxyGroup string) error {
	if err := os.MkdirAll(paths.LabDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	fp := TokensFilePath(paths)
	tmp := fp + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o640)
	setProxyGroupReadable(tmp, proxyGroup)
	return os.Rename(tmp, fp)
}

func generateUUIDv4Token() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate token secret: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
