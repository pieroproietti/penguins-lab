package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// LabUserRecord represents an account in the built-in `lab` realm (<LabDir>/priv/users.json, 0600 root:root).
type LabUserRecord struct {
	UserID       string `json:"userid"`
	PasswordHash string `json:"password_hash"`
	Enabled      bool   `json:"enabled"`
	Comment      string `json:"comment,omitempty"`
	CreatedAt    int64  `json:"created_at"`
}

// UserInfo is the public view of a `lab` realm user (never exposing password hashes).
type UserInfo struct {
	UserID    string `json:"userid"`
	Enabled   bool   `json:"enable"`
	Comment   string `json:"comment,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

type labUsersFile struct {
	Users []LabUserRecord `json:"users"`
}

// DomainInfo matches Proxmox VE's GET /api2/json/access/domains entry format.
type DomainInfo struct {
	Realm   string `json:"realm"`
	Type    string `json:"type"`
	Comment string `json:"comment"`
	Default int    `json:"default,omitempty"`
}

// SupportedDomains returns the two authentication realms (`pam` and `lab`).
func SupportedDomains() []DomainInfo {
	return []DomainInfo{
		{
			Realm:   "pam",
			Type:    "pam",
			Comment: "Linux PAM standard authentication",
			Default: 1,
		},
		{
			Realm:   "lab",
			Type:    "lab",
			Comment: "Penguins Lab built-in authentication server",
		},
	}
}

// UsersFilePath returns <LabDir>/priv/users.json (0600 root:root).
func UsersFilePath(paths config.Paths) string {
	return filepath.Join(paths.PrivDirPath(), "users.json")
}

// UpsertLabUser creates or updates a `<user>@lab` user with a pure-Go $6$ SHA-512 crypt password hash.
func UpsertLabUser(paths config.Paths, username, password, comment string, enabled bool) (UserInfo, error) {
	uid, _, realm, err := NormalizeUserID(username, "lab")
	if err != nil {
		return UserInfo{}, err
	}
	if realm != "lab" {
		return UserInfo{}, fmt.Errorf("UpsertLabUser only manages the 'lab' realm (got %q)", realm)
	}
	if len(password) < 4 {
		return UserInfo{}, errors.New("password must be at least 4 characters")
	}

	hash, err := HashSHA512Crypt(password)
	if err != nil {
		return UserInfo{}, err
	}

	store, err := loadLabUsers(paths)
	if err != nil {
		return UserInfo{}, err
	}

	now := time.Now().Unix()
	updated := false
	var out UserInfo
	for i := range store.Users {
		if store.Users[i].UserID == uid {
			store.Users[i].PasswordHash = hash
			store.Users[i].Enabled = enabled
			if strings.TrimSpace(comment) != "" {
				store.Users[i].Comment = strings.TrimSpace(comment)
			}
			out = UserInfo{
				UserID:    uid,
				Enabled:   store.Users[i].Enabled,
				Comment:   store.Users[i].Comment,
				CreatedAt: store.Users[i].CreatedAt,
			}
			updated = true
			break
		}
	}
	if !updated {
		rec := LabUserRecord{
			UserID:       uid,
			PasswordHash: hash,
			Enabled:      enabled,
			Comment:      strings.TrimSpace(comment),
			CreatedAt:    now,
		}
		store.Users = append(store.Users, rec)
		sort.Slice(store.Users, func(i, j int) bool {
			return store.Users[i].UserID < store.Users[j].UserID
		})
		out = UserInfo{
			UserID:    uid,
			Enabled:   rec.Enabled,
			Comment:   rec.Comment,
			CreatedAt: rec.CreatedAt,
		}
	}

	if err := saveLabUsers(paths, store); err != nil {
		return UserInfo{}, err
	}
	return out, nil
}

// ListLabUsers lists all users registered in the `lab` realm.
func ListLabUsers(paths config.Paths) ([]UserInfo, error) {
	store, err := loadLabUsers(paths)
	if err != nil {
		return nil, err
	}
	out := make([]UserInfo, 0, len(store.Users))
	for _, u := range store.Users {
		out = append(out, UserInfo{
			UserID:    u.UserID,
			Enabled:   u.Enabled,
			Comment:   u.Comment,
			CreatedAt: u.CreatedAt,
		})
	}
	return out, nil
}

// DeleteLabUser deletes a user from the `lab` realm.
func DeleteLabUser(paths config.Paths, username string) error {
	uid, _, realm, err := NormalizeUserID(username, "lab")
	if err != nil {
		return err
	}
	if realm != "lab" {
		return fmt.Errorf("cannot delete system user %q from 'lab' realm", uid)
	}
	store, err := loadLabUsers(paths)
	if err != nil {
		return err
	}
	kept := make([]LabUserRecord, 0, len(store.Users))
	found := false
	for _, u := range store.Users {
		if u.UserID == uid {
			found = true
			continue
		}
		kept = append(kept, u)
	}
	if !found {
		return fmt.Errorf("user %q not found", uid)
	}
	store.Users = kept
	return saveLabUsers(paths, store)
}

// PAMOptions allows overriding PAM verification hooks in unit tests while keeping zero-CGO production defaults.
type PAMOptions struct {
	ShadowFile     string
	UnixChkpwdPath string
	LookupUser     func(username string) (*user.User, error)
	Now            func() time.Time
}

// AuthenticateUser verifies `<username>` + `<password>` against either `@pam` or `@lab` (executed only inside root `labdaemon`).
// On success it returns the canonical `<user>@<realm>`.
func AuthenticateUser(paths config.Paths, username, realm, password string, pamOpts PAMOptions) (string, error) {
	uid, userPart, realmPart, err := NormalizeUserID(username, realm)
	if err != nil || password == "" {
		return "", ErrAuthenticationFailed
	}

	switch realmPart {
	case "lab":
		store, lErr := loadLabUsers(paths)
		if lErr != nil {
			return "", ErrAuthenticationFailed
		}
		for _, rec := range store.Users {
			if rec.UserID == uid {
				if !rec.Enabled {
					return "", ErrAuthenticationFailed
				}
				if VerifySHA512Crypt(password, rec.PasswordHash) {
					return uid, nil
				}
				return "", ErrAuthenticationFailed
			}
		}
		return "", ErrAuthenticationFailed

	case "pam":
		if err := authenticatePAM(userPart, password, pamOpts); err != nil {
			return "", ErrAuthenticationFailed
		}
		return uid, nil

	default:
		return "", ErrAuthenticationFailed
	}
}

func authenticatePAM(username, password string, opts PAMOptions) error {
	lookup := opts.LookupUser
	if lookup == nil {
		lookup = user.Lookup
	}
	if strings.TrimSpace(opts.ShadowFile) == "" {
		if _, err := lookup(username); err != nil {
			return ErrAuthenticationFailed
		}
	}

	// Custom shadow file (e.g. isolated unit tests): verify directly in pure Go.
	if strings.TrimSpace(opts.ShadowFile) != "" {
		return verifyShadowFile(opts.ShadowFile, username, password, opts.Now)
	}

	// Production zero-CGO Linux PAM helper (/usr/sbin/unix_chkpwd from libpam-modules-bin):
	// supports $y$ (yescrypt on Debian 12/13 & Proxmox VE 8/9), $6$ (sha512crypt), $2b$ (bcrypt), and shadow aging.
	chkpwd := strings.TrimSpace(opts.UnixChkpwdPath)
	if chkpwd == "" {
		for _, candidate := range []string{"/usr/sbin/unix_chkpwd", "/sbin/unix_chkpwd"} {
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				chkpwd = candidate
				break
			}
		}
	}

	if chkpwd != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, chkpwd, username, "nonull")
		cmd.Env = []string{"LC_ALL=C", "PATH=/usr/sbin:/sbin:/usr/bin:/bin"}
		cmd.Stdin = bytes.NewReader(append([]byte(password), 0))
		var discard bytes.Buffer
		cmd.Stdout = &discard
		cmd.Stderr = &discard
		if err := cmd.Run(); err == nil {
			return nil
		}
		// Fall through only if /etc/shadow has a $6$ hash and unix_chkpwd couldn't run in restricted env;
		// otherwise fail immediately.
		if os.Geteuid() == 0 {
			return ErrAuthenticationFailed
		}
	}

	return verifyShadowFile("/etc/shadow", username, password, opts.Now)
}

func verifyShadowFile(shadowPath, username, password string, nowFn func() time.Time) error {
	raw, err := os.ReadFile(shadowPath)
	if err != nil {
		return ErrAuthenticationFailed
	}
	now := time.Now()
	if nowFn != nil {
		now = nowFn()
	}
	todayDays := now.Unix() / 86400

	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 2 || fields[0] != username {
			continue
		}
		hashField := fields[1]
		if hashField == "" || strings.HasPrefix(hashField, "!") || strings.HasPrefix(hashField, "*") {
			return ErrAuthenticationFailed
		}
		// Field 8 (index 7) in /etc/shadow is account expiration date in days since 1970-01-01.
		if len(fields) >= 8 && strings.TrimSpace(fields[7]) != "" {
			if expDays, convErr := strconv.ParseInt(strings.TrimSpace(fields[7]), 10, 64); convErr == nil && expDays >= 0 && todayDays > expDays {
				return ErrAuthenticationFailed
			}
		}
		if VerifySHA512Crypt(password, hashField) {
			return nil
		}
		return ErrAuthenticationFailed
	}
	return ErrAuthenticationFailed
}

func loadLabUsers(paths config.Paths) (labUsersFile, error) {
	fp := UsersFilePath(paths)
	raw, err := os.ReadFile(fp)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return labUsersFile{}, nil
		}
		return labUsersFile{}, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return labUsersFile{}, nil
	}
	var st labUsersFile
	if err := json.Unmarshal(raw, &st); err != nil {
		return labUsersFile{}, fmt.Errorf("parse %s: %w", fp, err)
	}
	return st, nil
}

func saveLabUsers(paths config.Paths, st labUsersFile) error {
	if err := os.MkdirAll(paths.PrivDirPath(), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(paths.PrivDirPath(), 0o700)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	fp := UsersFilePath(paths)
	tmp := fp + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	return os.Rename(tmp, fp)
}
