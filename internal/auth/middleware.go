package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// Method identifies how a caller authenticated against `labproxy` or `labdaemon`.
type Method string

const (
	MethodAnonymous Method = "anonymous"
	MethodTicket    Method = "ticket"
	MethodAPIToken  Method = "apitoken"
	MethodPeerCred  Method = "peercred"
)

// Principal describes the authenticated caller attached to an HTTP request context.
type Principal struct {
	AuthID      string // `<user>@<realm>` for tickets/peercred, or `<user>@<realm>!<tokenid>` for API tokens
	UserID      string // `<user>@<realm>`
	Method      Method
	Ticket      string
	CSRFToken   string
	RawAPIToken string
	PeerUID     int
}

type principalCtxKey struct{}

// WithPrincipal attaches Principal to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFromContext retrieves Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}

// ExtractCredentials inspects Cookie, Authorization, and CSRFPreventionToken headers:
//  1. Cookie `LABAuthCookie` (or fallback `PVEAuthCookie`)
//  2. Header `Authorization: LABAuthCookie <ticket>` (or `PVEAuthCookie <ticket>`)
//  3. Header `Authorization: PVEAPIToken=<user>@<realm>!<tokenid>=<secret>` (or `LABAPIToken`)
//
// Note: `apiToken` is always extracted when `Authorization` carries an API token so an unrelated
// browser cookie (e.g. `PVEAuthCookie` from Proxmox VE running on `:8006` of the same host)
// never shadows an explicit `Authorization: PVEAPIToken=...` header.
func ExtractCredentials(r *http.Request) (ticket, csrfToken, apiToken string) {
	csrfToken = strings.TrimSpace(r.Header.Get(CSRFHeaderName))

	rawAuth := r.Header.Get("Authorization")
	apiToken = extractNamedValue(rawAuth, APITokenPrefix)
	if apiToken == "" {
		apiToken = extractNamedValue(rawAuth, AltAPITokenPrefix)
	}

	candidates := ExtractTicketCandidates(r)
	if len(candidates) > 0 && apiToken == "" {
		ticket = candidates[0]
	}
	return ticket, csrfToken, apiToken
}

// ExtractTicketCandidates returns all candidate tickets present on r in priority order:
//  1. `Cookie`: `LABAuthCookie`
//  2. `Authorization`: `LABAuthCookie` / `PVEAuthCookie`
//  3. `Cookie`: `PVEAuthCookie` (legacy/Proxmox CLI client compatibility)
//
// Checking `LABAuthCookie` and `Authorization` before `Cookie: PVEAuthCookie` guarantees that a
// co-hosted Proxmox VE session on `:8006` never interferes with Penguins Lab on `:7006`.
func ExtractTicketCandidates(r *http.Request) []string {
	var out []string
	appendUnique := func(vals ...string) {
		for _, v := range vals {
			if v == "" {
				continue
			}
			dup := false
			for _, existing := range out {
				if existing == v {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, v)
			}
		}
	}

	rawCookie := r.Header.Get("Cookie")
	rawAuth := r.Header.Get("Authorization")

	appendUnique(extractAllNamedValues(rawCookie, CookieName)...)
	appendUnique(extractAllNamedValues(rawAuth, CookieName)...)
	appendUnique(extractAllNamedValues(rawAuth, AltCookieName)...)
	appendUnique(extractAllNamedValues(rawCookie, AltCookieName)...)
	return out
}

// VerifyRequestTicket tries all candidate tickets on r in priority order and returns the first
// ticket that passes cryptographic Ed25519 + lifetime verification.
func VerifyRequestTicket(keys KeyRing, r *http.Request) (ticket, userID string, age time.Duration, err error) {
	candidates := ExtractTicketCandidates(r)
	if len(candidates) == 0 {
		return "", "", 0, ErrAuthenticationFailed
	}
	for _, cand := range candidates {
		uid, ticketAge, vErr := keys.VerifyTicket(cand)
		if vErr == nil {
			return cand, uid, ticketAge, nil
		}
	}
	return "", "", 0, ErrAuthenticationFailed
}

// AuthenticateRequest verifies an HTTP request following `PVE::HTTPServer::auth_handler`:
//   - If apiToken is present: verifies token secret hash, skips CSRF check (stateless design).
//   - Otherwise requires a valid signed ticket; when requireCSRF is true (`labproxy`, non-GET),
//     it also enforces a valid `CSRFPreventionToken` header matching the ticket's UserID.
func AuthenticateRequest(paths config.Paths, keys KeyRing, r *http.Request, requireCSRF bool) (Principal, error) {
	_, csrfToken, apiToken := ExtractCredentials(r)

	if apiToken != "" {
		var nowFn func() time.Time
		if keys.Now != nil {
			nowFn = keys.Now
		}
		fullID, uid, err := VerifyAPIToken(paths, apiToken, nowFn)
		if err != nil {
			return Principal{}, ErrAuthenticationFailed
		}
		return Principal{
			AuthID:      fullID,
			UserID:      uid,
			Method:      MethodAPIToken,
			RawAPIToken: apiToken,
		}, nil
	}

	ticket, uid, _, err := VerifyRequestTicket(keys, r)
	if err != nil {
		return Principal{}, ErrAuthenticationFailed
	}

	if requireCSRF && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if err := keys.VerifyCSRFToken(uid, csrfToken); err != nil {
			return Principal{}, ErrAuthenticationFailed
		}
	}

	return Principal{
		AuthID:    uid,
		UserID:    uid,
		Method:    MethodTicket,
		Ticket:    ticket,
		CSRFToken: csrfToken,
	}, nil
}

// FormatAuthCookie formats the Set-Cookie header for `LABAuthCookie` (`SameSite=Lax; Path=/; Secure`).
func FormatAuthCookie(ticket string, secure bool) string {
	enc := url.QueryEscape(ticket)
	attrs := "; Path=/; SameSite=Lax"
	if secure {
		attrs += "; Secure"
	}
	return CookieName + "=" + enc + attrs
}

// extractNamedValue replicates `PVE::APIServer::Formatter::extract_auth_value`:
// matches `<key>=<value>` or `<key> <value>` (stopping at `;` if inside a Cookie header) and URL-unescapes `<value>`.
func extractNamedValue(header, key string) string {
	vals := extractAllNamedValues(header, key)
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

func extractAllNamedValues(header, key string) []string {
	h := strings.TrimSpace(header)
	if h == "" || key == "" {
		return nil
	}
	var out []string
	for _, seg := range strings.Split(h, ";") {
		seg = strings.TrimSpace(seg)
		if len(seg) <= len(key) || !strings.HasPrefix(seg, key) {
			continue
		}
		sep := seg[len(key)]
		if sep != '=' && sep != ' ' {
			continue
		}
		rawVal := strings.TrimSpace(seg[len(key)+1:])
		if rawVal == "" {
			continue
		}
		if unesc, err := url.PathUnescape(rawVal); err == nil {
			out = append(out, unesc)
		} else {
			out = append(out, rawVal)
		}
	}
	return out
}
