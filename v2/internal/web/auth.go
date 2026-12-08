package web

// Session cookie: HMAC-SHA256 token over the user id, the user's epoch, the issue time and the time of the last
// password login (17 s5.1, s6.4, P281). The role and the name are not in the cookie: the gate loads the user row
// on every request, so a removed user, or one whose password was reset (new epoch), is logged out at once.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aam/internal/store"
)

const (
	sessionCookieName = "aam_s"
	sessionVersion    = "v2"
	roleAdmin         = store.RoleAdmin
	roleViewer        = store.RoleUser // the second role, shown as "User"

	// SessionMaxAge is the hard lifetime of a cookie, measured from issued (17 s6.4).
	SessionMaxAge = 12 * time.Hour
	// AdminFreshness is how long after a password login the pages and actions that need a fresh login stay open
	// (17 s6.4).
	AdminFreshness = 30 * time.Minute

	// sessionFutureSkew is how far issued may lie in the future before the cookie counts as a clock-moved-back case.
	sessionFutureSkew = 60 * time.Second
	// nextMaxBytes bounds the `next` parameter (17 s6.6).
	nextMaxBytes = 512
)

// sessionClaims is the decoded cookie payload, plus what the gate reads from the user row.
type sessionClaims struct {
	UserID int64
	Epoch  int64
	Issued int64 // unix seconds of issue
	PwUnix int64 // unix seconds of the last password login

	// From the user row, not from the cookie.
	Name       string
	Role       string // roleAdmin or roleViewer
	MustChange bool
}

// encodeSession returns "v2.<user>.<epoch>.<issued>.<password_unix>.<mac>".
// The session key is used directly as the HMAC key, with no derivation.
func encodeSession(key []byte, c sessionClaims) string {
	payload := strings.Join([]string{
		sessionVersion,
		strconv.FormatInt(c.UserID, 10),
		strconv.FormatInt(c.Epoch, 10),
		strconv.FormatInt(c.Issued, 10),
		strconv.FormatInt(c.PwUnix, 10),
	}, ".")
	return payload + "." + sessionMAC(key, payload)
}

// decodeSession verifies a cookie value at time now (17 s6.4 verify steps). ok=false means "invalid" (none of
// the claims are trusted). Every failure gives the same answer. It does not look at the user row.
func decodeSession(value string, key []byte, now time.Time) (sessionClaims, bool) {
	// Step 1: shape and parse.
	parts := strings.Split(value, ".")
	if len(parts) != 6 || parts[0] != sessionVersion {
		return sessionClaims{}, false
	}
	var n [4]int64
	for i := range n {
		v, ok := parseClaimInt(parts[i+1])
		if !ok {
			return sessionClaims{}, false
		}
		n[i] = v
	}
	c := sessionClaims{UserID: n[0], Epoch: n[1], Issued: n[2], PwUnix: n[3]}
	if len(key) == 0 || c.UserID == 0 {
		return sessionClaims{}, false
	}

	// Step 2: MAC over the first five parts, constant-time compare.
	payload := strings.Join(parts[:5], ".")
	if !hmac.Equal([]byte(sessionMAC(key, payload)), []byte(parts[5])) {
		return sessionClaims{}, false
	}

	// Step 3: lifetime, no issue time far in the future, and no password login after the issue.
	nowSec := now.Unix()
	if nowSec-c.Issued >= int64(SessionMaxAge/time.Second) {
		return sessionClaims{}, false
	}
	if c.Issued > nowSec+int64(sessionFutureSkew/time.Second) || c.PwUnix > c.Issued {
		return sessionClaims{}, false
	}
	return c, true
}

// fresh reports whether the last password login is inside AdminFreshness at now (17 s6.4).
// Exactly AdminFreshness old is stale.
func (c sessionClaims) fresh(now time.Time) bool {
	return now.Unix()-c.PwUnix < int64(AdminFreshness/time.Second)
}

// safeNext returns raw when it is an accepted `next` target (17 s6.6), else "/status".
func safeNext(raw string) string {
	if nextTargetOK(raw) {
		return raw
	}
	return "/status"
}

// writeSessionCookie sets aam_s=<value> with the attributes of 17 s6.4.
// No Max-Age, Expires or Domain: the cookie is a browser-session cookie scoped to this host.
func writeSessionCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// sessionMAC is base64url(HMAC-SHA256(key, payload)) without padding (17 s6.4).
func sessionMAC(key []byte, payload string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// parseClaimInt accepts a canonical base-10 int64 >= 0: digits only, no sign, no leading zero.
// encodeSession writes exactly this form, so anything else is rejected.
func parseClaimInt(s string) (int64, bool) {
	if s == "" || len(s) > 19 {
		return 0, false
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// nextTargetOK applies the 17 s6.6 rules. The decoded form is checked too, so an escaped
// control character or backslash (for example "%0d") is refused like a raw one.
func nextTargetOK(raw string) bool {
	if raw == "" || len(raw) > nextMaxBytes || raw[0] != '/' {
		return false
	}
	if len(raw) > 1 && (raw[1] == '/' || raw[1] == '\\') {
		return false
	}
	if strings.Contains(raw, `\`) || strings.Contains(raw, "://") {
		return false
	}
	if !utf8.ValidString(raw) || hasControl(raw) {
		return false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || hasControl(decoded) || strings.Contains(decoded, `\`) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return false
	}
	if u.Path == "/login" || u.Path == "/logout" {
		return false
	}
	return true
}

// hasControl reports whether s contains any control character (C0, DEL, C1).
func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
