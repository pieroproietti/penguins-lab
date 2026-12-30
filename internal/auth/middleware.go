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

// ExtractCredentials inspects Cookie, Authorization, and CSRFPreventionToken headers
// in the exact precedence order of `PVE::APIServer::AnyEvent`:
//  1. Cookie `PVEAuthCookie` (or `LABAuthCookie`)
//  2. Header `Authorization: PVEAuthCookie <ticket>` (or `LABAuthCookie`)
//  3. Header `Authorization: PVEAPIToken=<user>@<realm>!<tokenid>=<secret>` (or `LABAPIToken`)
func ExtractCredentials(r *http.Request) (ticket, csrfToken, apiToken string) {
	csrfToken = strings.TrimSpace(r.Header.Get(CSRFHeaderName))

	rawCookie := r.Header.Get("Cookie")
	ticket = extractNamedValue(rawCookie, CookieName)
	if ticket == "" {
		ticket = extractNamedValue(rawCookie, AltCookieName)
	}

	rawAuth := r.Header.Get("Authorization")
	if ticket == "" {
		ticket = extractNamedValue(rawAuth, CookieName)
		if ticket == "" {
			ticket = extractNamedValue(rawAuth, AltCookieName)
		}
	}

	if ticket == "" {
		apiToken = extractNamedValue(rawAuth, APITokenPrefix)
		if apiToken == "" {
			apiToken = extractNamedValue(rawAuth, AltAPITokenPrefix)
		}
	}
	return ticket, csrfToken, apiToken
}

// AuthenticateRequest verifies an HTTP request following `PVE::HTTPServer::auth_handler`:
//   - If apiToken is present: verifies token secret hash, skips CSRF check (stateless design).
//   - Otherwise requires a valid signed ticket; when requireCSRF is true (`labproxy`, non-GET),
//     it also enforces a valid `CSRFPreventionToken` header matching the ticket's UserID.
func AuthenticateRequest(paths config.Paths, keys KeyRing, r *http.Request, requireCSRF bool) (Principal, error) {
	ticket, csrfToken, apiToken := ExtractCredentials(r)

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

	if ticket == "" {
		return Principal{}, ErrAuthenticationFailed
	}

	uid, _, err := keys.VerifyTicket(ticket)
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

// FormatAuthCookie formats the Set-Cookie header for `PVEAuthCookie` (`SameSite=Lax; Path=/; Secure`).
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
	h := strings.TrimSpace(header)
	if h == "" || key == "" {
		return ""
	}
	// If this looks like a Cookie header (contains ';'), scan cookie pairs cleanly first.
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
			return ""
		}
		if unesc, err := url.PathUnescape(rawVal); err == nil {
			return unesc
		}
		return rawVal
	}
	return ""
}
