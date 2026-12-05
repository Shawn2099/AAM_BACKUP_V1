package web

// ---------------------------------------------------------------------------
// M5-C05 tests: server, CrossOriginProtection, route table and gate
// (17 s3.2, s5.1, s5.2, s6.3, s6.15; s13.3 WEB-201..218 and WEB-220..230).
// WEB-219 (CSV report download, M6-C16) is in the route table of srvSpecRoutes since M6-C16 registered it.
// WEB-227 (refresh tags) needs the real page templates of M5-C08..C13 and is
// skipped with a DEFERRED reason.
//
// Handlers behind the gate are probes: each answers 200 with probeMarker, so a
// row passes its gate half when the probe is reached. Two handlers are real
// because they are the gate's own answers: GET /{$} redirects to /status and
// POST /logout calls logoutResponse (17 s6.5).
//
// The STUB block below is compile-only so this file builds before web/server.go
// exists. Every stub answer is wrong on purpose (every response is 501, the
// route table is empty), so the tests fail on assertions. When server.go lands:
// move the declarations there, rename ServerDeps to Deps once decision.go's
// Deps is renamed (see the report), and delete the STUB block.
// ---------------------------------------------------------------------------

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/testsupport/tempenv"
)

// ---- shared fixtures ------------------------------------------------------

var srvNow = time.Unix(1800000000, 0)

const (
	srvHost      = "aam.test"
	srvAdminHash = "fake$admin"
	probeMarker  = "AAM-PROBE-REACHED"
	srvCSP       = "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
	srvStaleBy   = AdminFreshness + time.Minute
)

// srvSpecRoutes is the route table of 17 s5 and s13.3, written from the spec. "GET /{$}" is the root
// page: a plain "GET /" would also catch unknown paths and break WEB-220.
func srvSpecRoutes() []route {
	return []route{
		{Pattern: "GET /health", Access: accessPublic},
		{Pattern: "GET /static/app.css", Access: accessPublic},
		{Pattern: "GET /static/favicon.svg", Access: accessPublic},
		{Pattern: "GET /{$}", Access: accessViewer},
		{Pattern: "GET /login", Access: accessPublic},
		{Pattern: "POST /login", Access: accessPublic},
		{Pattern: "POST /logout", Access: accessAccount},
		{Pattern: "GET /users", Access: accessAdminFresh},
		{Pattern: "POST /users/add", Access: accessAdminFresh},
		{Pattern: "GET /users/{id}/{action}", Access: accessAdminFresh},
		{Pattern: "POST /users/{id}/{action}", Access: accessAdminFresh},
		{Pattern: "GET /audit", Access: accessAdmin},
		{Pattern: "GET /report-email/{kind}", Access: accessViewer},
		{Pattern: "POST /report-email/{kind}", Access: accessViewer},
		{Pattern: "GET /account", Access: accessAccount},
		{Pattern: "POST /account/password", Access: accessAccount},
		{Pattern: "GET /status", Access: accessViewer},
		{Pattern: "GET /runs", Access: accessViewer},
		{Pattern: "GET /runs/{id}", Access: accessViewer},
		{Pattern: "GET /decisions", Access: accessViewer},
		{Pattern: "POST /decisions", Access: accessViewer},
		{Pattern: "GET /decisions/confirm", Access: accessViewer},
		{Pattern: "POST /trigger/{job}", Access: accessViewer},
		{Pattern: "GET /settings", Access: accessAdminFresh},
		{Pattern: "POST /settings", Access: accessAdminFresh},
		{Pattern: "POST /settings/secret", Access: accessAdminFresh},
		{Pattern: "POST /settings/restart", Access: accessAdminFresh},
		{Pattern: "GET /settings/restarting", Access: accessAdmin},     // R1 (fix-batch-203)
		{Pattern: "GET /settings/folder", Access: accessAdminFresh},    // U2
		{Pattern: "POST /settings/check", Access: accessAdminFresh},    // U2
		{Pattern: "POST /settings/testmail", Access: accessAdminFresh}, // U2
		{Pattern: "GET /restore", Access: accessAdmin},
		{Pattern: "GET /reports", Access: accessViewer},
		{Pattern: "GET /reports/{kind}/{file}", Access: accessViewer}, // M6-C16 (WEB-219)
	}
}

func srvPostRoutes() []route {
	var out []route
	for _, r := range srvSpecRoutes() {
		if strings.HasPrefix(r.Pattern, "POST ") {
			out = append(out, r)
		}
	}
	return out
}

// srvProbe answers 200 with probeMarker: reaching it means the gate let the request through.
func srvProbe(pattern string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, probeMarker+" "+pattern)
	})
}

// srvProbeRoutes is the spec table with probe handlers, except the two real answers described above.
func srvProbeRoutes() []route {
	rs := srvSpecRoutes()
	for i := range rs {
		switch rs[i].Pattern {
		case "GET /{$}":
			rs[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/status", http.StatusSeeOther)
			})
		case "POST /logout":
			rs[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				logoutResponse(w)
			})
		default:
			rs[i].Handler = srvProbe(rs[i].Pattern)
		}
	}
	return rs
}

// srvSetHandler replaces the handler of one pattern in a route table.
func srvSetHandler(routes []route, pattern string, h http.Handler) {
	for i := range routes {
		if routes[i].Pattern == pattern {
			routes[i].Handler = h
		}
	}
}

// srvConcrete turns a route pattern into one request line.
func srvConcrete(pattern string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	path = strings.NewReplacer("{$}", "", "{id}", "5", "{job}", "backup", "{action}", "rename",
		"{kind}", "weekly", "{file}", "2026-11-23.csv").Replace(path)
	return method, path
}

// srvSess is one session state of 17 s5.1 (the four columns of s13.3).
type srvSess int

const (
	srvSessNone srvSess = iota
	srvSessViewer
	srvSessStale
	srvSessFresh
)

var srvAllSess = []srvSess{srvSessNone, srvSessViewer, srvSessStale, srvSessFresh}

func (s srvSess) String() string {
	return [...]string{"none", "viewer", "admin-stale", "admin-fresh"}[s]
}

// srvRunner is a fake Enqueuer; calls counts Enqueue calls (WEB-211).
type srvRunner struct{ calls int }

func (r *srvRunner) Enqueue(_ context.Context, _ runner.ManualRequest) ([]runner.OccurrenceResult, error) {
	r.calls++
	return nil, nil
}

// srvEnv is a real temp environment (SQLite, secrets, paths) with a server over the given routes.
type srvEnv struct {
	env      *tempenv.Env
	srv      *Server
	key      []byte
	logs     *bytes.Buffer
	runner   *srvRunner
	restarts int
}

func newSrvEnv(t *testing.T, routes []route) *srvEnv {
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
		Restart: func() error {
			e.restarts++
			return nil
		},
		Now:  func() time.Time { return srvNow },
		Log:  logger,
		Rand: rand.Reader,
	}
	srv, err := newServer(d, routes)
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e.srv = srv
	return e
}

// ready adds the Admin and one User, so the server is set up (17 s5.2, P281).
func (e *srvEnv) ready(t *testing.T) *srvEnv {
	t.Helper()
	seedUser(t, e.env.DB, "Admin", roleAdmin, srvAdminHash)
	seedUser(t, e.env.DB, "User", roleViewer, srvUserHash)
	return e
}

func (e *srvEnv) setSetting(t *testing.T, key, value string) {
	t.Helper()
	if err := e.env.DB.SetSetting(context.Background(), key, value); err != nil {
		t.Fatalf("SetSetting(%s): %v", key, err)
	}
}

// cookie builds the aam_s cookie of a session state (17 s5.1, 17 s6.4). nil for none.
func (e *srvEnv) cookie(s srvSess) *http.Cookie {
	switch s {
	case srvSessViewer:
		return userCookie(e.env.DB, e.key, "User", srvNow)
	case srvSessStale:
		return userCookie(e.env.DB, e.key, "Admin", srvNow.Add(-srvStaleBy))
	case srvSessFresh:
		return userCookie(e.env.DB, e.key, "Admin", srvNow)
	}
	return nil
}

type srvReq struct {
	method, path string
	sess         srvSess
	hdr          map[string]string
	body         string
}

func (e *srvEnv) do(t *testing.T, r srvReq) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(r.method, "https://"+srvHost+r.path, strings.NewReader(r.body))
	if c := e.cookie(r.sess); c != nil {
		req.AddCookie(c)
	}
	for k, v := range r.hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// srvCell is the expected answer for one (route, session) pair.
type srvCell struct {
	reached bool   // gate passed: the probe answered 200 with probeMarker
	code    int    // expected status when not reached
	loc     string // exact Location when set
	reauth  bool   // Location is /login with reauth=1 (17 s5.1 admin-stale)
	body    string // substring when set
}

var (
	srvReached   = srvCell{reached: true}
	srvAllReach  = [4]srvCell{srvReached, srvReached, srvReached, srvReached}
	srvLoginPOST = srvRedirect("/login?next=/status&why=notdone")
	srvForbidden = srvCell{code: http.StatusForbidden, body: "An Admin is needed to open this page."}
	srvReauth    = srvCell{code: http.StatusSeeOther, reauth: true}
)

func srvRedirect(loc string) srvCell { return srvCell{code: http.StatusSeeOther, loc: loc} }

func srvLoginGET(path string) srvCell {
	return srvRedirect("/login?next=" + url.QueryEscape(path))
}

// srvCheckHeaders asserts the headers of 17 s6.3 step 2 on one response.
func srvCheckHeaders(t *testing.T, rec *httptest.ResponseRecorder, path string) {
	t.Helper()
	h := rec.Header()
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "same-origin",
		"Content-Security-Policy": srvCSP,
	}
	for k, v := range want {
		if got := h.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if got := h.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("Strict-Transport-Security = %q, must never be set", got)
	}
	cc := "no-store"
	if path == "/static/app.css" {
		cc = "max-age=3600"
	}
	if got := h.Get("Cache-Control"); got != cc {
		t.Errorf("Cache-Control = %q, want %q", got, cc)
	}
}

// srvCheckReauth asserts a 17 s5.1 reauth redirect: /login with reauth=1; GET keeps next = path.
func srvCheckReauth(t *testing.T, loc, method, path string) {
	t.Helper()
	u, err := url.Parse(loc)
	if err != nil || u.Path != "/login" || u.Query().Get("reauth") != "1" {
		t.Errorf("Location %q: want /login with reauth=1", loc)
		return
	}
	next := u.Query().Get("next")
	if method == http.MethodGet && next != path {
		t.Errorf("reauth next = %q, want %q", next, path)
	}
	if method != http.MethodGet && next == "" {
		t.Errorf("reauth redirect on POST carries no back page")
	}
}

// srvCheckCell asserts one response against its cell. Headers are checked on every response.
func srvCheckCell(t *testing.T, rec *httptest.ResponseRecorder, want srvCell, method, path string) {
	t.Helper()
	srvCheckHeaders(t, rec, path)
	body := rec.Body.String()
	if want.reached {
		if rec.Code != http.StatusOK || !strings.Contains(body, probeMarker) {
			t.Errorf("handler not reached: status %d, want 200 from the probe; body %q", rec.Code, body)
		}
		return
	}
	if strings.Contains(body, probeMarker) {
		t.Errorf("handler reached, the gate should have answered %d", want.code)
	}
	if rec.Code != want.code {
		t.Errorf("status = %d, want %d (body %q)", rec.Code, want.code, body)
	}
	if want.loc != "" {
		if got := rec.Header().Get("Location"); got != want.loc {
			t.Errorf("Location = %q, want %q", got, want.loc)
		}
	}
	if want.reauth {
		srvCheckReauth(t, rec.Header().Get("Location"), method, path)
	}
	// A refused action says that nothing changed; a refused page says that it did not open.
	if want == srvForbidden && method != http.MethodGet {
		want.body = "An Admin is needed to do this. AAM Backup did not change anything."
	}
	if want.body != "" && !strings.Contains(body, want.body) {
		t.Errorf("body does not contain %q: %q", want.body, body)
	}
}

// srvRow is one route row of the s13.3 matrix; cells are indexed none, viewer, admin-stale, admin-fresh.
type srvRow struct {
	pattern string
	cells   [4]srvCell
}

// srvRunRow runs one matrix row in its own environment, one subtest per session.
func srvRunRow(t *testing.T, row srvRow) *srvEnv {
	t.Helper()
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	method, path := srvConcrete(row.pattern)
	for _, s := range srvAllSess {
		t.Run(s.String(), func(t *testing.T) {
			rec := e.do(t, srvReq{method: method, path: path, sess: s})
			srvCheckCell(t, rec, row.cells[s], method, path)
		})
	}
	return e
}

// srvGateSweep asserts every spec route under every session: /health and the static files are reached,
// every other route answers code (and body, when set).
func srvGateSweep(t *testing.T, e *srvEnv, code int, body string) {
	t.Helper()
	for _, r := range srvSpecRoutes() {
		method, path := srvConcrete(r.Pattern)
		exempt := r.Pattern == "GET /health" || r.Pattern == "GET /static/app.css" ||
			r.Pattern == "GET /static/favicon.svg"
		for _, s := range srvAllSess {
			want := srvCell{code: code, body: body}
			if exempt {
				want = srvReached
			}
			t.Run(r.Pattern+" "+s.String(), func(t *testing.T) {
				rec := e.do(t, srvReq{method: method, path: path, sess: s})
				srvCheckCell(t, rec, want, method, path)
			})
		}
	}
}

// ---- WEB-201..218: route x role x freshness matrix (17 s13.3) -------------
// Cell rules: "reached" is the gate passing. Where s13.3 names the handler's own status for a
// fresh admin (303 /status?done=..., 200, 303 /login), that status belongs to the handler and is
// deferred to its chunk; the gate half (reached, not blocked) is checked here.

func TestWEB201_GetHealth(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /health", cells: srvAllReach})
}

func TestWEB202_GetStaticCSS(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /static/app.css", cells: srvAllReach})
}

func TestWEB202_GetFavicon(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /static/favicon.svg", cells: srvAllReach})
}

func TestWEB203_GetRoot(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /{$}", cells: [4]srvCell{
		srvLoginGET("/"), srvRedirect("/status"), srvRedirect("/status"), srvRedirect("/status"),
	}})
}

func TestWEB204_GetLogin(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /login", cells: srvAllReach})
}

func TestWEB205_PostLogout(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "POST /logout", cells: [4]srvCell{
		srvLoginPOST, srvRedirect("/login"), srvRedirect("/login"), srvRedirect("/login"),
	}})
}

func TestWEB206_GetStatus(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /status", cells: [4]srvCell{
		srvLoginGET("/status"), srvReached, srvReached, srvReached,
	}})
}

func TestWEB207_GetRuns(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /runs", cells: [4]srvCell{
		srvLoginGET("/runs"), srvReached, srvReached, srvReached,
	}})
}

func TestWEB208_GetRunDetail(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /runs/{id}", cells: [4]srvCell{
		srvLoginGET("/runs/5"), srvReached, srvReached, srvReached,
	}})
}

func TestWEB209_GetDecisions(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /decisions", cells: [4]srvCell{
		srvLoginGET("/decisions"), srvReached, srvReached, srvReached,
	}})
}

// WEB-210 fresh: the handler answers 303 /status?done=... (deferred to M5-C10); the gate reaches it.
func TestWEB210_PostDecisions(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "POST /decisions", cells: [4]srvCell{
		srvLoginPOST, srvReached, srvReached, srvReached, // the handler asks a stale session to log in again
	}})
}

// WEB-210b (P281): every person may open the confirm page of a decision.
func TestWEB210b_GetDecisionsConfirm(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /decisions/confirm", cells: [4]srvCell{
		srvLoginGET("/decisions/confirm"), srvReached, srvReached, srvReached,
	}})
}

// WEB-211 fresh: the handler answers 303 (deferred to M5-C11). Stale: no Enqueue call.
func TestWEB211_PostTriggerBackup(t *testing.T) {
	e := srvRunRow(t, srvRow{pattern: "POST /trigger/{job}", cells: [4]srvCell{
		srvLoginPOST, srvReached, srvReached, srvReached,
	}})
	if e.runner.calls != 0 {
		t.Errorf("Enqueue called %d times, want 0 (no run for a blocked request)", e.runner.calls)
	}
}

// WEB-212 fresh: the handler answers 200 (deferred to M5-C12); the gate reaches it.
func TestWEB212_GetSettings(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /settings", cells: [4]srvCell{
		srvLoginGET("/settings"), srvForbidden, srvReauth, srvReached,
	}})
}

// WEB-213 fresh: the handler answers 303 (deferred to M5-C12).
func TestWEB213_PostSettings(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "POST /settings", cells: [4]srvCell{
		srvLoginPOST, srvForbidden, srvReauth, srvReached,
	}})
}

// WEB-214 fresh: the handler answers 200 or 303 (deferred to M5-C12).
func TestWEB214_PostSettingsSecret(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "POST /settings/secret", cells: [4]srvCell{
		srvLoginPOST, srvForbidden, srvReauth, srvReached,
	}})
}

// WEB-215 (P281): the password change is on the own Account page, for every person.
func TestWEB215_PostAccountPassword(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "POST /account/password", cells: [4]srvCell{
		srvLoginPOST, srvReached, srvReached, srvReached,
	}})
}

func TestWEB215b_GetAccount(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /account", cells: [4]srvCell{
		srvLoginGET("/account"), srvReached, srvReached, srvReached,
	}})
}

// WEB-216 fresh: the handler answers 200 (deferred to M5-C13). Stale: Restart is not called.
func TestWEB216_PostSettingsRestart(t *testing.T) {
	e := srvRunRow(t, srvRow{pattern: "POST /settings/restart", cells: [4]srvCell{
		srvLoginPOST, srvForbidden, srvReauth, srvReached,
	}})
	if e.restarts != 0 {
		t.Errorf("Restart called %d times, want 0", e.restarts)
	}
}

// R1 (fix-batch-203): the restarting page is text only, so any session may read it; no session goes to the login.
func TestWEB216b_GetSettingsRestarting(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /settings/restarting", cells: [4]srvCell{
		srvLoginGET("/settings/restarting"), srvForbidden, srvReached, srvReached,
	}})
}

func TestWEB217_GetRestore(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /restore", cells: [4]srvCell{
		srvLoginGET("/restore"), srvForbidden, srvReached, srvReached,
	}})
}

func TestWEB218_GetReports(t *testing.T) {
	srvRunRow(t, srvRow{pattern: "GET /reports", cells: [4]srvCell{
		srvLoginGET("/reports"), srvReached, srvReached, srvReached,
	}})
}

// ---- WEB-220: unknown routes and wrong methods ----------------------------

func TestWEB220_UnknownPath404(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	for _, s := range srvAllSess {
		t.Run(s.String(), func(t *testing.T) {
			rec := e.do(t, srvReq{method: http.MethodGet, path: "/nope", sess: s})
			srvCheckCell(t, rec, srvCell{code: http.StatusNotFound, body: "Page Not Found"}, http.MethodGet, "/nope")
		})
	}
}

// 17 s6.3 step 6: a wrong method on a known path is the stdlib 405, with an Allow header.
func TestWEB220_WrongMethod405(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	cases := []struct{ method, path string }{
		{http.MethodGet, "/logout"},
		{http.MethodPost, "/health"},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			rec := e.do(t, srvReq{method: c.method, path: c.path})
			srvCheckCell(t, rec, srvCell{code: http.StatusMethodNotAllowed}, c.method, c.path)
			if rec.Header().Get("Allow") == "" {
				t.Errorf("405 without an Allow header")
			}
		})
	}
}

// ---- WEB-221..223: setup gate and broken state (17 s5.2) ------------------

func TestWEB221_NotSetUpEmptyHash(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes())
	e.setSetting(t, "admin_hash", "")
	srvGateSweep(t, e, http.StatusServiceUnavailable, "")
}

func TestWEB222_NotSetUpHashMissing(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes())
	if _, ok, err := e.env.DB.GetSetting(context.Background(), "admin_hash"); err != nil || ok {
		t.Fatalf("precondition: admin_hash row must be absent (ok=%v, err=%v)", ok, err)
	}
	srvGateSweep(t, e, http.StatusServiceUnavailable, "")
}

// session_key unreadable: AAM-SYS-14 on every route except /health and /static/app.css.
func TestWEB223_BrokenSessionKey(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	if err := os.WriteFile(e.env.Paths.Secrets(), []byte("not a secrets file"), 0o600); err != nil {
		t.Fatalf("corrupt secrets file: %v", err)
	}
	srvGateSweep(t, e, http.StatusInternalServerError, "AAM-SYS-14")
}

// Settings read fails (database closed): "AAM cannot read the backup database" on the same routes.
func TestWEB223_BrokenSettingsDB(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	if err := e.env.DB.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	srvGateSweep(t, e, http.StatusInternalServerError, "AAM Backup cannot read the backup database")
}

// ---- WEB-224/225: CrossOriginProtection (17 s6.3 step 4) ------------------

func TestWEB224_CrossOriginPostRejected(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	variants := []struct {
		name string
		hdr  map[string]string
	}{
		{"sec-fetch-site-cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{"origin-evil", map[string]string{"Origin": "https://evil.example"}},
	}
	for _, r := range srvPostRoutes() {
		method, path := srvConcrete(r.Pattern)
		for _, v := range variants {
			t.Run(r.Pattern+" "+v.name, func(t *testing.T) {
				rec := e.do(t, srvReq{method: method, path: path, sess: srvSessFresh, hdr: v.hdr})
				srvCheckCell(t, rec, srvCell{code: http.StatusForbidden}, method, path)
				if got := rec.Header().Get("Set-Cookie"); got != "" {
					t.Errorf("Set-Cookie %q on a rejected request", got)
				}
			})
		}
	}
}

func TestWEB225_SameOriginPostPasses(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	variants := []struct {
		name string
		hdr  map[string]string
	}{
		{"sec-fetch-site-same-origin", map[string]string{"Sec-Fetch-Site": "same-origin"}},
		{"origin-same-host", map[string]string{"Origin": "https://" + srvHost}},
	}
	for _, r := range srvPostRoutes() {
		method, path := srvConcrete(r.Pattern)
		want := srvReached
		if r.Pattern == "POST /logout" {
			want = srvRedirect("/login") // the real logout answer, not a probe
		}
		for _, v := range variants {
			t.Run(r.Pattern+" "+v.name, func(t *testing.T) {
				rec := e.do(t, srvReq{method: method, path: path, sess: srvSessFresh, hdr: v.hdr})
				srvCheckCell(t, rec, want, method, path)
			})
		}
	}
}

// ---- WEB-226: headers (17 s6.3 step 2) ------------------------------------

func TestWEB226_SecurityHeaders(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	for _, r := range srvSpecRoutes() {
		method, path := srvConcrete(r.Pattern)
		for _, s := range srvAllSess {
			t.Run(r.Pattern+" "+s.String(), func(t *testing.T) {
				rec := e.do(t, srvReq{method: method, path: path, sess: s})
				srvCheckHeaders(t, rec, path)
			})
		}
	}
}

// ---- WEB-227: refresh tags -------------------------------------------------

// DEFERRED: refresh tags live in the status, run, decisions, login, settings, restore, reports,
// notsetup and message templates of M5-C08..C13. Nothing here can check them yet.
func TestWEB227_RefreshTags(t *testing.T) {
	t.Skip("DEFERRED to M5-C08/C09/C10/C13: needs the real page templates")
}

// ---- WEB-228: body limit (17 s6.3 step 3) ---------------------------------

func TestWEB228_BodyLimit(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	over := strings.Repeat("a", HTTPMaxBodyBytes+1)
	atLimit := strings.Repeat("a", HTTPMaxBodyBytes)
	t.Run("POST /login over the limit is 413", func(t *testing.T) {
		rec := e.do(t, srvReq{method: http.MethodPost, path: "/login", body: over})
		srvCheckCell(t, rec, srvCell{code: http.StatusRequestEntityTooLarge}, http.MethodPost, "/login")
	})
	t.Run("POST /settings admin-fresh over the limit is 413", func(t *testing.T) {
		rec := e.do(t, srvReq{method: http.MethodPost, path: "/settings", sess: srvSessFresh, body: over})
		srvCheckCell(t, rec, srvCell{code: http.StatusRequestEntityTooLarge}, http.MethodPost, "/settings")
	})
	t.Run("POST /login exactly at the limit reaches the handler", func(t *testing.T) {
		rec := e.do(t, srvReq{method: http.MethodPost, path: "/login", body: atLimit})
		srvCheckCell(t, rec, srvReached, http.MethodPost, "/login")
	})
}

// ---- WEB-229: handler panic (17 s6.3 step 1) ------------------------------

func srvPanicker(v any) http.Handler {
	return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(v)
	})
}

func TestWEB229_HandlerPanic(t *testing.T) {
	routes := srvProbeRoutes()
	srvSetHandler(routes, "GET /status", srvPanicker("boom"))
	e := newSrvEnv(t, routes).ready(t)
	rec := e.do(t, srvReq{method: http.MethodGet, path: "/status", sess: srvSessViewer})
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "AAM Backup had an unexpected error (AAM-SYS-13)") {
		t.Errorf("body lacks the AAM-SYS-13 page: %q", rec.Body.String())
	}
	logs := e.logs.String()
	for _, want := range []string{"panic", "method=GET", "path=/status"} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q", want)
		}
	}
	next := e.do(t, srvReq{method: http.MethodGet, path: "/health"})
	srvCheckCell(t, next, srvReached, http.MethodGet, "/health")
}

// http.ErrAbortHandler is re-panicked, not turned into a 500 page.
func TestWEB229_AbortHandlerRepanics(t *testing.T) {
	routes := srvProbeRoutes()
	srvSetHandler(routes, "GET /runs", srvPanicker(http.ErrAbortHandler))
	e := newSrvEnv(t, routes).ready(t)
	var got any
	func() {
		defer func() { got = recover() }()
		e.do(t, srvReq{method: http.MethodGet, path: "/runs", sess: srvSessViewer})
	}()
	if got != http.ErrAbortHandler {
		t.Errorf("recovered %v, want http.ErrAbortHandler re-panicked", got)
	}
}

// A panic after the header is written cannot become a 500 page; the 200 already sent stays.
func TestWEB229_PanicAfterHeaderWritten(t *testing.T) {
	routes := srvProbeRoutes()
	srvSetHandler(routes, "GET /restore", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "partial")
		panic("late")
	}))
	e := newSrvEnv(t, routes).ready(t)
	rec := e.do(t, srvReq{method: http.MethodGet, path: "/restore", sess: srvSessFresh})
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want the 200 already written", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "AAM-SYS-13") {
		t.Errorf("error page appended after a header was written")
	}
}

// ---- WEB-230: plain HTTP to the TLS port (17 s6.3, loopback) ---------------

func srvTestCert(t *testing.T) tls.Certificate {
	t.Helper()
	certPEM, keyPEM := tlsValidPair(t)
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("X509KeyPair: %v", err)
	}
	return cert
}

// The listener is httptest's own loopback listener; the server runs through httpServer, which is
// what Serve uses after it has bound dashboard.listen.
func TestWEB230_PlainHTTPToTLSPort(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	ln := httptest.NewUnstartedServer(http.NotFoundHandler()).Listener
	t.Cleanup(func() { _ = ln.Close() })
	srv := e.srv.httpServer(srvTestCert(t))
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	addr := ln.Addr().String()

	plain := &http.Client{Timeout: 5 * time.Second}
	resp, err := plain.Get("http://" + addr + "/health")
	if err != nil {
		t.Fatalf("plain GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("plain HTTP to the TLS port: status %d, want the stdlib 400", resp.StatusCode)
	}

	// The self-signed test certificate has no 127.0.0.1 SAN, so chain checks are skipped.
	tlsClient := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	resp2, err := tlsClient.Get("https://" + addr + "/health")
	if err != nil {
		t.Fatalf("HTTPS GET after the plain request: %v", err)
	}
	body, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || !strings.Contains(string(body), probeMarker) {
		t.Errorf("server stopped serving: status %d, body %q", resp2.StatusCode, body)
	}
}

// 17 s6.3 "Server settings".
func TestWEB230_ServerSettings(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	srv := e.srv.httpServer(srvTestCert(t))
	if srv.ReadHeaderTimeout != 10*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 10s", srv.ReadHeaderTimeout)
	}
	if srv.WriteTimeout != 60*time.Second {
		t.Errorf("WriteTimeout = %v, want 60s", srv.WriteTimeout)
	}
	if srv.IdleTimeout != 120*time.Second {
		t.Errorf("IdleTimeout = %v, want 120s (2 x WriteTimeout)", srv.IdleTimeout)
	}
	if srv.TLSConfig == nil {
		t.Fatalf("TLSConfig is nil")
	}
	if srv.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("TLS MinVersion = %x, want TLS 1.2", srv.TLSConfig.MinVersion)
	}
	if srv.ErrorLog == nil {
		t.Errorf("ErrorLog is nil, want the slog bridge at WARN")
	}
}

// ---- route table (sub-case of s5/s6.3 step 6-7, not an ID row) ------------

func TestRouteTableMatchesSpec(t *testing.T) {
	want := srvSpecRoutes()
	got := routeTable(ServerDeps{})
	if len(got) != len(want) {
		t.Fatalf("route count = %d, want %d", len(got), len(want))
	}
	byPattern := make(map[string]access, len(got))
	for _, r := range got {
		byPattern[r.Pattern] = r.Access
	}
	for _, r := range want {
		acc, ok := byPattern[r.Pattern]
		if !ok {
			t.Errorf("route %q missing", r.Pattern)
			continue
		}
		if acc != r.Access {
			t.Errorf("route %q access = %d, want %d", r.Pattern, acc, r.Access)
		}
	}
}
