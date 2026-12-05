package web

// M5-C08 tests (red): the login and logout handlers, the login page, the stylesheet and the
// layout nav list (17 s6.3, s6.4, s6.5, s6.14, s6.15; M5 row C08).
//
// Numbering: WEB-701..WEB-706 are the M5 milestone IDs for C08. 17_web.md s13.7 uses the same
// numbers for the settings tests (C12). The collision is recorded in the handback, not
// resolved here. The login and logout logic itself is WEB-113..WEB-123 (throttle_test.go, C03).
//
// Test-only stub: the block at the end of this file declares the C08 entry points so the package
// compiles before h_login.go and the templates exist. Delete that block when they land.

import (
	"bytes"
	"context"
	"crypto/rand"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/password"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

const (
	loginAdminPW  = "correct horse battery"
	loginViewerPW = "viewer pass phrase"
	loginWrongPW  = "wrong password 123"
)

// loginHashCache holds the two PHC strings. Argon2 (m=64 MiB) runs twice per test binary; the
// salt comes from a fixed reader, so the strings are stable.
var loginHashCache struct {
	once          sync.Once
	admin, viewer string
	err           error
}

func loginPHCs(t *testing.T) (admin, viewer string) {
	t.Helper()
	loginHashCache.once.Do(func() {
		loginHashCache.admin, loginHashCache.err = password.Hash(loginAdminPW, bytes.NewReader(make([]byte, 64)))
		if loginHashCache.err != nil {
			return
		}
		loginHashCache.viewer, loginHashCache.err = password.Hash(loginViewerPW, bytes.NewReader(make([]byte, 64)))
	})
	if loginHashCache.err != nil {
		t.Fatalf("password.Hash: %v", loginHashCache.err)
	}
	return loginHashCache.admin, loginHashCache.viewer
}

// loginHarness is a server with the C08 routes, a counting verifier and a recording sleeper.
type loginHarness struct {
	e        *srvEnv
	sleeps   []time.Duration
	verifies int
	admin    string // admin PHC as stored in settings
	viewer   string // viewer PHC as stored in settings
}

// newLoginDeps builds the real SQLite environment, the session key and the logger (tempenv).
func newLoginDeps(t *testing.T) (*srvEnv, ServerDeps) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: srvNow})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	key, err := env.Secrets.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey: %v", err)
	}
	logger, logs := tlsLogger()
	e := &srvEnv{env: env, key: key, logs: logs, runner: &srvRunner{}}
	d := ServerDeps{
		Paths:   env.Paths,
		Store:   env.DB,
		Secrets: env.Secrets,
		Runner:  e.runner,
		Restart: func() error { return nil },
		Now:     func() time.Time { return srvNow },
		Log:     logger,
		Rand:    rand.Reader,
	}
	return e, d
}

// loginRoutes is the C08 part of the route table: the login page, the login POST, the logout POST
// and the stylesheet, built with the same constructors that routeTable uses in production.
func loginRoutes(d ServerDeps, g *loginGate) []route {
	return []route{
		{Pattern: "GET /login", Access: accessPublic, Handler: loginPageHandler(d)},
		{Pattern: "POST /login", Access: accessPublic, Handler: loginSubmitHandler(d, g, &failedLogins{})},
		{Pattern: "POST /logout", Access: accessViewer, Handler: logoutHandler(d)},
		{Pattern: "GET /static/app.css", Access: accessPublic, Handler: staticCSSHandler()},
	}
}

func newLoginHarness(t *testing.T) *loginHarness {
	t.Helper()
	e, d := newLoginDeps(t)
	h := &loginHarness{e: e}
	h.admin, h.viewer = loginPHCs(t)
	g := newLoginGate(func(phc, pw string) (bool, error) {
		h.verifies++
		return password.Verify(phc, pw)
	}, func(dur time.Duration) {
		h.sleeps = append(h.sleeps, dur)
	}, d.Log)
	srv, err := newServer(d, loginRoutes(d, g))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e.srv = srv
	seedUser(t, e.env.DB, "Admin", roleAdmin, h.admin)
	seedUser(t, e.env.DB, "User", roleViewer, h.viewer)
	return h
}

// newProductionLoginEnv builds the server with New, so the production route table (routes.go) is
// what answers. Only the admin hash is set.
func newProductionLoginEnv(t *testing.T) *srvEnv {
	t.Helper()
	e, d := newLoginDeps(t)
	srv, err := New(d)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	e.srv = srv
	admin, _ := loginPHCs(t)
	seedUser(t, e.env.DB, "Admin", roleAdmin, admin)
	return e
}

// req sends one request through the full middleware chain. target may carry a query string.
func (h *loginHarness) req(t *testing.T, method, target, body string, hdr map[string]string, c *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return loginDo(t, h.e, method, target, body, hdr, c)
}

func loginDo(t *testing.T, e *srvEnv, method, target, body string, hdr map[string]string, c *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "https://"+srvHost+target, strings.NewReader(body))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// postLogin sends POST /login with the name that goes with the password (User for loginViewerPW, else Admin),
// the password and the next field.
func (h *loginHarness) postLogin(t *testing.T, pw, next string) *httptest.ResponseRecorder {
	t.Helper()
	name := "Admin"
	if pw == loginViewerPW {
		name = "User"
	}
	form := url.Values{"name": {name}, "password": {pw}, "next": {next}}
	return h.req(t, http.MethodPost, "/login", form.Encode(), nil, nil)
}

// session builds a valid aam_s cookie of the role's user, issued at srvNow.
func (h *loginHarness) session(role string) *http.Cookie {
	name := "User"
	if role == roleAdmin {
		name = "Admin"
	}
	return userCookie(h.e.env.DB, h.e.key, name, srvNow)
}

// loginSetCookie returns the aam_s Set-Cookie line of rec, or "" when rec sets none.
func loginSetCookie(rec *httptest.ResponseRecorder) string {
	for _, raw := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(raw, sessionCookieName+"=") {
			return raw
		}
	}
	return ""
}

// parseSetCookie parses one Set-Cookie line the way a browser does. nil when it does not parse.
func parseSetCookie(raw string) *http.Cookie {
	cs := (&http.Response{Header: http.Header{"Set-Cookie": {raw}}}).Cookies()
	if len(cs) != 1 {
		return nil
	}
	return cs[0]
}

// checkCookieFlags asserts the flags of 17 s6.4 that every aam_s cookie carries.
func checkCookieFlags(t *testing.T, raw string) {
	t.Helper()
	low := strings.ToLower(raw)
	for _, want := range []string{"path=/", "secure", "httponly", "samesite=lax"} {
		if !strings.Contains(low, want) {
			t.Errorf("Set-Cookie %q: missing %q", raw, want)
		}
	}
}

// checkLoginCookieAttrs asserts a login cookie: the flags, and no Max-Age, Expires or Domain.
func checkLoginCookieAttrs(t *testing.T, raw string) {
	t.Helper()
	checkCookieFlags(t, raw)
	low := strings.ToLower(raw)
	for _, bad := range []string{"max-age", "expires", "domain="} {
		if strings.Contains(low, bad) {
			t.Errorf("Set-Cookie %q: must not carry %q", raw, bad)
		}
	}
}

// checkClearedCookie asserts a logout cookie: empty value, Max-Age=0 and the login flags.
func checkClearedCookie(t *testing.T, raw string) {
	t.Helper()
	if raw == "" {
		t.Fatal("no aam_s Set-Cookie: the cookie was not cleared")
	}
	checkCookieFlags(t, raw)
	if !strings.Contains(strings.ToLower(raw), "max-age=0") {
		t.Errorf("Set-Cookie %q: clearing cookie needs Max-Age=0", raw)
	}
	if c := parseSetCookie(raw); c == nil || c.Value != "" {
		t.Errorf("Set-Cookie %q: value must be empty", raw)
	}
}

var (
	reLoginForm      = regexp.MustCompile(`(?is)<form\b[^>]*>`)
	reLoginInput     = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	reLoginLink      = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reLoginScript    = regexp.MustCompile(`(?i)<script`)
	reLoginStyleEl   = regexp.MustCompile(`(?i)<style`)
	reLoginStyleAttr = regexp.MustCompile(`(?i)\sstyle\s*=`)
	reLoginHandler   = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	reLoginRefresh   = regexp.MustCompile(`(?i)http-equiv\s*=\s*"?refresh`)
)

// attrRe matches one attribute name="value" (case-insensitive, quoting and spacing as written).
func attrRe(name, value string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b` + name + `\s*=\s*"` + regexp.QuoteMeta(value) + `"`)
}

// tagWith reports whether one of the tags matches every pattern.
func tagWith(tags []string, res ...*regexp.Regexp) bool {
	for _, tag := range tags {
		ok := true
		for _, re := range res {
			if !re.MatchString(tag) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// checkNoActiveContent asserts the exact CSP of 17 s6.3 can hold: no script element, no style
// element or attribute, no inline event handler, no meta refresh.
func checkNoActiveContent(t *testing.T, body string) {
	t.Helper()
	if reLoginScript.MatchString(body) {
		t.Error("page has a <script> element")
	}
	if reLoginStyleEl.MatchString(body) {
		t.Error("page has a <style> element")
	}
	if reLoginStyleAttr.MatchString(body) {
		t.Error("page has an inline style attribute")
	}
	if reLoginHandler.MatchString(body) {
		t.Error("page has an inline on* handler")
	}
	if reLoginRefresh.MatchString(body) {
		t.Error("page has a meta refresh")
	}
}

// checkLoginPage asserts the password form of the login page (17 s6.5 GET): a POST form to /login,
// a password input, a hidden next equal to wantNext, and no active content.
func checkLoginPage(t *testing.T, body, wantNext string) {
	t.Helper()
	if !tagWith(reLoginForm.FindAllString(body, -1), attrRe("method", "post"), attrRe("action", "/login")) {
		t.Error("login page has no POST form to /login")
	}
	inputs := reLoginInput.FindAllString(body, -1)
	if !tagWith(inputs, attrRe("type", "text"), attrRe("name", "name")) {
		t.Error("login page has no text input named name")
	}
	if !tagWith(inputs, attrRe("type", "password"), attrRe("name", "password")) {
		t.Error("login page has no password input named password")
	}
	if !tagWith(inputs, attrRe("type", "hidden"), attrRe("name", "next"), attrRe("value", html.EscapeString(wantNext))) {
		t.Errorf("login page: hidden next is not %q", wantNext)
	}
	checkNoActiveContent(t, body)
}

// TestWEB701_GetLoginPage: GET /login is public and renders the password form (s6.5 GET, s7).
func TestWEB701_GetLoginPage(t *testing.T) {
	t.Run("form, headers, no active content", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login", "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
		}
		srvCheckHeaders(t, rec, "/login")
		body := rec.Body.String()
		checkLoginPage(t, body, "/status")
		if strings.Contains(body, "Type your name and password again to confirm this change.") {
			t.Error("reauth line shown without reauth=1")
		}
		if h.verifies != 0 || len(h.sleeps) != 0 {
			t.Errorf("GET /login verified (%d) or slept (%d)", h.verifies, len(h.sleeps))
		}
	})

	t.Run("safe next is kept in the hidden field", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login?next="+url.QueryEscape("/runs/5?x=1"), "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		checkLoginPage(t, rec.Body.String(), "/runs/5?x=1")
	})

	t.Run("unsafe next is replaced by /status", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login?next="+url.QueryEscape("//evil.example/x"), "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		body := rec.Body.String()
		checkLoginPage(t, body, "/status")
		if strings.Contains(body, "evil.example") {
			t.Error("login page echoes the refused next target")
		}
	})

	t.Run("next is escaped, never active", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login?next="+url.QueryEscape(`/a"><script>alert(1)</script>`), "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, `"><script>`) || strings.Contains(body, "<script>alert") {
			t.Error("next value reaches the page unescaped")
		}
		checkNoActiveContent(t, body)
	})

	t.Run("reauth=1 shows the confirm line", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login?reauth=1&next="+url.QueryEscape("/settings"), "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "Type your name and password again to confirm this change.") {
			t.Error("reauth=1: confirm line missing")
		}
		checkLoginPage(t, body, "/settings")
	})

	t.Run("production route table serves the page", func(t *testing.T) {
		e := newProductionLoginEnv(t)
		rec := loginDo(t, e, http.MethodGet, "/login", "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (501 means routes.go still has the placeholder)", rec.Code)
		}
		checkLoginPage(t, rec.Body.String(), "/status")
	})
}

// TestWEB702_PostLoginSuccess: a correct password gives 303 to the validated next, and a signed
// cookie for the role (s6.4 encode, s6.5 steps 3-6, s6.6).
func TestWEB702_PostLoginSuccess(t *testing.T) {
	t.Run("admin password, cookie and redirect", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.postLogin(t, loginAdminPW, "/runs/5?x=1")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/runs/5?x=1" {
			t.Errorf("Location = %q, want /runs/5?x=1", loc)
		}
		srvCheckHeaders(t, rec, "/login")
		raw := loginSetCookie(rec)
		if raw == "" {
			t.Fatal("no aam_s Set-Cookie after a correct password")
		}
		checkLoginCookieAttrs(t, raw)
		c := parseSetCookie(raw)
		if c == nil {
			t.Fatalf("Set-Cookie %q does not parse", raw)
		}
		claims, ok := decodeSession(c.Value, h.e.key, srvNow)
		if !ok {
			t.Fatal("issued cookie does not verify under the session key")
		}
		u, err := h.e.env.DB.UserByID(context.Background(), claims.UserID)
		if err != nil || u.Role != roleAdmin || u.Name != "Admin" || claims.Epoch != int64(u.Epoch) {
			t.Errorf("cookie user = %+v (%v), want the Admin at the current epoch", u, err)
		}
		if claims.Issued != srvNow.Unix() || claims.PwUnix != srvNow.Unix() {
			t.Errorf("issued/password = %d/%d, want both %d", claims.Issued, claims.PwUnix, srvNow.Unix())
		}
		if u.LastLoginAt == nil {
			t.Error("last login not recorded")
		}
		logs := h.e.logs.String()
		if !strings.Contains(logs, "msg=login") || !strings.Contains(logs, "outcome=ok") || !strings.Contains(logs, "role=admin") {
			t.Errorf("no login ok record for admin in logs")
		}
		if strings.Contains(logs, loginAdminPW) {
			t.Error("login log holds the password")
		}
	})

	t.Run("viewer password, viewer cookie", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.postLogin(t, loginViewerPW, "")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/status" {
			t.Errorf("Location = %q, want /status (empty next)", loc)
		}
		raw := loginSetCookie(rec)
		if raw == "" {
			t.Fatal("no aam_s Set-Cookie after a viewer password")
		}
		checkLoginCookieAttrs(t, raw)
		c := parseSetCookie(raw)
		if c == nil {
			t.Fatalf("Set-Cookie %q does not parse", raw)
		}
		claims, ok := decodeSession(c.Value, h.e.key, srvNow)
		if !ok {
			t.Fatal("issued cookie does not verify")
		}
		u, err := h.e.env.DB.UserByID(context.Background(), claims.UserID)
		if err != nil || u.Role != roleViewer || u.Name != "User" || claims.PwUnix != srvNow.Unix() {
			t.Errorf("cookie user = %+v (%v), want the User", u, err)
		}
	})

	t.Run("unsafe next falls back to /status", func(t *testing.T) {
		for _, next := range []string{
			"//evil.example/x",
			`/\evil.example`,
			"https://evil.example/",
			"/login",
			"/login?reauth=1",
			"/logout?x=1",
			"javascript:alert(1)",
			`/a\b`,
			"/a%0d",
		} {
			h := newLoginHarness(t)
			rec := h.postLogin(t, loginAdminPW, next)
			if rec.Code != http.StatusSeeOther {
				t.Errorf("next %q: status = %d, want 303", next, rec.Code)
				continue
			}
			if loc := rec.Header().Get("Location"); loc != "/status" {
				t.Errorf("next %q: Location = %q, want /status", next, loc)
			}
		}
	})
}

// TestWEB703_PostLoginFailure: a wrong, empty, oversize or unverifiable password never sets a
// cookie. Wrong passwords re-render the form with 401, empty or oversize with 400, and both
// failure kinds sleep LoginFailDelay under the mutex (s6.5 steps 1, 3-5).
func TestWEB703_PostLoginFailure(t *testing.T) {
	t.Run("wrong password: one verify, 401", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.postLogin(t, loginWrongPW, "/runs/5?x=1")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "Wrong name or password.") {
			t.Error(`body lacks "Wrong name or password."`)
		}
		checkLoginPage(t, body, "/runs/5?x=1")
		srvCheckHeaders(t, rec, "/login")
		if raw := loginSetCookie(rec); raw != "" {
			t.Errorf("failed login set a cookie: %q", raw)
		}
		if h.verifies != 1 {
			t.Errorf("verifies = %d, want 1 (the hash of the named user)", h.verifies)
		}
		if !slices.Equal(h.sleeps, []time.Duration{LoginFailDelay}) {
			t.Errorf("sleeps = %v, want exactly [%v]", h.sleeps, LoginFailDelay)
		}
		logs := h.e.logs.String()
		if !strings.Contains(logs, "outcome=fail") {
			t.Error("no outcome=fail record")
		}
		if strings.Contains(logs, loginWrongPW) {
			t.Error("login log holds the typed password")
		}
	})

	t.Run("unknown name: the same answer, one verify, nothing of the name kept", func(t *testing.T) {
		h := newLoginHarness(t)
		known := h.postLogin(t, loginWrongPW, "")
		h.verifies, h.sleeps = 0, nil
		form := url.Values{"name": {"Zebulon Canary"}, "password": {loginWrongPW}, "next": {""}}
		rec := h.req(t, http.MethodPost, "/login", form.Encode(), nil, nil)
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != known.Body.String() {
			t.Errorf("unknown name: status %d, or a page that differs from a wrong password", rec.Code)
		}
		if h.verifies != 1 || !slices.Equal(h.sleeps, []time.Duration{LoginFailDelay}) {
			t.Errorf("verifies = %d, sleeps = %v; want 1 and one delay", h.verifies, h.sleeps)
		}
		if strings.Contains(h.e.logs.String(), "Zebulon") {
			t.Error("the typed unknown name is in the log")
		}
		events, err := h.e.env.DB.ListAudit(context.Background(), store.AuditFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			if strings.Contains(ev.ActorName+ev.Target+ev.Detail, "Zebulon") {
				t.Errorf("the typed unknown name is in the audit log: %+v", ev)
			}
		}
	})

	t.Run("removed user: 401", func(t *testing.T) {
		h := newLoginHarness(t)
		u := seedUser(t, h.e.env.DB, "User", roleViewer, h.viewer)
		if err := h.e.env.DB.RemoveUser(context.Background(), u.ID, tstSetup); err != nil {
			t.Fatal(err)
		}
		rec := h.postLogin(t, loginViewerPW, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if loginSetCookie(rec) != "" {
			t.Error("a removed user logged in")
		}
	})

	t.Run("empty password: 400 before any verify or sleep", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.postLogin(t, "", "/runs/5")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "Type the name and the password.") {
			t.Error(`body lacks "Type the name and the password."`)
		}
		checkLoginPage(t, body, "/runs/5")
		if h.verifies != 0 || len(h.sleeps) != 0 {
			t.Errorf("verifies = %d, sleeps = %d; want 0, 0", h.verifies, len(h.sleeps))
		}
		if loginSetCookie(rec) != "" {
			t.Error("empty password set a cookie")
		}
	})

	t.Run("oversize password: 400 before any verify or sleep", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.postLogin(t, strings.Repeat("a", password.PasswordMaxLength+1), "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Type the name and the password.") {
			t.Error(`body lacks "Type the name and the password."`)
		}
		if h.verifies != 0 || len(h.sleeps) != 0 {
			t.Errorf("verifies = %d, sleeps = %d; want 0, 0", h.verifies, len(h.sleeps))
		}
	})

	t.Run("unverifiable hash: 401 with hash_error, no 500", func(t *testing.T) {
		h := newLoginHarness(t)
		seedUser(t, h.e.env.DB, "Admin", roleAdmin, "garbage")
		rec := h.postLogin(t, loginAdminPW, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (not 500)", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Wrong name or password.") {
			t.Error(`body lacks "Wrong name or password."`)
		}
		if !slices.Equal(h.sleeps, []time.Duration{LoginFailDelay}) {
			t.Errorf("sleeps = %v, want exactly [%v]", h.sleeps, LoginFailDelay)
		}
		logs := h.e.logs.String()
		if !strings.Contains(logs, "level=ERROR") || !strings.Contains(logs, "outcome=hash_error") {
			t.Error("no ERROR login record with outcome=hash_error")
		}
		if loginSetCookie(rec) != "" {
			t.Error("hash error set a cookie")
		}
	})
}

// TestWEB704_LoginCSRFAndMethod: CrossOriginProtection refuses cross-origin POSTs before the
// handler runs (s6.3 step 4); GET is not origin-checked; other methods on /login answer 405.
func TestWEB704_LoginCSRFAndMethod(t *testing.T) {
	t.Run("cross-origin POST refused before verification", func(t *testing.T) {
		h := newLoginHarness(t)
		form := url.Values{"name": {"Admin"}, "password": {loginAdminPW}, "next": {"/status"}}
		rec := h.req(t, http.MethodPost, "/login", form.Encode(),
			map[string]string{"Origin": "https://evil.example"}, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if h.verifies != 0 || len(h.sleeps) != 0 {
			t.Errorf("verifies = %d, sleeps = %d; want 0, 0", h.verifies, len(h.sleeps))
		}
		if loginSetCookie(rec) != "" {
			t.Error("refused cross-origin POST set a cookie")
		}
	})

	t.Run("cross-site fetch metadata refused", func(t *testing.T) {
		h := newLoginHarness(t)
		form := url.Values{"name": {"Admin"}, "password": {loginAdminPW}, "next": {"/status"}}
		rec := h.req(t, http.MethodPost, "/login", form.Encode(),
			map[string]string{"Sec-Fetch-Site": "cross-site"}, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if h.verifies != 0 {
			t.Errorf("verifies = %d, want 0", h.verifies)
		}
	})

	t.Run("same-origin POST accepted", func(t *testing.T) {
		h := newLoginHarness(t)
		form := url.Values{"name": {"Admin"}, "password": {loginAdminPW}, "next": {"/status"}}
		rec := h.req(t, http.MethodPost, "/login", form.Encode(),
			map[string]string{"Origin": "https://" + srvHost}, nil)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if h.verifies != 1 {
			t.Errorf("verifies = %d, want 1", h.verifies)
		}
	})

	t.Run("cross-origin GET is not refused", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login", "",
			map[string]string{"Origin": "https://evil.example"}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("PUT and DELETE on /login answer 405", func(t *testing.T) {
		h := newLoginHarness(t)
		for _, m := range []string{http.MethodPut, http.MethodDelete} {
			rec := h.req(t, m, "/login", "", nil, nil)
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s /login: status = %d, want 405", m, rec.Code)
			}
		}
	})
}

// TestWEB705_PostLogout: logout clears the cookie with the login flags and redirects to /login
// (s6.5 POST /logout). Without a valid session the role gate answers first.
func TestWEB705_PostLogout(t *testing.T) {
	t.Run("viewer session: 303 /login and cookie cleared", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodPost, "/logout", "", nil, h.session(roleViewer))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
		srvCheckHeaders(t, rec, "/logout")
		checkClearedCookie(t, loginSetCookie(rec))
		if h.verifies != 0 {
			t.Errorf("logout verified a password (%d)", h.verifies)
		}
	})

	t.Run("admin session: 303 /login and cookie cleared", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodPost, "/logout", "", nil, h.session(roleAdmin))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
		checkClearedCookie(t, loginSetCookie(rec))
	})

	t.Run("no session: role gate sends to login, nothing cleared", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodPost, "/logout", "", nil, nil)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/login?next=/status&why=notdone" {
			t.Errorf("Location = %q, want /login?next=/status&why=notdone", loc)
		}
		if loginSetCookie(rec) != "" {
			t.Error("no-session logout set a cookie")
		}
	})

	t.Run("broken cookie: invalid cookie is cleared", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodPost, "/logout", "", nil,
			&http.Cookie{Name: sessionCookieName, Value: "garbage"})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		checkClearedCookie(t, loginSetCookie(rec))
	})

	t.Run("cross-origin logout refused, session kept", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodPost, "/logout", "",
			map[string]string{"Origin": "https://evil.example"}, h.session(roleViewer))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if loginSetCookie(rec) != "" {
			t.Error("refused logout touched the cookie")
		}
	})
}

// TestWEB706_StaticCSSAndNav: the one stylesheet is public, cacheable and plain CSS; the login page
// links it; the layout nav lists the links each role may open (17 s6.3 step 2, s6.14, s6.15).
func TestWEB706_StaticCSSAndNav(t *testing.T) {
	t.Run("stylesheet: type, cache header, plain CSS", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/static/app.css", "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/css; charset=utf-8" {
			t.Errorf("Content-Type = %q, want text/css; charset=utf-8", ct)
		}
		srvCheckHeaders(t, rec, "/static/app.css")
		body := rec.Body.String()
		if !strings.Contains(body, "{") || !strings.Contains(body, "}") {
			t.Error("stylesheet body is empty or not CSS")
		}
		if strings.Contains(strings.ToLower(body), "<html") || strings.Contains(body, "<script") {
			t.Error("stylesheet body is markup, not CSS")
		}
	})

	t.Run("stylesheet served by the production route table", func(t *testing.T) {
		e := newProductionLoginEnv(t)
		rec := loginDo(t, e, http.MethodGet, "/static/app.css", "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (501 means routes.go still has the placeholder)", rec.Code)
		}
		srvCheckHeaders(t, rec, "/static/app.css")
	})

	t.Run("stylesheet served before setup; pages still gated", func(t *testing.T) {
		e, d := newLoginDeps(t) // no users: not set up
		srv, err := New(d)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		e.srv = srv
		h := &loginHarness{e: e}
		rec := h.req(t, http.MethodGet, "/static/app.css", "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("css before setup: status = %d, want 200 (gate exempt)", rec.Code)
		}
		page := h.req(t, http.MethodGet, "/login", "", nil, nil)
		if page.Code != http.StatusServiceUnavailable {
			t.Errorf("login before setup: status = %d, want 503 (not set up)", page.Code)
		}
	})

	t.Run("login page links the stylesheet", func(t *testing.T) {
		h := newLoginHarness(t)
		rec := h.req(t, http.MethodGet, "/login", "", nil, nil)
		links := reLoginLink.FindAllString(rec.Body.String(), -1)
		if !tagWith(links, attrRe("rel", "stylesheet"), attrRe("href", "/static/app.css")) {
			t.Error(`login page lacks <link rel="stylesheet" href="/static/app.css">`)
		}
	})

	t.Run("layout nav by role", func(t *testing.T) {
		viewerNav := []navItem{
			{"Dashboard", "/status"},
			{"Backup History", "/runs"},
			{"Problems", "/decisions"},
			{"Reports", "/reports"},
		}
		adminNav := []navItem{
			{"Dashboard", "/status"},
			{"Backup History", "/runs"},
			{"Problems", "/decisions"},
			{"Restore", "/restore"},
			{"Reports", "/reports"},
			{"Users", "/users"},
			{"Audit Trail", "/audit"},
			{"Settings", "/settings"},
		}
		cases := []struct {
			name string
			role string
			want []navItem
		}{
			{"anonymous shows no nav", "", nil},
			{"a User sees no Admin page", roleViewer, viewerNav},
			{"the Admin also sees Restore and Settings", roleAdmin, adminNav},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				if got := navFor(c.role); !slices.Equal(got, c.want) {
					t.Errorf("navFor(%q) = %v, want %v", c.role, got, c.want)
				}
			})
		}
	})
}
