package web

// Session cookie: stateless HMAC-SHA256 token, pure encode/verify with `now` passed in (17 s5.1, s6.4).
// The cookie is valid only while the password fingerprint it was issued under still matches (WEB-104).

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

	"aam/internal/password"
)

const (
	sessionCookieName = "aam_s"
	sessionVersion    = "v1"
	roleAdmin         = "admin"
	roleViewer        = "viewer"

	// SessionMaxAge is the hard lifetime of a cookie, measured from issued (17 s6.4).
	SessionMaxAge = 12 * time.Hour
	// AdminFreshness is how long after an admin login the admin routes stay open (17 s6.4).
	AdminFreshness = 30 * time.Minute

	// sessionFutureSkew is how far issued may lie in the future before the cookie counts as a clock-moved-back case.
	sessionFutureSkew = 60 * time.Second
	// nextMaxBytes bounds the `next` parameter (17 s6.6).
	nextMaxBytes = 512
)

// sessionClaims is the decoded cookie payload (17 s6.4).
type sessionClaims struct {
	Role      string // roleAdmin or roleViewer
	Issued    int64  // unix seconds of issue (login time)
	AdminUnix int64  // unix seconds of the last admin login; 0 for viewer
	FP        string // password.Fingerprint(adminHash, viewerHash) at issue time
}

// encodeSession returns "v1.<role>.<issued>.<admin_unix>.<fp>.<mac>" (17 s6.4).
// The session key is used directly as the HMAC key, with no derivation.
func encodeSession(key []byte, c sessionClaims) string {
	payload := strings.Join([]string{
		sessionVersion,
		c.Role,
		strconv.FormatInt(c.Issued, 10),
		strconv.FormatInt(c.AdminUnix, 10),
		c.FP,
	}, ".")
	return payload + "." + sessionMAC(key, payload)
}

// decodeSession verifies a cookie value at time now (17 s6.4 verify steps 1-5).
// ok=false means "invalid" (none of the claims are trusted). Every failure gives the same answer.
func decodeSession(value string, key []byte, adminHash, viewerHash string, now time.Time) (sessionClaims, bool) {
	// Step 1: shape and parse.
	parts := strings.Split(value, ".")
	if len(parts) != 6 || parts[0] != sessionVersion {
		return sessionClaims{}, false
	}
	role := parts[1]
	if role != roleAdmin && role != roleViewer {
		return sessionClaims{}, false
	}
	issued, ok := parseClaimInt(parts[2])
	if !ok {
		return sessionClaims{}, false
	}
	adminUnix, ok := parseClaimInt(parts[3])
	if !ok {
		return sessionClaims{}, false
	}
	fp := parts[4]
	if !validFingerprint(fp) {
		return sessionClaims{}, false
	}
	if len(key) == 0 {
		return sessionClaims{}, false
	}

	// Step 2: MAC over the first five parts, constant-time compare.
	payload := strings.Join(parts[:5], ".")
	if !hmac.Equal([]byte(sessionMAC(key, payload)), []byte(parts[5])) {
		return sessionClaims{}, false
	}

	// Step 3: the password fingerprint must still match the current hashes.
	if fp != password.Fingerprint(adminHash, viewerHash) {
		return sessionClaims{}, false
	}

	// Step 4: lifetime, and no issue time far in the future.
	nowSec := now.Unix()
	if nowSec-issued >= int64(SessionMaxAge/time.Second) {
		return sessionClaims{}, false
	}
	if issued > nowSec+int64(sessionFutureSkew/time.Second) {
		return sessionClaims{}, false
	}

	// Step 5: role and admin_unix must agree.
	switch role {
	case roleViewer:
		if adminUnix != 0 {
			return sessionClaims{}, false
		}
	case roleAdmin:
		if adminUnix > issued {
			return sessionClaims{}, false
		}
	}

	return sessionClaims{Role: role, Issued: issued, AdminUnix: adminUnix, FP: fp}, true
}

// fresh reports whether an admin session is inside AdminFreshness at now (17 s6.4).
// Exactly AdminFreshness old is stale. A viewer session is never fresh.
func (c sessionClaims) fresh(now time.Time) bool {
	if c.Role != roleAdmin {
		return false
	}
	return now.Unix()-c.AdminUnix < int64(AdminFreshness/time.Second)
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

// validFingerprint reports whether fp is exactly 16 lowercase hex characters.
func validFingerprint(fp string) bool {
	if len(fp) != 16 {
		return false
	}
	for i := 0; i < len(fp); i++ {
		c := fp[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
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
