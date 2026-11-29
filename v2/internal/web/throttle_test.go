package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/password"
)

// ---------------------------------------------------------------------------
// M5-C03 tests: login attempt core and logout response (17 s6.5, s13.2;
// WEB-113..WEB-123). Pure unit tests: the verifier, the failure sleeper, the
// clock (`now`) and the logger are all injected. Admin freshness itself is
// fresh() from M5-C02 (WEB-106), so it has no new rows here.
//
// Scope note: WEB-121 and WEB-122 also name a GET /status -> 303 /login step.
// That step belongs to the route gate (M5-C05) and the handlers (M5-C08), so
// this file checks the verification that causes it, and nothing more.
//
// The STUB block below is compile-only so this file builds before the login
// core exists. Every stub body is wrong on purpose, so the tests fail on
// assertions. When auth.go lands: move the declarations there and delete the
// STUB block.
// ---------------------------------------------------------------------------

// ---- fixtures and helpers ---------------------------------------------------

const (
	thrAdminPW  = "admin-pass-Alpha-41"
	thrViewerPW = "viewer-pass-Beta-42"
	thrWrongPW  = "not-the-password-99"
	thrCanaryPW = "canary-pw-Zeta-917"
	thrNext     = "/runs/5?x=1"
)

// thrHash is a stand-in PHC string that thrFakeVerify accepts only for the matching password.
func thrHash(pw string) string { return "fake$" + pw }

var (
	thrAdminHash  = thrHash(thrAdminPW)
	thrViewerHash = thrHash(thrViewerPW)
)

// thrFakeVerify behaves like password.Verify for the fake hashes: a malformed hash is an error,
// a well-formed one compares the password.
func thrFakeVerify(phc, pw string) (bool, error) {
	if !strings.HasPrefix(phc, "fake$") {
		return false, password.ErrMalformed
	}
	return phc == thrHash(pw), nil
}

// thrRecorder records every verify call and every sleep, in order, safe across goroutines.
type thrRecorder struct {
	mu     sync.Mutex
	events []string
}

func (r *thrRecorder) add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, s)
}

func (r *thrRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.events...)
}

// count returns how many recorded events start with prefix.
func (r *thrRecorder) count(prefix string) int {
	n := 0
	for _, e := range r.snapshot() {
		if strings.HasPrefix(e, prefix) {
			n++
		}
	}
	return n
}

// verify is the fake verifier. It records "verify:<phc>" before it answers.
func (r *thrRecorder) verify(phc, pw string) (bool, error) {
	r.add("verify:" + phc)
	return thrFakeVerify(phc, pw)
}

// thrSleeper records each requested sleep duration and does not block.
type thrSleeper struct {
	mu    sync.Mutex
	calls []time.Duration
}

func (s *thrSleeper) sleep(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, d)
}

func (s *thrSleeper) durations() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.calls...)
}

// thrSafeBuf is a bytes.Buffer that may be written from several goroutines.
type thrSafeBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *thrSafeBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *thrSafeBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// thrLogger writes text log records to w, so the tests can read outcome and level.
func thrLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, nil))
}

// thrLinesWith returns the log lines that contain sub.
func thrLinesWith(logs, sub string) []string {
	var out []string
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, sub) {
			out = append(out, line)
		}
	}
	return out
}

// thrCookieAttrs parses a Set-Cookie header into lower-cased attribute names and values.
// The name=value pair is kept under the key "".
func thrCookieAttrs(hdr string) map[string]string {
	attrs := map[string]string{}
	for i, part := range strings.Split(hdr, ";") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		if i == 0 {
			attrs[""] = k + "=" + v
			continue
		}
		attrs[strings.ToLower(k)] = v
	}
	return attrs
}

// ---------------------------------------------------------------------------
// WEB-113..WEB-123
// ---------------------------------------------------------------------------

// WEB-113: correct admin password -> 303 to the validated next; role admin, admin_unix = issued = now.
func TestWEB113_LoginAdmin(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))

	got := g.attempt(thrAdminHash, thrViewerHash, thrAdminPW, thrNext, now)
	if got.Status != http.StatusSeeOther {
		t.Fatalf("admin login status = %d, want 303", got.Status)
	}
	if got.Location != thrNext {
		t.Errorf("admin login Location = %q, want %q", got.Location, thrNext)
	}
	if got.Role != roleAdmin || got.Claims.Role != roleAdmin {
		t.Errorf("admin login role = %q / claims %q, want admin", got.Role, got.Claims.Role)
	}
	if got.Claims.Issued != now.Unix() || got.Claims.AdminUnix != now.Unix() {
		t.Errorf("admin claims issued=%d admin_unix=%d, want both %d", got.Claims.Issued, got.Claims.AdminUnix, now.Unix())
	}

	t.Run("unsafe next becomes /status", func(t *testing.T) {
		got := g.attempt(thrAdminHash, thrViewerHash, thrAdminPW, "//evil", now)
		if got.Status != http.StatusSeeOther || got.Location != "/status" {
			t.Errorf("admin login with next //evil: status=%d Location=%q, want 303 /status", got.Status, got.Location)
		}
	})

	t.Run("admin hash checked first and alone on success", func(t *testing.T) {
		rec := &thrRecorder{}
		g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))
		g.attempt(thrAdminHash, thrViewerHash, thrAdminPW, thrNext, now)
		if ev := rec.snapshot(); len(ev) != 1 || ev[0] != "verify:"+thrAdminHash {
			t.Errorf("verify events = %v, want only the admin hash (viewer must not be tried after an admin match)", ev)
		}
	})
}

// WEB-114: viewer password with viewer_hash set -> 303; role viewer, admin_unix 0.
func TestWEB114_LoginViewer(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))

	got := g.attempt(thrAdminHash, thrViewerHash, thrViewerPW, thrNext, now)
	if got.Status != http.StatusSeeOther {
		t.Fatalf("viewer login status = %d, want 303", got.Status)
	}
	if got.Role != roleViewer || got.Claims.Role != roleViewer {
		t.Errorf("viewer login role = %q / claims %q, want viewer", got.Role, got.Claims.Role)
	}
	if got.Claims.AdminUnix != 0 {
		t.Errorf("viewer claims admin_unix = %d, want 0", got.Claims.AdminUnix)
	}
	if got.Claims.Issued != now.Unix() {
		t.Errorf("viewer claims issued = %d, want %d", got.Claims.Issued, now.Unix())
	}
	want := []string{"verify:" + thrAdminHash, "verify:" + thrViewerHash}
	if ev := rec.snapshot(); strings.Join(ev, "|") != strings.Join(want, "|") {
		t.Errorf("verify order = %v, want admin then viewer %v", ev, want)
	}
}

// WEB-115: viewer_hash empty -> any other password is 401; the empty viewer hash is never verified.
func TestWEB115_ViewerHashEmpty(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))

	got := g.attempt(thrAdminHash, "", "viewer-guess-Gamma-43", thrNext, now)
	if got.Status != http.StatusUnauthorized {
		t.Errorf("non-admin password with no viewer hash: status = %d, want 401", got.Status)
	}
	want := []string{"verify:" + thrAdminHash}
	if ev := rec.snapshot(); strings.Join(ev, "|") != strings.Join(want, "|") {
		t.Errorf("verify events = %v, want only the admin hash %v", ev, want)
	}

	control := g.attempt(thrAdminHash, "", thrAdminPW, thrNext, now)
	if control.Status != http.StatusSeeOther || control.Role != roleAdmin {
		t.Errorf("admin password with viewer hash empty: status=%d role=%q, want 303 admin", control.Status, control.Role)
	}
}

// WEB-116: wrong password -> 401 after a sleep of at least LoginFailDelay (one sleep, 1 s), body "Wrong password.".
// Sub-cases: a success never sleeps, and an empty password is refused before any sleep.
func TestWEB116_WrongPasswordDelay(t *testing.T) {
	now := testNow
	t.Run("wrong password", func(t *testing.T) {
		rec := &thrRecorder{}
		sl := &thrSleeper{}
		g := newLoginGate(rec.verify, sl.sleep, thrLogger(io.Discard))
		if LoginFailDelay != time.Second {
			t.Errorf("LoginFailDelay = %v, want 1s", LoginFailDelay)
		}
		got := g.attempt(thrAdminHash, thrViewerHash, thrWrongPW, thrNext, now)
		if got.Status != http.StatusUnauthorized {
			t.Errorf("wrong password status = %d, want 401", got.Status)
		}
		if got.Message != "Wrong password." {
			t.Errorf("wrong password body = %q, want %q", got.Message, "Wrong password.")
		}
		d := sl.durations()
		if len(d) != 1 {
			t.Fatalf("sleep calls = %v, want exactly one", d)
		}
		if d[0] < LoginFailDelay {
			t.Errorf("sleep = %v, want >= LoginFailDelay %v", d[0], LoginFailDelay)
		}
	})

	t.Run("success does not sleep", func(t *testing.T) {
		sl := &thrSleeper{}
		g := newLoginGate((&thrRecorder{}).verify, sl.sleep, thrLogger(io.Discard))
		got := g.attempt(thrAdminHash, thrViewerHash, thrAdminPW, thrNext, now)
		if got.Status != http.StatusSeeOther {
			t.Errorf("admin login status = %d, want 303", got.Status)
		}
		if d := sl.durations(); len(d) != 0 {
			t.Errorf("successful login slept %v, want no sleep", d)
		}
	})

	t.Run("empty password does not sleep", func(t *testing.T) {
		sl := &thrSleeper{}
		g := newLoginGate((&thrRecorder{}).verify, sl.sleep, thrLogger(io.Discard))
		g.attempt(thrAdminHash, thrViewerHash, "", thrNext, now)
		if d := sl.durations(); len(d) != 0 {
			t.Errorf("empty password slept %v, want no sleep (refused at step 1)", d)
		}
	})
}

// WEB-117: two concurrent wrong logins. The second verification must start only after the first
// one's sleep has ended, because the sleep runs inside the global mutex.
func TestWEB117_GlobalMutex(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseAll()

	// The fake sleeper parks the first login until the test releases it.
	sleep := func(time.Duration) {
		rec.add("sleep:start")
		entered <- struct{}{}
		<-release
		rec.add("sleep:end")
	}
	g := newLoginGate(rec.verify, sleep, thrLogger(io.Discard))
	done := make(chan loginResult, 2)

	go func() { done <- g.attempt(thrAdminHash, thrViewerHash, thrWrongPW, thrNext, now) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first wrong login never reached its sleep")
	}
	before := rec.count("verify:")

	go func() { done <- g.attempt(thrAdminHash, thrViewerHash, thrWrongPW+"-2", thrNext, now) }()
	time.Sleep(100 * time.Millisecond)
	if after := rec.count("verify:"); after != before {
		t.Fatalf("second login verified while first login slept: verify calls %d -> %d, want no change", before, after)
	}

	releaseAll()
	for i := 0; i < 2; i++ {
		select {
		case res := <-done:
			if res.Status != http.StatusUnauthorized {
				t.Errorf("concurrent wrong login status = %d, want 401", res.Status)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a login attempt did not finish after release")
		}
	}

	want := []string{
		"verify:" + thrAdminHash, "verify:" + thrViewerHash, "sleep:start", "sleep:end",
		"verify:" + thrAdminHash, "verify:" + thrViewerHash, "sleep:start", "sleep:end",
	}
	if ev := rec.snapshot(); strings.Join(ev, "|") != strings.Join(want, "|") {
		t.Errorf("event order = %v, want %v", ev, want)
	}
}

// WEB-118: empty password -> 400, no Verify call. Max+1 bytes -> 400, no Verify call.
// Sub-case: exactly PasswordMaxLength bytes is allowed through to Verify.
func TestWEB118_EmptyAndOversizePassword(t *testing.T) {
	now := testNow
	cases := []struct {
		name string
		pw   string
	}{
		{"empty", ""},
		{"max plus one byte", strings.Repeat("x", password.PasswordMaxLength+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &thrRecorder{}
			sl := &thrSleeper{}
			g := newLoginGate(rec.verify, sl.sleep, thrLogger(io.Discard))
			got := g.attempt(thrAdminHash, thrViewerHash, tc.pw, thrNext, now)
			if got.Status != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", got.Status)
			}
			if got.Message != "Enter the password." {
				t.Errorf("body = %q, want %q", got.Message, "Enter the password.")
			}
			if n := rec.count("verify:"); n != 0 {
				t.Errorf("Verify called %d times, want 0", n)
			}
		})
	}

	t.Run("exactly max bytes reaches Verify", func(t *testing.T) {
		rec := &thrRecorder{}
		g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))
		got := g.attempt(thrAdminHash, thrViewerHash, strings.Repeat("x", password.PasswordMaxLength), thrNext, now)
		if got.Status != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401 (a wrong password of max length is not a size error)", got.Status)
		}
		if rec.count("verify:") == 0 {
			t.Errorf("Verify never called for a password of exactly PasswordMaxLength bytes")
		}
	})
}

// WEB-119: admin_hash = "garbage" -> 401 (with the 1 s delay), log line outcome=hash_error at ERROR level, no panic.
func TestWEB119_HashError(t *testing.T) {
	now := testNow
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic on a malformed admin hash: %v", r)
		}
	}()
	sl := &thrSleeper{}
	logs := &thrSafeBuf{}
	g := newLoginGate(password.Verify, sl.sleep, thrLogger(logs))

	got := g.attempt("garbage", "", thrWrongPW, thrNext, now)
	if got.Status != http.StatusUnauthorized {
		t.Errorf("hash error status = %d, want 401", got.Status)
	}
	if got.Message != "Wrong password." {
		t.Errorf("hash error body = %q, want %q", got.Message, "Wrong password.")
	}
	if d := sl.durations(); len(d) != 1 {
		t.Errorf("hash error sleep calls = %v, want exactly one (17 s6.5 step 5)", d)
	}
	lines := thrLinesWith(logs.String(), "outcome=hash_error")
	if len(lines) == 0 {
		t.Fatalf("no log line with outcome=hash_error; log = %q", logs.String())
	}
	if !strings.Contains(lines[0], "level=ERROR") {
		t.Errorf("hash_error log line %q is not at ERROR level", lines[0])
	}
}

// WEB-120: POST /logout -> 303 /login; cookie cleared with Max-Age=0 and the same attributes as a login cookie.
func TestWEB120_Logout(t *testing.T) {
	rec := httptest.NewRecorder()
	logoutResponse(rec)

	if rec.Code != http.StatusSeeOther {
		t.Errorf("logout status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("logout Location = %q, want /login", loc)
	}
	hdr := rec.Header().Get("Set-Cookie")
	attrs := thrCookieAttrs(hdr)
	if attrs[""] != sessionCookieName+"=" {
		t.Errorf("Set-Cookie %q: want an empty %s value", hdr, sessionCookieName)
	}
	if v, ok := attrs["max-age"]; !ok || v != "0" {
		t.Errorf("Set-Cookie %q: Max-Age = %q (present %v), want 0", hdr, v, ok)
	}
	if v, ok := attrs["path"]; !ok || v != "/" {
		t.Errorf("Set-Cookie %q: Path = %q, want /", hdr, v)
	}
	for _, need := range []string{"secure", "httponly"} {
		if _, ok := attrs[need]; !ok {
			t.Errorf("Set-Cookie %q: missing %s", hdr, need)
		}
	}
	if v, ok := attrs["samesite"]; !ok || !strings.EqualFold(v, "lax") {
		t.Errorf("Set-Cookie %q: SameSite = %q, want Lax", hdr, v)
	}
}

// WEB-121: a password change ends sessions. A cookie issued under the old hashes must fail
// verification under the new ones. Green here (decodeSession, WEB-104). The GET /status -> 303 half is M5-C05/C08.
func TestWEB121_PasswordChangeEndsSessions(t *testing.T) {
	now := testNow
	adminCookie := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	viewerCookie := signed(testKey, cookiePayload(roleViewer, now.Unix(), 0, testFP))

	if _, ok := decodeSession(adminCookie, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("control: admin cookie must verify before the password change")
	}
	if _, ok := decodeSession(viewerCookie, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("control: viewer cookie must verify before the password change")
	}

	// Admin password changed: the new admin hash replaces the old one.
	if _, ok := decodeSession(adminCookie, testKey, "admin-hash-2", testViewerHash, now); ok {
		t.Errorf("admin cookie still valid after admin password change, want invalid")
	}
	if _, ok := decodeSession(viewerCookie, testKey, "admin-hash-2", testViewerHash, now); ok {
		t.Errorf("viewer cookie still valid after admin password change, want invalid")
	}
	// Viewer password changed.
	if _, ok := decodeSession(viewerCookie, testKey, testAdminHash, "viewer-hash-2", now); ok {
		t.Errorf("viewer cookie still valid after viewer password change, want invalid")
	}
}

// WEB-122: session_key rotation ends sessions. A cookie signed with the old key fails under the rotated key.
// Green here (decodeSession, WEB-103). The GET /status -> 303 half is M5-C05/C08.
func TestWEB122_SessionKeyRotationEndsSessions(t *testing.T) {
	now := testNow
	old := signed(testKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if _, ok := decodeSession(old, testKey, testAdminHash, testViewerHash, now); !ok {
		t.Fatalf("control: cookie must verify under the current key")
	}
	if _, ok := decodeSession(old, otherKey, testAdminHash, testViewerHash, now); ok {
		t.Errorf("old cookie accepted under the rotated session_key, want invalid")
	}
	rotated := signed(otherKey, cookiePayload(roleAdmin, now.Unix(), now.Unix(), testFP))
	if _, ok := decodeSession(rotated, otherKey, testAdminHash, testViewerHash, now); !ok {
		t.Errorf("control: cookie issued under the rotated key: invalid, want valid")
	}
}

// WEB-123: the login log has no secret. Neither the typed password, the stored password, nor a hash may
// appear in the log text. The wrong-login case also asserts that the outcome=fail line exists.
func TestWEB123_LoginLogHasNoSecret(t *testing.T) {
	now := testNow
	t.Run("wrong login", func(t *testing.T) {
		logs := &thrSafeBuf{}
		g := newLoginGate(thrFakeVerify, (&thrSleeper{}).sleep, thrLogger(logs))
		g.attempt(thrAdminHash, thrViewerHash, thrCanaryPW, thrNext, now)
		out := logs.String()
		if len(thrLinesWith(out, "outcome=fail")) == 0 {
			t.Fatalf("no outcome=fail log line for a wrong login; log = %q", out)
		}
		for _, secret := range []string{thrCanaryPW, thrAdminPW, thrViewerPW, "fake$"} {
			if strings.Contains(out, secret) {
				t.Errorf("log contains secret %q: %q", secret, out)
			}
		}
	})
	t.Run("correct login", func(t *testing.T) {
		logs := &thrSafeBuf{}
		g := newLoginGate(thrFakeVerify, (&thrSleeper{}).sleep, thrLogger(logs))
		g.attempt(thrAdminHash, thrViewerHash, thrAdminPW, thrNext, now)
		out := logs.String()
		for _, secret := range []string{thrAdminPW, "fake$"} {
			if strings.Contains(out, secret) {
				t.Errorf("log contains secret %q: %q", secret, out)
			}
		}
	})
}
