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
	"aam/internal/store"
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
	if phc == password.DummyHash {
		return false, nil
	}
	if !strings.HasPrefix(phc, "fake$") {
		return false, password.ErrMalformed
	}
	return phc == thrHash(pw), nil
}

func thrUser(id int64, name, role, hash string) *store.User {
	return &store.User{ID: id, Name: name, Role: role, Hash: hash}
}

var (
	thrAdmin  = thrUser(1, "Admin", roleAdmin, thrAdminHash)
	thrViewer = thrUser(2, "Priya", roleViewer, thrViewerHash)
)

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

// WEB-113: the Admin's name and password -> 303 to the validated next.
func TestWEB113_LoginAdmin(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))

	got := g.attempt("", thrAdmin, thrAdminPW, thrNext, now)
	if got.Status != http.StatusSeeOther || got.Outcome != outcomeOK {
		t.Fatalf("admin login = %+v, want 303 ok", got)
	}
	if got.Location != thrNext {
		t.Errorf("admin login Location = %q, want %q", got.Location, thrNext)
	}
	if ev := rec.snapshot(); len(ev) != 1 || ev[0] != "verify:"+thrAdminHash {
		t.Errorf("verify events = %v, want only the Admin hash", ev)
	}

	t.Run("unsafe next becomes /status", func(t *testing.T) {
		got := g.attempt("", thrAdmin, thrAdminPW, "//evil", now)
		if got.Status != http.StatusSeeOther || got.Location != "/status" {
			t.Errorf("admin login with next //evil: status=%d Location=%q, want 303 /status", got.Status, got.Location)
		}
	})
}

// WEB-114: a User's name and password -> 303, one verification against that user's hash only. The password of
// another user does not open the name.
func TestWEB114_LoginViewer(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))

	if got := g.attempt("", thrViewer, thrViewerPW, thrNext, now); got.Status != http.StatusSeeOther {
		t.Fatalf("user login status = %d, want 303", got.Status)
	}
	if got := g.attempt("", thrViewer, thrAdminPW, thrNext, now); got.Status != http.StatusUnauthorized {
		t.Errorf("another user's password: status = %d, want 401", got.Status)
	}
	want := []string{"verify:" + thrViewerHash, "verify:" + thrViewerHash}
	if ev := rec.snapshot(); strings.Join(ev, "|") != strings.Join(want, "|") {
		t.Errorf("verify events = %v, want %v", ev, want)
	}
}

// WEB-115: a name that is not a user -> one verification against the dummy hash, one delay, the same message as a
// wrong password.
func TestWEB115_UnknownName(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	sl := &thrSleeper{}
	g := newLoginGate(rec.verify, sl.sleep, thrLogger(io.Discard))

	got := g.attempt("", nil, thrAdminPW, thrNext, now)
	known := g.attempt("", thrAdmin, thrWrongPW, thrNext, now)
	if got.Status != http.StatusUnauthorized || got.Message != "Wrong name or password." || got.Message != known.Message {
		t.Errorf("unknown name = %+v, known with a wrong password = %+v", got, known)
	}
	want := []string{"verify:" + password.DummyHash, "verify:" + thrAdminHash}
	if ev := rec.snapshot(); strings.Join(ev, "|") != strings.Join(want, "|") {
		t.Errorf("verify events = %v, want %v", ev, want)
	}
	if d := sl.durations(); len(d) != 2 || d[0] != d[1] {
		t.Errorf("delays = %v, want the same delay twice", d)
	}
}

// WEB-115b (P281): 10 wrong passwords from one address in 15 minutes refuse that address for 15 minutes with a
// plain message. Other addresses and the account itself stay open.
func TestWEB115b_AddressLimit(t *testing.T) {
	now := testNow
	rec := &thrRecorder{}
	g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))
	for i := range 10 {
		if got := g.attempt("10.0.0.1", thrAdmin, thrWrongPW, thrNext, now.Add(time.Duration(i)*time.Second)); got.Status != http.StatusUnauthorized {
			t.Fatalf("failure %d: status = %d, want 401", i+1, got.Status)
		}
	}
	blockedAt := now.Add(9 * time.Second)
	n := rec.count("verify:")
	got := g.attempt("10.0.0.1", thrAdmin, thrAdminPW, thrNext, blockedAt.Add(15*time.Minute-time.Second))
	if got.Status != http.StatusTooManyRequests || got.Message != msgBlockedIP || rec.count("verify:") != n {
		t.Errorf("11th attempt = %+v (verify calls %d -> %d), want 429 with no verification", got, n, rec.count("verify:"))
	}
	if got := g.attempt("10.0.0.2", thrAdmin, thrAdminPW, thrNext, blockedAt); got.Status != http.StatusSeeOther {
		t.Errorf("another address: status = %d, want 303 (no account lockout)", got.Status)
	}
	if got := g.attempt("10.0.0.1", thrAdmin, thrAdminPW, thrNext, blockedAt.Add(15*time.Minute)); got.Status != http.StatusSeeOther {
		t.Errorf("after 15 minutes: status = %d, want 303", got.Status)
	}

	// Nine failures, then the first ones leave the window: not blocked.
	for i := range 9 {
		g.attempt("10.0.0.3", thrAdmin, thrWrongPW, thrNext, now.Add(time.Duration(i)*time.Second))
	}
	g.attempt("10.0.0.3", thrAdmin, thrWrongPW, thrNext, now.Add(16*time.Minute))
	if got := g.attempt("10.0.0.3", thrAdmin, thrAdminPW, thrNext, now.Add(16*time.Minute)); got.Status != http.StatusSeeOther {
		t.Errorf("failures older than 15 minutes still count: status = %d", got.Status)
	}
}

// WEB-116: wrong password -> 401 after a sleep of at least LoginFailDelay (one sleep, 1 s), body "Wrong name or password.".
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
		got := g.attempt("", thrAdmin, thrWrongPW, thrNext, now)
		if got.Status != http.StatusUnauthorized {
			t.Errorf("wrong password status = %d, want 401", got.Status)
		}
		if got.Message != "Wrong name or password." {
			t.Errorf("wrong password body = %q, want %q", got.Message, "Wrong name or password.")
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
		got := g.attempt("", thrAdmin, thrAdminPW, thrNext, now)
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
		g.attempt("", thrAdmin, "", thrNext, now)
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

	go func() { done <- g.attempt("", thrAdmin, thrWrongPW, thrNext, now) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first wrong login never reached its sleep")
	}
	before := rec.count("verify:")

	go func() { done <- g.attempt("", thrAdmin, thrWrongPW+"-2", thrNext, now) }()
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
		"verify:" + thrAdminHash, "sleep:start", "sleep:end",
		"verify:" + thrAdminHash, "sleep:start", "sleep:end",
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
			got := g.attempt("", thrAdmin, tc.pw, thrNext, now)
			if got.Status != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", got.Status)
			}
			if got.Message != "Type the name and the password." {
				t.Errorf("body = %q, want %q", got.Message, "Type the name and the password.")
			}
			if n := rec.count("verify:"); n != 0 {
				t.Errorf("Verify called %d times, want 0", n)
			}
		})
	}

	t.Run("exactly max bytes reaches Verify", func(t *testing.T) {
		rec := &thrRecorder{}
		g := newLoginGate(rec.verify, (&thrSleeper{}).sleep, thrLogger(io.Discard))
		got := g.attempt("", thrAdmin, strings.Repeat("x", password.PasswordMaxLength), thrNext, now)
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

	got := g.attempt("", thrUser(1, "Admin", roleAdmin, "garbage"), thrWrongPW, thrNext, now)
	if got.Status != http.StatusUnauthorized {
		t.Errorf("hash error status = %d, want 401", got.Status)
	}
	if got.Message != "Wrong name or password." {
		t.Errorf("hash error body = %q, want %q", got.Message, "Wrong name or password.")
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

// WEB-122: session_key rotation ends sessions. A cookie signed with the old key fails under the rotated key.
// WEB-121 (a password change ends sessions) is with WEB-104 in auth_test.go since P281: the gate compares the
// epoch of the user row.
func TestWEB122_SessionKeyRotationEndsSessions(t *testing.T) {
	now := testNow
	old := signed(testKey, cookiePayload(7, 0, now.Unix(), now.Unix()))
	if _, ok := decodeSession(old, testKey, now); !ok {
		t.Fatalf("control: cookie must verify under the current key")
	}
	if _, ok := decodeSession(old, otherKey, now); ok {
		t.Errorf("old cookie accepted under the rotated session_key, want invalid")
	}
	rotated := signed(otherKey, cookiePayload(7, 0, now.Unix(), now.Unix()))
	if _, ok := decodeSession(rotated, otherKey, now); !ok {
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
		g.attempt("", thrAdmin, thrCanaryPW, thrNext, now)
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
		g.attempt("", thrAdmin, thrAdminPW, thrNext, now)
		out := logs.String()
		for _, secret := range []string{thrAdminPW, "fake$"} {
			if strings.Contains(out, secret) {
				t.Errorf("log contains secret %q: %q", secret, out)
			}
		}
	})
}
