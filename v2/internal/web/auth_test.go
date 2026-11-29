package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aam/internal/password"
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
	testKey        = []byte("0123456789abcdef0123456789abcdef") // 32 bytes, stands in for session_key
	otherKey       = []byte("fedcba9876543210fedcba9876543210")
	testAdminHash  = "admin-hash-1"
	testViewerHash = "viewer-hash-1"
	testFP         = password.Fingerprint(testAdminHash, testViewerHash)
	testNow        = time.Unix(1800000000, 0)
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

// cookiePayload returns "v1.<role>.<issued>.<admin_unix>.<fp>" (17 s6.4).
func cookiePayload(role string, issued, admin int64, fp string) string {
	return fmt.Sprintf("v1.%s.%d.%d.%s", role, issued, admin, fp)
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

// WEB-101: encode/verify round trip for an admin login at now.
func TestWEB101_EncodeVerifyRoundTrip(t *testing.T) {
	now := testNow
	c := sessionClaims{Role: roleAdmin, Issued: now.Unix(), AdminUnix: now.Unix(), FP: testFP}
	value := encodeSession(testKey, c)

	// The encoded value must be exactly the 17 s6.4 format, so the MAC is checked, not just presence.
	want := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if value != want {
		t.Fatalf("encodeSession = %q, want %q", value, want)
	}

	got, ok := decodeSession(value, testKey, testAdminHash, testViewerHash, now)
	if !ok {
		t.Fatalf("decodeSession rejected a cookie it just issued")
	}
	if got.Role != roleAdmin || got.Issued != now.Unix() || got.AdminUnix != now.Unix() || got.FP != testFP {
		t.Errorf("round trip claims = %+v", got)
	}
	if !got.fresh(now) {
		t.Errorf("admin login at now: fresh = false, want true")
	}
}

// WEB-102: MAC tamper. Each change must be rejected. The baseline must verify first.
func TestWEB102_MACTamper(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if _, ok := decodeSession(valid, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("baseline admin cookie must verify before tampering")
	}

	// Escalation: a real viewer cookie with its MAC, role rewritten to admin.
	viewerValue := signed(testKey, cookiePayload(roleViewer, now.Unix(), 0, testFP))
	if _, ok := decodeSession(viewerValue, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("baseline viewer cookie must verify before tampering")
	}
	escalated := mutatePart(t, viewerValue, 1, func(string) string { return roleAdmin })

	cases := []struct {
		name  string
		value string
	}{
		{"role one char", mutatePart(t, valid, 1, bumpAt(0))},
		{"role viewer escalated to admin", escalated},
		{"issued last digit", mutatePart(t, valid, 2, bumpAt(len("1800000000")-1))},
		{"fingerprint one char", mutatePart(t, valid, 4, bumpAt(0))},
		{"mac one char", mutatePart(t, valid, 5, bumpAt(0))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := decodeSession(tc.value, testKey, testAdminHash, testViewerHash, now); ok {
				t.Errorf("tampered cookie %q accepted, want invalid", tc.value)
			}
		})
	}
}

// WEB-103: wrong key. A cookie signed with one session_key must not verify under another.
func TestWEB103_WrongKey(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if _, ok := decodeSession(valid, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("baseline must verify with the signing key")
	}
	if _, ok := decodeSession(valid, otherKey, testAdminHash, testViewerHash, now); ok {
		t.Errorf("cookie verified under a different session_key, want invalid")
	}
}

// WEB-104: fingerprint mismatch. A password change after issue must invalidate the cookie.
func TestWEB104_FingerprintMismatch(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if _, ok := decodeSession(valid, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("baseline must verify with the hashes it was issued under")
	}
	t.Run("admin hash changed", func(t *testing.T) {
		if _, ok := decodeSession(valid, testKey, "admin-hash-2", testViewerHash, now); ok {
			t.Errorf("cookie accepted after admin hash changed, want invalid")
		}
	})
	t.Run("viewer hash changed", func(t *testing.T) {
		if _, ok := decodeSession(valid, testKey, testAdminHash, "viewer-hash-2", now); ok {
			t.Errorf("cookie accepted after viewer hash changed, want invalid")
		}
	})
}

// WEB-105: SessionMaxAge boundary (12h-1s valid, 12h invalid). Viewer used to keep freshness out of it.
func TestWEB105_SessionMaxAgeBoundary(t *testing.T) {
	now := testNow
	almost := signed(testKey, cookiePayload(roleViewer, now.Add(-(SessionMaxAge-time.Second)).Unix(), 0, testFP))
	if _, ok := decodeSession(almost, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Errorf("issued now-(12h-1s): invalid, want valid")
	}
	exact := signed(testKey, cookiePayload(roleViewer, now.Add(-SessionMaxAge).Unix(), 0, testFP))
	if _, ok := decodeSession(exact, testKey, testAdminHash, testViewerHash, now); ok {
		t.Errorf("issued now-12h: valid, want invalid")
	}
}

// WEB-106: AdminFreshness boundary (30m-1s fresh, 30m stale; the stale session is still valid).
func TestWEB106_AdminFreshnessBoundary(t *testing.T) {
	now := testNow
	valid := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))

	atFresh := now.Add(AdminFreshness - time.Second)
	got, ok := decodeSession(valid, testKey, testAdminHash, testViewerHash, atFresh)
	if !ok {
		t.Fatalf("admin cookie at admin+30m-1s: invalid, want valid")
	}
	if !got.fresh(atFresh) {
		t.Errorf("admin cookie at admin+30m-1s: stale, want fresh")
	}

	atStale := now.Add(AdminFreshness)
	got, ok = decodeSession(valid, testKey, testAdminHash, testViewerHash, atStale)
	if !ok {
		t.Fatalf("admin cookie at admin+30m: invalid, want valid (stale, not invalid)")
	}
	if got.fresh(atStale) {
		t.Errorf("admin cookie at admin+30m: fresh, want stale")
	}
}

// WEB-107: future issued. issued = now+60s is valid, now+61s is invalid (clock moved back).
func TestWEB107_FutureIssued(t *testing.T) {
	now := testNow
	ok60 := signed(testKey, cookiePayload(roleViewer, now.Add(60*time.Second).Unix(), 0, testFP))
	if _, ok := decodeSession(ok60, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Errorf("issued now+60s: invalid, want valid")
	}
	ok61 := signed(testKey, cookiePayload(roleViewer, now.Add(61*time.Second).Unix(), 0, testFP))
	if _, ok := decodeSession(ok61, testKey, testAdminHash, testViewerHash, now); ok {
		t.Errorf("issued now+61s: valid, want invalid")
	}
}

// WEB-108: viewer with admin_unix != 0 is invalid. admin_unix 0 is the control.
func TestWEB108_ViewerWithAdminUnix(t *testing.T) {
	now := testNow
	control := signed(testKey, cookiePayload(roleViewer, now.Unix(), 0, testFP))
	if _, ok := decodeSession(control, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("viewer with admin_unix=0: invalid, want valid")
	}
	bad := signed(testKey, cookiePayload(roleViewer, now.Unix(), 5, testFP))
	if _, ok := decodeSession(bad, testKey, testAdminHash, testViewerHash, now); ok {
		t.Errorf("viewer with admin_unix=5: valid, want invalid")
	}
}

// WEB-109: admin_unix > issued is invalid. admin_unix == issued is the control.
func TestWEB109_AdminUnixAfterIssued(t *testing.T) {
	now := testNow
	control := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if _, ok := decodeSession(control, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("admin with admin_unix == issued: invalid, want valid")
	}
	bad := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix()+1, testFP))
	if _, ok := decodeSession(bad, testKey, testAdminHash, testViewerHash, now); ok {
		t.Errorf("admin with admin_unix > issued: valid, want invalid")
	}
}

// WEB-110: parse errors. Each malformed payload carries a correct MAC, so only the parse rule rejects it.
func TestWEB110_ParseErrors(t *testing.T) {
	now := testNow
	i := now.Unix()
	control := signed(testKey, cookiePayload(roleAdmin, i, i, testFP))
	if _, ok := decodeSession(control, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("control admin cookie: invalid, want valid")
	}
	bad := []struct {
		name  string
		value string
	}{
		{"5 parts", signed(testKey, fmt.Sprintf("v1.admin.%d.%d", i, i))},
		{"7 parts", signed(testKey, cookiePayload(roleAdmin, i, i, testFP)+".extra")},
		{"version v2", signed(testKey, fmt.Sprintf("v2.admin.%d.%d.%s", i, i, testFP))},
		{"role root", signed(testKey, cookiePayload("root", i, i, testFP))},
		{"negative issued", signed(testKey, cookiePayload(roleViewer, -1, 0, testFP))},
		{"fingerprint 15 hex", signed(testKey, cookiePayload(roleAdmin, i, i, testFP[:15]))},
		{"fingerprint uppercase hex", signed(testKey, cookiePayload(roleAdmin, i, i, strings.ToUpper(testFP)))},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := decodeSession(tc.value, testKey, testAdminHash, testViewerHash, now); ok {
				t.Errorf("malformed cookie %q accepted, want invalid", tc.value)
			}
		})
	}
}

// WEB-111: cookie attributes on a login. Secure, HttpOnly, SameSite=Lax, Path=/; no Max-Age, Expires or Domain.
func TestWEB111_CookieAttributes(t *testing.T) {
	value := signed(testKey, cookiePayload(roleAdmin, testNow.Unix(), testNow.Unix(), testFP))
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
