package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// M5-C02 tests: HMAC session cookie, roles, admin freshness, `next` validation
// (17 s6.4, s6.6; s13.2 WEB-101..WEB-112). Pure unit tests; `now` is injected.
//
// The STUB block below is compile-only so this file builds before web/auth.go
// exists. Every stub body is wrong on purpose, so the tests fail on assertions.
// When auth.go lands: move the declarations there and delete the STUB block.
// ---------------------------------------------------------------------------

// ---- shared fixtures and helpers -------------------------------------------

var (
	testKey  = []byte("0123456789abcdef0123456789abcdef") // 32 bytes, stands in for session_key
	otherKey = []byte("fedcba9876543210fedcba9876543210")
	testNow  = time.Unix(1800000000, 0)
)

// macOf is the spec MAC: base64url(HMAC-SHA256(key, payload)), no padding (17 s6.4).
func macOf(key []byte, payload string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// signed returns payload + "." + mac, so a test can build a malformed payload
// whose MAC is still correct. Then only the parse rule can reject it.
func signed(key []byte, payload string) string {
	return payload + "." + macOf(key, payload)
}

// cookiePayload returns "v2.<user>.<epoch>.<issued>.<password_unix>" (17 s6.4, P281).
func cookiePayload(user, epoch, issued, pw int64) string {
	return fmt.Sprintf("v2.%d.%d.%d.%d", user, epoch, issued, pw)
}

// bump returns a different character of the same kind, so a tampered cookie
// keeps a valid shape.
func bump(c byte) byte {
	switch c {
	case '9':
		return '0'
	case 'f', 'Z':
		return 'a'
	case 'z':
		return 'A'
	}
	return c + 1
}

// mutatePart applies mutate to dot-separated part idx of a 6-part cookie value.
func mutatePart(t *testing.T, value string, idx int, mutate func(string) string) string {
	t.Helper()
	parts := strings.Split(value, ".")
	if len(parts) != 6 {
		t.Fatalf("test fixture cookie has %d parts, want 6: %q", len(parts), value)
	}
	parts[idx] = mutate(parts[idx])
	return strings.Join(parts, ".")
}

// bumpAt changes one character at position at of the string.
func bumpAt(at int) func(string) string {
	return func(s string) string {
		b := []byte(s)
		b[at] = bump(b[at])
		return string(b)
	}
}

// ---------------------------------------------------------------------------
// WEB-101..WEB-112
// ---------------------------------------------------------------------------

// WEB-101: encode/verify round trip for a password login at now.
func TestWEB101_EncodeVerifyRoundTrip(t *testing.T) {
	now := testNow
	c := sessionClaims{UserID: 7, Epoch: 3, Issued: now.Unix(), PwUnix: now.Unix()}
	value := encodeSession(testKey, c)

	// The encoded value must be exactly the format, so the MAC is checked, not just presence.
	want := signed(testKey, cookiePayload(7, 3, now.Unix(), now.Unix()))
	if value != want {
		t.Fatalf("encodeSession = %q, want %q", value, want)
	}
	got, ok := decodeSession(value, testKey, now)
	if !ok {
		t.Fatalf("decodeSession rejected a cookie it just issued")
	}
	if got != c {
		t.Errorf("round trip claims = %+v, want %+v", got, c)
	}
	if !got.fresh(now) {
		t.Errorf("password login at now: fresh = false, want true")
	}
}

// WEB-102: MAC tamper. Each change must be rejected. The baseline must verify first.
func TestWEB102_MACTamper(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(7, 3, now.Unix(), now.Unix()))
	if _, ok := decodeSession(valid, testKey, now); !ok {
		t.Fatalf("baseline cookie must verify before tampering")
	}
	cases := []struct {
		name  string
		value string
	}{
		{"user changed", mutatePart(t, valid, 1, func(string) string { return "1" })},
		{"epoch one char", mutatePart(t, valid, 2, bumpAt(0))},
		{"issued last digit", mutatePart(t, valid, 3, bumpAt(len("1800000000")-1))},
		{"password time last digit", mutatePart(t, valid, 4, bumpAt(len("1800000000")-1))},
		{"mac one char", mutatePart(t, valid, 5, bumpAt(0))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := decodeSession(tc.value, testKey, now); ok {
				t.Errorf("tampered cookie %q accepted, want invalid", tc.value)
			}
		})
	}
}

// WEB-103: wrong key. A cookie signed with one session_key must not verify under another.
func TestWEB103_WrongKey(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(7, 0, now.Unix(), now.Unix()))
	if _, ok := decodeSession(valid, testKey, now); !ok {
		t.Fatalf("baseline must verify with the signing key")
	}
	if _, ok := decodeSession(valid, otherKey, now); ok {
		t.Errorf("cookie verified under a different session_key, want invalid")
	}
}

// WEB-104 and WEB-121 (P281): the gate loads the user row on every request. A new password (new epoch) and a
// removal end that user's sessions at once; another user's session goes on.
func TestWEB104_PasswordChangeAndRemovalEndSessions(t *testing.T) {
	ctx := context.Background()
	for _, how := range []string{"new password", "removed"} {
		t.Run(how, func(t *testing.T) {
			e := newSrvEnv(t, srvProbeRoutes()).ready(t)
			admin, user := e.cookie(srvSessFresh), e.cookie(srvSessViewer)
			get := func(c *http.Cookie) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodGet, "https://"+srvHost+"/status", nil)
				req.AddCookie(c)
				rec := httptest.NewRecorder()
				e.srv.Handler().ServeHTTP(rec, req)
				return rec
			}
			if rec := get(user); rec.Code != http.StatusOK {
				t.Fatalf("control: status = %d, want 200", rec.Code)
			}
			u := seedUser(t, e.env.DB, "User", roleViewer, srvUserHash)
			var err error
			if how == "removed" {
				err = e.env.DB.RemoveUser(ctx, u.ID, tstSetup)
			} else {
				err = e.env.DB.SetUserPassword(ctx, u.ID, "fake$new", false, tstSetup)
			}
			if err != nil {
				t.Fatal(err)
			}
			rec := get(user)
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=%2Fstatus&why=ended" {
				t.Errorf("old cookie: status %d Location %q, want 303 to the login with why=ended", rec.Code, rec.Header().Get("Location"))
			}
			if !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
				t.Error("old cookie not cleared")
			}
			if rec := get(admin); rec.Code != http.StatusOK {
				t.Errorf("the Admin's session ended too: status %d", rec.Code)
			}
		})
	}
}

// WEB-105: SessionMaxAge boundary (12h-1s valid, 12h invalid).
func TestWEB105_SessionMaxAgeBoundary(t *testing.T) {
	now := testNow
	at := now.Add(-(SessionMaxAge - time.Second)).Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, at, at)), testKey, now); !ok {
		t.Errorf("issued now-(12h-1s): invalid, want valid")
	}
	at = now.Add(-SessionMaxAge).Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, at, at)), testKey, now); ok {
		t.Errorf("issued now-12h: valid, want invalid")
	}
}

// WEB-106: AdminFreshness boundary (30m-1s fresh, 30m stale; the stale session is still valid).
func TestWEB106_AdminFreshnessBoundary(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(7, 0, now.Unix(), now.Unix()))
	atFresh := now.Add(AdminFreshness - time.Second)
	got, ok := decodeSession(valid, testKey, atFresh)
	if !ok || !got.fresh(atFresh) {
		t.Errorf("at +30m-1s: valid=%v fresh=%v, want both", ok, got.fresh(atFresh))
	}
	atStale := now.Add(AdminFreshness)
	got, ok = decodeSession(valid, testKey, atStale)
	if !ok {
		t.Fatalf("at +30m: invalid, want valid (stale, not invalid)")
	}
	if got.fresh(atStale) {
		t.Errorf("at +30m: fresh, want stale")
	}
}

// WEB-107: future issued. issued = now+60s is valid, now+61s is invalid (clock moved back).
func TestWEB107_FutureIssued(t *testing.T) {
	now := testNow
	at := now.Add(60 * time.Second).Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, at, at)), testKey, now); !ok {
		t.Errorf("issued now+60s: invalid, want valid")
	}
	at = now.Add(61 * time.Second).Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, at, at)), testKey, now); ok {
		t.Errorf("issued now+61s: valid, want invalid")
	}
}

// WEB-108: the cookie names no role (the user row does), and user 0 is invalid.
func TestWEB108_NoRoleInCookie(t *testing.T) {
	now := testNow.Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, now, now)), testKey, testNow); !ok {
		t.Fatalf("control: invalid, want valid")
	}
	if _, ok := decodeSession(signed(testKey, cookiePayload(0, 0, now, now)), testKey, testNow); ok {
		t.Errorf("user 0: valid, want invalid")
	}
	if _, ok := decodeSession(signed(testKey, fmt.Sprintf("v2.admin.0.%d.%d", now, now)), testKey, testNow); ok {
		t.Errorf("a role in the place of the user id: valid, want invalid")
	}
}

// WEB-109: password time > issued is invalid. Equal is the control.
func TestWEB109_PasswordTimeAfterIssued(t *testing.T) {
	now := testNow.Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, now, now)), testKey, testNow); !ok {
		t.Fatalf("password time == issued: invalid, want valid")
	}
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, now, now+1)), testKey, testNow); ok {
		t.Errorf("password time > issued: valid, want invalid")
	}
}

// WEB-110: parse errors. Each malformed payload carries a correct MAC, so only the parse rule rejects it.
func TestWEB110_ParseErrors(t *testing.T) {
	i := testNow.Unix()
	if _, ok := decodeSession(signed(testKey, cookiePayload(7, 0, i, i)), testKey, testNow); !ok {
		t.Fatalf("control cookie: invalid, want valid")
	}
	bad := []struct {
		name  string
		value string
	}{
		{"5 parts", signed(testKey, fmt.Sprintf("v2.7.0.%d", i))},
		{"7 parts", signed(testKey, cookiePayload(7, 0, i, i)+".extra")},
		{"version v1", signed(testKey, fmt.Sprintf("v1.admin.%d.%d.0123456789abcdef", i, i))},
		{"version v1 shape of v2", signed(testKey, fmt.Sprintf("v1.7.0.%d.%d", i, i))},
		{"negative issued", signed(testKey, cookiePayload(7, 0, -1, 0))},
		{"empty epoch", signed(testKey, fmt.Sprintf("v2.7..%d.%d", i, i))},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := decodeSession(tc.value, testKey, testNow); ok {
				t.Errorf("malformed cookie %q accepted, want invalid", tc.value)
			}
		})
	}
}

// WEB-111: cookie attributes on a login. Secure, HttpOnly, SameSite=Lax, Path=/; no Max-Age, Expires or Domain.
func TestWEB111_CookieAttributes(t *testing.T) {
	value := signed(testKey, cookiePayload(7, 0, testNow.Unix(), testNow.Unix()))
	rec := httptest.NewRecorder()
	writeSessionCookie(rec, value)
	hdr := rec.Header().Get("Set-Cookie")
	if !strings.HasPrefix(hdr, sessionCookieName+"="+value+";") {
		t.Fatalf("Set-Cookie = %q, want prefix %q", hdr, sessionCookieName+"="+value+";")
	}

	attrs := map[string]string{}
	for _, part := range strings.Split(hdr, ";")[1:] {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		attrs[strings.ToLower(k)] = v
	}
	if _, ok := attrs["secure"]; !ok {
		t.Errorf("Set-Cookie %q: missing Secure", hdr)
	}
	if _, ok := attrs["httponly"]; !ok {
		t.Errorf("Set-Cookie %q: missing HttpOnly", hdr)
	}
	if v, ok := attrs["samesite"]; !ok || !strings.EqualFold(v, "lax") {
		t.Errorf("Set-Cookie %q: SameSite = %q, want Lax", hdr, v)
	}
	if v, ok := attrs["path"]; !ok || v != "/" {
		t.Errorf("Set-Cookie %q: Path = %q, want /", hdr, v)
	}
	for _, banned := range []string{"max-age", "expires", "domain"} {
		if _, ok := attrs[banned]; ok {
			t.Errorf("Set-Cookie %q: forbidden attribute %s present", hdr, banned)
		}
	}
}

// WEB-112: `next` validation (17 s6.6). Accepted targets are kept; everything else becomes /status.
func TestWEB112_NextValidation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"status kept", "/status", "/status"},
		{"path with query kept", "/runs/5?x=1", "/runs/5?x=1"},
		{"512 bytes kept", "/" + strings.Repeat("a", 511), "/" + strings.Repeat("a", 511)},
		{"protocol-relative", "//evil", "/status"},
		{"backslash second char", `/\evil`, "/status"},
		{"absolute URL", "https://x", "/status"},
		{"backslash inside", `/a\b`, "/status"},
		{"javascript scheme", "javascript:x", "/status"},
		{"empty", "", "/status"},
		{"513 bytes", "/" + strings.Repeat("a", 512), "/status"},
		{"login target", "/login", "/status"},
		{"logout target", "/logout", "/status"},
		{"decoded control (%0d)", "/a%0d", "/status"},
		{"raw control byte", "/a\x01b", "/status"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := safeNext(tc.raw); got != tc.want {
				t.Errorf("safeNext(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
