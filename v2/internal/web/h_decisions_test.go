package web

// ---------------------------------------------------------------------------
// M5-C10 tests: decision handlers (17 s6.9, s6.9.1; s13.6 WEB-501..529).
// WEB-522 (extend_final on a retired FY, H18) is M6-C16 and lives in m6_deferred_test.go.
//
// Real SQLite, the real runner.ApplyDecision (07 s6.18) and the real notify.Notifier, so the FY
// incident closes and the "no RESOLVED row" check run on production code. Only the mail sender
// (hdSend) and the secrets read are faked. Every request goes through routeTable(d) with the
// production gate, so the admin-fresh and CSRF rules are the real ones.
//
// Design this file assumes (the report lists each one):
//   - GET /decisions and POST /decisions are served by routeTable (h_decisions.go).
//   - ServerDeps.Runner is the Enqueuer of server.go. The POST handler reaches runner.ApplyDecision
//     through the value in ServerDeps.Runner (a type assertion or a widened Enqueuer, the handler's
//     choice). hdRunner embeds *runner.Runner, so it satisfies both shapes, and its ApplyDecision
//     override is used by WEB-529 only.
//   - The POST form has the five fields of D-111: kind, target, fy, from_run_id, run_now.
//     from_run_id "" means 0.
//   - A retire_folder is P5 when fy_state is held (from_run_id must be 0), otherwise P4 when an open
//     G1 blocked incident exists for (target, fy) (from_run_id required). Otherwise the request goes
//     to runner.ApplyDecision with from 0 (WEB-519 expects 409 from there).
//
// Until h_decisions.go lands, every answer is the 501 placeholder and the tests fail on assertions.
// ---------------------------------------------------------------------------

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/target"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// ---- fixtures -------------------------------------------------------------

// hdPrev is the previous FY at srvNow (the FY the FY decisions act on).
const hdPrev = hstPrevFY

// hdUUID is a marker id the target reports (WEB-512, WEB-528).
const hdUUID = "6f1c2c1e-3b7a-4d7e-9f3a-2f9d1d0a5b11"

// hdFormHdr makes a same-origin form POST (17 s6.3 step 2, CrossOriginProtection).
var hdFormHdr = map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": "application/x-www-form-urlencoded"}

// hdSend is the mail sender of the real notifier. Nothing leaves the test; the notifier still
// writes its notification rows.
func hdSend(_ context.Context, _ mail.Settings, _ string, _ mail.Mail) mail.Result {
	return mail.Result{Outcome: mail.SENT}
}

// hdRunner is the value in ServerDeps.Runner: the production runner, with a switch that makes
// ApplyDecision answer a store conflict (WEB-529).
type hdRunner struct {
	*runner.Runner
	conflict bool
}

func (w *hdRunner) ApplyDecision(ctx context.Context, q runner.DecisionRequest) (runner.ApplyResult, error) {
	if w.conflict {
		return runner.ApplyResult{}, fmt.Errorf("create decision: %w", store.ErrConflict)
	}
	return w.Runner.ApplyDecision(ctx, q)
}

// hdE is the dashboard over a real temp environment at now, with the real runner and notifier.
type hdE struct {
	*srvEnv
	run *hdRunner
	now time.Time
}

// hdEnv builds the server with routeTable(d) at clock now. The install date is old (attOldInstall),
// both targets have a baseline (as hstEnv does), and the server is set up.
func hdEnv(t *testing.T, configTOML string, now time.Time, opts ...hdOpt) *hdE {
	t.Helper()
	e := hdEnvNoUsers(t, configTOML, now, opts...)
	seedUser(t, e.env.DB, "Admin", roleAdmin, srvAdminHash)
	seedUser(t, e.env.DB, "User", roleViewer, srvUserHash)
	return e
}

// hdEnvNoUsers is hdEnv without any dashboard user: the server is not set up.
// hdOpt changes the parts of a test server before it is built.
type hdOpt func(env *tempenv.Env, n *notify.Deps, r *runner.Deps, d *ServerDeps)

func hdEnvNoUsers(t *testing.T, configTOML string, now time.Time, opts ...hdOpt) *hdE {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: configTOML})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	key, err := env.Secrets.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey: %v", err)
	}
	logger, logs := tlsLogger()
	clock := func() time.Time { return now }
	cfg := func() *config.Config { return env.Config }
	nd := notify.Deps{
		DB:      env.DB,
		Config:  cfg,
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{}, nil },
		Send:    hdSend,
		Paths:   env.Paths,
		Now:     clock,
		Log:     logger,
	}
	rd := runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Targets:  map[string]target.Target{"cloud": nil, "nas": nil},
		Config:   cfg,
		Paths:    env.Paths,
		Now:      clock,
		Log:      logger,
	}
	var early ServerDeps
	for _, o := range opts {
		o(env, &nd, &rd, &early)
	}
	nt := notify.New(nd)
	rd.Notify = nt
	if rd.Report != nil {
		rd.Report = reportRunner(env.DB, cfg, nt, clock)
	}
	rn, err := runner.New(rd)
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	w := &hdRunner{Runner: rn}
	d := ServerDeps{
		Paths:   env.Paths,
		Store:   env.DB,
		Config:  cfg,
		Secrets: env.Secrets,
		Runner:  w,
		Jobs:    sched.Jobs,
		Restart: func() error { return nil },
		Now:     clock,
		Log:     logger,
		Rand:    rand.Reader,
	}
	for _, o := range opts {
		o(env, &notify.Deps{}, &runner.Deps{}, &d)
	}
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e := &hdE{srvEnv: &srvEnv{env: env, srv: srv, key: key, logs: logs}, run: w, now: now}
	attBaseline(t, env, "cloud", now)
	if env.Config.NAS != nil {
		attBaseline(t, env, "nas", now)
	}
	hstSetTime(t, env, store.KeyInstalledAt, attOldInstall)
	return e
}

// hdSess is the session of a request. The cookie is built at e.now, so freshness is measured at
// the test clock (srvEnv.cookie is fixed at srvNow).
type hdSess int

const (
	hdNone hdSess = iota
	hdViewer
	hdStale
	hdAdmin
	hdViewerStale
)

func hdCookie(e *hdE, s hdSess) *http.Cookie {
	switch s {
	case hdViewer:
		return userCookie(e.env.DB, e.key, "User", e.now)
	case hdStale:
		return userCookie(e.env.DB, e.key, "Admin", e.now.Add(-srvStaleBy))
	case hdAdmin:
		return userCookie(e.env.DB, e.key, "Admin", e.now)
	case hdViewerStale:
		return userCookie(e.env.DB, e.key, "User", e.now.Add(-srvStaleBy))
	}
	return nil
}

// hdConfirmed adds the token of the confirm page to a decision form of session s, as the page does.
func hdConfirmed(e *hdE, s hdSess, body string) string {
	v, err := url.ParseQuery(body)
	c := hdCookie(e, s)
	if err != nil || c == nil || v.Has("confirm_token") {
		return body
	}
	claims, ok := decodeSession(c.Value, e.key, e.now)
	if !ok {
		return body
	}
	f := decisionForm{Kind: v.Get("kind"), Target: v.Get("target"), FY: v.Get("fy")}
	f.FromRunID, _ = strconv.ParseInt(v.Get("from_run_id"), 10, 64)
	return body + "&confirm_token=" + confirmToken(e.key, claims.UserID, f)
}

func hdDo(t *testing.T, e *hdE, s hdSess, method, path string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	if method == http.MethodPost && path == "/decisions" {
		body = hdConfirmed(e, s, body)
	}
	req := httptest.NewRequest(method, "https://"+srvHost+path, strings.NewReader(body))
	if c := hdCookie(e, s); c != nil {
		req.AddCookie(c)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// hdPost is the admin form POST /decisions (or the session s given).
func hdPost(t *testing.T, e *hdE, s hdSess, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return hdDo(t, e, s, http.MethodPost, "/decisions", hdFormHdr, form.Encode())
}

// hdForm is the POST form of one decision button. Empty strings are sent as empty values.
func hdForm(kind, target, fy, from, runNow string) url.Values {
	return url.Values{"kind": {kind}, "target": {target}, "fy": {fy}, "from_run_id": {from}, "run_now": {runNow}}
}

func hdID(id int64) string { return strconv.FormatInt(id, 10) }

// hdWantDone checks a 303 to /status?done=<done> (17 s6.9 step 7).
func hdWantDone(t *testing.T, rec *httptest.ResponseRecorder, done string) {
	t.Helper()
	// W3: the redirect also names the destination and the FY folder (&target=..&fy=..).
	want := "/status?done=" + done
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusSeeOther || (loc != want && !strings.HasPrefix(loc, want+"&target=")) {
		t.Fatalf("answer = %d Location %q, want 303 %q; body starts %.200q",
			rec.Code, rec.Header().Get("Location"), want, rec.Body.String())
	}
}

func hdWantCode(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("POST /decisions = %d, want %d; body starts %.200q", rec.Code, want, rec.Body.String())
	}
}

// hdOpen lists the OPEN decisions of kind ("" = all kinds).
func hdOpen(t *testing.T, e *hdE, kind string) []store.Decision {
	t.Helper()
	all, err := e.env.DB.ListOpenDecisions(context.Background())
	if err != nil {
		t.Fatalf("ListOpenDecisions: %v", err)
	}
	var out []store.Decision
	for _, d := range all {
		if kind == "" || d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

func hdDecision(t *testing.T, e *hdE, id int64) store.Decision {
	t.Helper()
	d, err := e.env.DB.GetDecision(context.Background(), id)
	if err != nil {
		t.Fatalf("GetDecision(%d): %v", id, err)
	}
	return d
}

func hdJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad JSON %q: %v", s, err)
	}
	return m
}

// hdWantParams compares params_json of d with want (JSON object text), key by key.
func hdWantParams(t *testing.T, d store.Decision, want string) {
	t.Helper()
	if got := hdJSON(t, d.ParamsJSON); !reflect.DeepEqual(got, hdJSON(t, want)) {
		t.Errorf("params_json = %s, want %s", d.ParamsJSON, want)
	}
}

// hdRuns lists the backup rows of target with status.
func hdRuns(t *testing.T, e *hdE, target, status string) []store.Run {
	t.Helper()
	job, tg := "backup", target
	runs, err := e.env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Target: &tg, Limit: 1000})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	var out []store.Run
	for _, r := range runs {
		if r.Status == status {
			out = append(out, r)
		}
	}
	return out
}

func hdIncident(t *testing.T, e *hdE, class, kind, code, target, fyName, guardName string) store.Incident {
	t.Helper()
	inc := attInc(class, kind, code, target, fyName, guardName)
	attIncident(t, e.env, inc)
	return inc
}

// hdClosed reports whether the incident with key is closed (ClosedAt set) and its close note.
func hdClosed(t *testing.T, e *hdE, key string) (bool, string) {
	t.Helper()
	inc, err := e.env.DB.GetIncident(context.Background(), key)
	if err != nil {
		t.Fatalf("GetIncident(%s): %v", key, err)
	}
	if inc == nil {
		t.Fatalf("incident %s not found", key)
	}
	note := ""
	if inc.CloseNote != nil {
		note = *inc.CloseNote
	}
	return inc.ClosedAt != nil, note
}

// hdTargetRow seeds a BLOCKED backup row (reason target, no FY) whose TARGET verdict has code and
// metrics (a JSON object).
func hdTargetRow(t *testing.T, e *hdE, code, metrics string) int64 {
	t.Helper()
	detail := fmt.Sprintf(`{"verdicts":[{"guard":"TARGET","code":%q,"metrics":%s}]}`, code, metrics)
	return attAddRun(t, e.env, attRun{vwRun: vwRun{
		Status: "BLOCKED", Reason: "target", Fault: code, Started: e.now.Add(-time.Hour), Detail: detail,
	}})
}

// hdAdoptReady seeds the source of an adopt_target decision: a DST-10 target block and its open blocked
// TARGET incident (P2 of s6.7.3). It is the stand-in valid decision of the generic form and gate tests
// (allow_deletes, their old example, is gone: P43).
func hdAdoptReady(t *testing.T, e *hdE) int64 {
	t.Helper()
	id := hdTargetRow(t, e, faults.CodeDST09, "{}")
	hdIncident(t, e, "blocked", "ACTION", faults.CodeDST09, "cloud", "", "TARGET")
	return id
}

// hdG1Row seeds a BLOCKED g1 row (folder block, AAM-SRC-03) of fyName.
func hdG1Row(t *testing.T, e *hdE, fyName string) int64 {
	t.Helper()
	return attAddRun(t, e.env, attRun{vwRun: vwRun{
		Status: "BLOCKED", Reason: "g1", FY: fyName, Fault: faults.CodeSRC03, Started: e.now.Add(-time.Hour),
		Detail: `{"verdicts":[{"guard":"G1","code":"AAM-SRC-03","metrics":{}}]}`,
	}, Dest: 1234})
}

// hdHeld makes fyName of target held with a final deadline (YYYY-MM-DD).
func hdHeld(t *testing.T, e *hdE, target, fyName, deadline string) {
	t.Helper()
	attSet(t, e.env, store.KeyFYState(target, fyName), "held")
	attSet(t, e.env, store.KeyFinalDeadline(target, fyName), deadline)
}

// ---- WEB-501..529 --------------------------------------------------------

// WEB-501..508 (allow_deletes: cap, staleness, replace, run_now) were removed with P43.

// WEB-509: run_now=true on adopt_target, retire_folder and extend_final: 400 each (run_now belonged to
// allow_deletes, which is gone).
func TestWEB509_RunNowOnOtherKinds(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdTargetRow(t, e, faults.CodeDST10, "{}")
	hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
	cases := []struct {
		name string
		form url.Values
	}{
		{"adopt_target", hdForm("adopt_target", "cloud", "", hdID(r), "true")},
		{"retire_folder", hdForm("retire_folder", "cloud", hdPrev, "", "true")},
		{"extend_final", hdForm("extend_final", "cloud", hdPrev, "", "true")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := hdPost(t, e, hdAdmin, c.form)
			hdWantCode(t, rec, http.StatusBadRequest)
		})
	}
	if n := len(hdOpen(t, e, "adopt_target")); n != 0 {
		t.Errorf("%d OPEN adopt_target written, want none", n)
	}
	if got := hdStateOf(t, e, "cloud", hdPrev); got != "held" {
		t.Errorf("fy_state %s = %q after the refused requests, want held", hdPrev, got)
	}
}

// hdStateOf reads fy_state of target and fyName ("" when absent).
func hdStateOf(t *testing.T, e *hdE, target, fyName string) string {
	t.Helper()
	v, _ := hstSetting(t, e.env, store.KeyFYState(target, fyName))
	return v
}

// WEB-510: from_run_id is missing where the prompt needs it (adopt_target, P4), or it is non-zero where
// it must be 0 (P5 retire_folder, extend_final). 400 each. allow_deletes is now an unknown kind: 400.
func TestWEB510_MissingOrWrongFromRunID(t *testing.T) {
	t.Run("allow_deletes_removed", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		r := hdAdoptReady(t, e)
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("allow_deletes", "cloud", vwFY, hdID(r), "false")), http.StatusBadRequest)
		if n := len(hdOpen(t, e, "")); n != 0 {
			t.Errorf("%d OPEN decisions written, want none", n)
		}
	})
	t.Run("adopt_target_missing", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdTargetRow(t, e, faults.CodeDST10, "{}")
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", "", "", "false")), http.StatusBadRequest)
	})
	t.Run("retire_P4_missing", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdG1Row(t, e, hdPrev)
		hdIncident(t, e, "blocked", "ACTION", faults.CodeSRC03, "cloud", hdPrev, "G1")
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", hdPrev, "", "false")), http.StatusBadRequest)
	})
	t.Run("retire_P5_nonzero", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		g1 := hdG1Row(t, e, hdPrev)
		hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", hdPrev, hdID(g1), "false")), http.StatusBadRequest)
	})
	t.Run("extend_final_nonzero", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		g1 := hdG1Row(t, e, hdPrev)
		hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", hdPrev, hdID(g1), "false")), http.StatusBadRequest)
	})
}

// WEB-511: adopt write. A DST-10 row gives action write and no seen id.
func TestWEB511_AdoptWrite(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdTargetRow(t, e, faults.CodeDST10, "{}")
	rec := hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", "", hdID(r), "false"))
	hdWantDone(t, rec, "adopt_target")
	open := hdOpen(t, e, "adopt_target")
	if len(open) != 1 {
		t.Fatalf("OPEN adopt_target = %d, want 1", len(open))
	}
	hdWantParams(t, open[0], fmt.Sprintf(`{"action":"write","seen_marker_id":"","from_run_id":%d}`, r))
}

// WEB-512: adopt read. A DST-08 row carries the seen marker id in the TARGET verdict (17 s13.6 names
// metrics.seen_marker_id; see the report for the key the runner reads today).
func TestWEB512_AdoptRead(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdTargetRow(t, e, faults.CodeDST08, fmt.Sprintf(`{"seen_marker_id":%q}`, hdUUID))
	rec := hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", "", hdID(r), "false"))
	hdWantDone(t, rec, "adopt_target")
	open := hdOpen(t, e, "adopt_target")
	if len(open) != 1 {
		t.Fatalf("OPEN adopt_target = %d, want 1", len(open))
	}
	hdWantParams(t, open[0], fmt.Sprintf(`{"action":"read","seen_marker_id":%q,"from_run_id":%d}`, hdUUID, r))
}

// WEB-513: adopt read without a seen id in the DST-08 row. 409.
func TestWEB513_AdoptReadNoSeenID(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdTargetRow(t, e, faults.CodeDST08, "{}")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", "", hdID(r), "false")), http.StatusConflict)
	if n := len(hdOpen(t, e, "adopt_target")); n != 0 {
		t.Errorf("%d OPEN adopt_target written, want none", n)
	}
}

// WEB-514: adopt on a DST-07 block (the target is this server; there is no button). 422.
func TestWEB514_AdoptDST07(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdTargetRow(t, e, faults.CodeDST07, "{}")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", "", hdID(r), "false")), http.StatusUnprocessableEntity)
	if n := len(hdOpen(t, e, "adopt_target")); n != 0 {
		t.Errorf("%d OPEN adopt_target written, want none", n)
	}
}

// WEB-515: adopt_target with a non-empty fy. 400.
func TestWEB515_AdoptWithFY(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdTargetRow(t, e, faults.CodeDST10, "{}")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", vwFY, hdID(r), "false")), http.StatusBadRequest)
}

// WEB-516: retire_folder by G1 on the previous FY. RETIRED row (folder_retired), fy_state retired,
// the G1 blocked incident closed with note decision.
func TestWEB516_RetireG1PrevFY(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdG1Row(t, e, hdPrev)
	inc := hdIncident(t, e, "blocked", "ACTION", faults.CodeSRC03, "cloud", hdPrev, "G1")
	rec := hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", hdPrev, hdID(r), "false"))
	hdWantDone(t, rec, "retire_folder")
	retired := hdRuns(t, e, "cloud", "RETIRED")
	if len(retired) != 1 || retired[0].FY != hdPrev || derefStr(retired[0].StatusReason) != "folder_retired" {
		t.Errorf("RETIRED rows = %d, want one for %s with reason folder_retired", len(retired), hdPrev)
	}
	if got := hdStateOf(t, e, "cloud", hdPrev); got != "retired" {
		t.Errorf("fy_state = %q, want retired", got)
	}
	if closed, note := hdClosed(t, e, inc.Key); !closed || note != "decision" {
		t.Errorf("G1 incident closed = %v note %q, want closed with note decision", closed, note)
	}
}

// WEB-517: retire_folder on the current FY. 422.
func TestWEB517_RetireCurrentFY(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdG1Row(t, e, vwFY)
	hdIncident(t, e, "blocked", "ACTION", faults.CodeSRC03, "cloud", vwFY, "G1")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", vwFY, hdID(r), "false")), http.StatusUnprocessableEntity)
	if n := len(hdRuns(t, e, "cloud", "RETIRED")); n != 0 {
		t.Errorf("%d RETIRED rows written, want none", n)
	}
}

// WEB-518: accept and retire a held previous FY (from_run_id empty). The final and retired_changed
// incidents close, the RETIRED row says accepted, and no RESOLVED notification row is written.
func TestWEB518_AcceptAndRetireHeld(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
	final := hdIncident(t, e, "final", "ACTION", faults.CodeFY01, "cloud", hdPrev, "")
	changed := hdIncident(t, e, "retired_changed", "WARNING", "AAM-FY-02", "cloud", hdPrev, "") // an old incident (P13 removed the raise)
	rec := hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", hdPrev, "", "false"))
	hdWantDone(t, rec, "retire_folder")
	retired := hdRuns(t, e, "cloud", "RETIRED")
	if len(retired) != 1 || derefStr(retired[0].StatusReason) != "accepted" {
		t.Errorf("RETIRED rows = %d, want one with reason accepted", len(retired))
	}
	if got := hdStateOf(t, e, "cloud", hdPrev); got != "retired" {
		t.Errorf("fy_state = %q, want retired", got)
	}
	for _, inc := range []store.Incident{final, changed} {
		if closed, _ := hdClosed(t, e, inc.Key); !closed {
			t.Errorf("incident %s still open, want closed", inc.Key)
		}
	}
	notes, err := e.env.DB.ListNotifications(context.Background(), 1000)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	for _, n := range notes {
		if n.Kind == "RESOLVED" {
			t.Errorf("RESOLVED notification row %d written, want none", n.ID)
		}
	}
}

// WEB-519: accept and retire a FY that is not held and has no G1 block. 409.
func TestWEB519_AcceptNotHeld(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	attSet(t, e.env, store.KeyFYState("cloud", hdPrev), "active")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", hdPrev, "", "false")), http.StatusConflict)
	if n := len(hdRuns(t, e, "cloud", "RETIRED")); n != 0 {
		t.Errorf("%d RETIRED rows written, want none", n)
	}
}

// WEB-520: extend_final on a held FY whose deadline (2027-04-30) is before today (2027-05-03).
// New deadline 2027-05-10, state active, fy_active_since set.
func TestWEB520_ExtendHeldPastDeadline(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	now := vwIST(2027, time.May, 3, 10, 0, 0)
	e := hdEnv(t, cfg, now)
	hdHeld(t, e, "cloud", "FY26-27", "2027-04-30")
	rec := hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", "FY26-27", "", "false"))
	hdWantDone(t, rec, "extend_final")
	if got, _ := hstSetting(t, e.env, store.KeyFinalDeadline("cloud", "FY26-27")); got != "2027-05-10" {
		t.Errorf("final deadline = %q, want 2027-05-10", got)
	}
	if got := hdStateOf(t, e, "cloud", "FY26-27"); got != "active" {
		t.Errorf("fy_state = %q, want active", got)
	}
	if got, _ := hstSetting(t, e.env, store.KeyFYActiveSince("cloud", "FY26-27")); got == "" {
		t.Errorf("fy_active_since not set")
	}
}

// WEB-521: extend_final on a held FY whose deadline (2027-05-20) is after today (2027-05-03). 2027-05-27.
func TestWEB521_ExtendDeadlineInFuture(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	now := vwIST(2027, time.May, 3, 10, 0, 0)
	e := hdEnv(t, cfg, now)
	hdHeld(t, e, "cloud", "FY26-27", "2027-05-20")
	rec := hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", "FY26-27", "", "false"))
	hdWantDone(t, rec, "extend_final")
	if got, _ := hstSetting(t, e.env, store.KeyFinalDeadline("cloud", "FY26-27")); got != "2027-05-27" {
		t.Errorf("final deadline = %q, want 2027-05-27", got)
	}
}

// WEB-523: extend_final on an active previous FY with no incident (neither held nor retired_changed). 409.
// WEB-522 (H18, a retired FY) is M6-C16 and is in m6_deferred_test.go.
func TestWEB523_ExtendNeither(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	attSet(t, e.env, store.KeyFYState("cloud", hdPrev), "active")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", hdPrev, "", "false")), http.StatusConflict)
	if _, ok := hstSetting(t, e.env, store.KeyFinalDeadline("cloud", hdPrev)); ok {
		t.Errorf("final deadline written, want none")
	}
}

// WEB-524: clock_last says SKEWED. retire_folder and extend_final answer 409.
func TestWEB524_ClockSkewed(t *testing.T) {
	skewed := func(t *testing.T, e *hdE) {
		attSet(t, e.env, store.KeyClockLast, `{"result":"SKEWED","skew_s":900}`)
	}
	t.Run("retire_folder", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
		skewed(t, e)
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("retire_folder", "cloud", hdPrev, "", "false")), http.StatusConflict)
	})
	t.Run("extend_final", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
		skewed(t, e)
		hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", hdPrev, "", "false")), http.StatusConflict)
	})
}

// WEB-525: bad inputs, one at a time against an otherwise valid adopt_target. 400 each, nothing written.
func TestWEB525_BadInputs(t *testing.T) {
	cases := []struct {
		name string
		form func(r int64) url.Values
	}{
		{"kind_x", func(r int64) url.Values { return hdForm("x", "cloud", vwFY, hdID(r), "false") }},
		{"kind_allow_deletes", func(r int64) url.Values { return hdForm("allow_deletes", "cloud", "", hdID(r), "false") }},
		{"target_s3", func(r int64) url.Values { return hdForm("adopt_target", "s3", "", hdID(r), "false") }},
		{"fy_FY26-28", func(r int64) url.Values { return hdForm("adopt_target", "cloud", "FY26-28", hdID(r), "false") }},
		{"from_run_id_minus1", func(r int64) url.Values { return hdForm("adopt_target", "cloud", "", "-1", "false") }},
		{"from_run_id_abc", func(r int64) url.Values { return hdForm("adopt_target", "cloud", "", "abc", "false") }},
		{"run_now_yes", func(r int64) url.Values { return hdForm("adopt_target", "cloud", "", hdID(r), "yes") }},
		{"run_now_true", func(r int64) url.Values { return hdForm("adopt_target", "cloud", "", hdID(r), "true") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, _ := hstConfig(t, "fy", false)
			e := hdEnv(t, cfg, srvNow)
			r := hdAdoptReady(t, e)
			hdWantCode(t, hdPost(t, e, hdAdmin, c.form(r)), http.StatusBadRequest)
			if n := len(hdOpen(t, e, "")); n != 0 {
				t.Errorf("%d OPEN decisions written, want none", n)
			}
		})
	}
}

// WEB-526: whole_drive has no FY, so a fy value is 400.
func TestWEB526_WholeDriveWithFY(t *testing.T) {
	cfg, _ := hstConfig(t, "whole_drive", false)
	e := hdEnv(t, cfg, srvNow)
	hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", hdPrev, "", "false")), http.StatusBadRequest)
	if n := len(hdOpen(t, e, "")); n != 0 {
		t.Errorf("%d OPEN decisions written, want none", n)
	}
}

// WEB-527 (PrepareDecision of allow_deletes) was removed with P43.

// WEB-528 (unit): the Summary texts of s6.9.1, one per kind.
func TestWEB528_SummaryTexts(t *testing.T) {
	prep := func(t *testing.T, e *hdE, r DecisionRequest) string {
		t.Helper()
		d := Deps{Store: e.env.DB, Now: func() time.Time { return e.now }, Config: func() *config.Config { return e.env.Config }}
		got, err := PrepareDecision(context.Background(), d, r)
		if err != nil {
			t.Fatalf("PrepareDecision(%s): %v", r.Kind, err)
		}
		return got.Summary
	}
	t.Run("adopt_target_write", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdTargetRow(t, e, faults.CodeDST09, "{}")
		re := regexp.MustCompile(`^Use .+ \(the cloud storage test-bucket\) as the destination from now on\. The next backup copies your files there\. .+ Press the button only if you expect a new destination\.$`)
		if got := prep(t, e, DecisionRequest{Kind: runner.KindAdoptTarget, Target: "cloud", Actor: "web:admin"}); !re.MatchString(got) {
			t.Errorf("summary = %q, want the adopt write text of s6.9.1", got)
		}
	})
	t.Run("adopt_target_read", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdTargetRow(t, e, faults.CodeDST08, fmt.Sprintf(`{"seen_marker_id":%q}`, hdUUID))
		re := regexp.MustCompile(`^Use .+ as the destination from now on\. AAM Backup found an earlier backup there\. .+Press the button only if you expect this destination\.$`)
		if got := prep(t, e, DecisionRequest{Kind: runner.KindAdoptTarget, Target: "cloud", Actor: "web:admin"}); !re.MatchString(got) {
			t.Errorf("summary = %q, want the adopt read text of s6.9.1 with the seen id", got)
		}
	})
	t.Run("retire_folder", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		want := "Stop the backup of FY25-26 for the cloud. AAM Backup keeps the backup that exists."
		if got := prep(t, e, DecisionRequest{Kind: runner.KindRetireFolder, Target: "cloud", FY: hdPrev, Actor: "web:admin"}); got != want {
			t.Errorf("summary = %q, want %q", got, want)
		}
	})
	t.Run("extend_final", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hdEnv(t, cfg, srvNow)
		hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
		// Deadline is before today (2027-01-15), so the new deadline is today + 7 days.
		want := "Back up FY25-26 to the cloud until 22 Jan 2027."
		if got := prep(t, e, DecisionRequest{Kind: runner.KindExtendFinal, Target: "cloud", FY: hdPrev, Actor: "web:admin"}); got != want {
			t.Errorf("summary = %q, want %q", got, want)
		}
	})
}

// WEB-529: runner.ApplyDecision answers a store conflict. 409.
func TestWEB529_StoreConflict(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdAdoptReady(t, e)
	e.run.conflict = true
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm("adopt_target", "cloud", "", hdID(r), "false")), http.StatusConflict)
	if n := len(hdOpen(t, e, "adopt_target")); n != 0 {
		t.Errorf("%d OPEN adopt_target written, want none", n)
	}
}

// ---- GET /decisions and the gate (no WEB ID; the page and the POST rules of s6.9) ----

// TestDecisionsPageGET: GET /decisions for a viewer and an admin. The open P2 prompt with its button,
// the Admin-only note (and no button) for a User, the history of the last 30 days, and no refresh tag.
func TestDecisionsPageGET(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	hdAdoptReady(t, e)
	viewer := hdDo(t, e, hdViewer, http.MethodGet, "/status", nil, "")
	hstWantCode(t, viewer, "/status", http.StatusOK)
	hstWantContains(t, viewer.Body.String(), "Use This Destination", `action="/decisions/confirm"`)
	hstWantAbsent(t, viewer.Body.String(), "Allow cleanup", `action="/decisions"`, "Only an Admin can")
	admin := hdDo(t, e, hdAdmin, http.MethodGet, "/status", nil, "")
	hstWantCode(t, admin, "/status", http.StatusOK)
	hstWantContains(t, admin.Body.String(), "Use This Destination", `action="/decisions/confirm"`)
	hstWantAbsent(t, admin.Body.String(), "Only an Admin can", `action="/decisions"`)
}

// TestDecisionsGateRoles (P281): every person may decide, but only with a password login inside AdminFreshness
// and with the token of the confirm page. A stale session logs in again and comes back to the confirm page; no
// session goes to the login; a cross-origin POST is refused. Nothing is written by a refused request.
func TestDecisionsGateRoles(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	r := hdAdoptReady(t, e)
	form := hdForm("adopt_target", "cloud", "", hdID(r), "false").Encode()

	var rec *httptest.ResponseRecorder
	for _, s := range []hdSess{hdStale, hdViewerStale} {
		rec = hdDo(t, e, s, http.MethodPost, "/decisions", hdFormHdr, form)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("stale POST = %d, want 303 to log in again", rec.Code)
		}
		srvCheckReauth(t, rec.Header().Get("Location"), http.MethodPost, "/decisions")
		u, _ := url.Parse(rec.Header().Get("Location"))
		next, _ := url.Parse(u.Query().Get("next"))
		if next == nil || next.Path != "/decisions/confirm" || next.Query().Get("kind") != "adopt_target" ||
			next.Query().Get("target") != "cloud" || next.Query().Get("from_run_id") != hdID(r) || safeNext(next.String()) != next.String() {
			t.Errorf("reauth next = %q, want the confirm page of this decision", u.Query().Get("next"))
		}
	}

	for name, body := range map[string]string{
		"no token":                  form + "&confirm_token=",
		"wrong token":               form + "&confirm_token=abc",
		"token of another decision": form + "&confirm_token=" + confirmToken(e.key, hdUserID(t, e, "User"), decisionForm{Kind: "retire_folder", Target: "cloud"}),
		"token of another person":   form + "&confirm_token=" + confirmToken(e.key, hdUserID(t, e, "Admin"), decisionForm{Kind: "adopt_target", Target: "cloud", FromRunID: r}),
	} {
		rec = hdDo(t, e, hdViewer, http.MethodPost, "/decisions", hdFormHdr, body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Confirm the decision first") {
			t.Errorf("%s: answer %d, want 400 confirm first", name, rec.Code)
		}
	}

	rec = hdDo(t, e, hdNone, http.MethodPost, "/decisions", hdFormHdr, form)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
		t.Errorf("no-session POST = %d Location %q, want 303 to /login", rec.Code, rec.Header().Get("Location"))
	}

	cross := map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/x-www-form-urlencoded"}
	rec = hdDo(t, e, hdAdmin, http.MethodPost, "/decisions", cross, form)
	hdWantCode(t, rec, http.StatusForbidden)

	if n := len(hdOpen(t, e, "")); n != 0 {
		t.Errorf("%d OPEN decisions written by refused requests, want none", n)
	}
}

func hdUserID(t *testing.T, e *hdE, name string) int64 {
	t.Helper()
	u, err := e.env.DB.UserByNameKey(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// P281: the confirm page names the decision, posts it with a token, and warns strongly when the destination
// changed (AAM-DST-10). A User's approval is recorded with the User's name.
func TestDecisionConfirmPage(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	for _, dst10 := range []bool{false, true} {
		e := hdEnv(t, cfg, srvNow)
		var r int64
		if dst10 {
			// A User cannot reach this from a button (P283); the page still warns when it is asked for.
			r = hdTargetRow(t, e, faults.CodeDST10, "{}")
			hdIncident(t, e, "blocked", "ACTION", faults.CodeDST10, "cloud", "", "TARGET")
		} else {
			hdHeld(t, e, "cloud", hdPrev, "2026-12-31")
		}
		path := "/decisions/confirm?kind=extend_final&target=cloud&fy=" + hdPrev
		if dst10 {
			path = "/decisions/confirm?kind=adopt_target&target=cloud&fy=&from_run_id=" + hdID(r)
		}
		rec := hdDo(t, e, hdViewer, http.MethodGet, path, nil, "")
		hstWantCode(t, rec, path, http.StatusOK)
		body := rec.Body.String()
		wantHead, wantBtn := "Try The Final Backup Of "+hdPrev+" For 7 More Days?", ">Try For 7 More Days<"
		if dst10 {
			wantHead, wantBtn = "Use The Cloud As The Backup Destination?", ">Use This Destination<"
		}
		hstWantContains(t, body, "Confirm Decision", `method="post" action="/decisions"`, `name="confirm_token" value="`,
			"<h1>"+wantHead+"</h1>", wantBtn, "Cancel", "AAM Backup can ask for your password again before it saves this.")
		if strings.Contains(body, ">Approve<") {
			t.Error("the button must name the decision, not say Approve")
		}
		if got := strings.Contains(body, warnDST10); got != dst10 {
			t.Errorf("strong warning shown = %v, want %v", got, dst10)
		}
		if n := len(hdOpen(t, e, "")); n != 0 {
			t.Errorf("the confirm page wrote %d decisions", n)
		}
		if !dst10 {
			continue
		}
		rec = hdDo(t, e, hdViewer, http.MethodPost, "/decisions", hdFormHdr, hdForm("adopt_target", "cloud", "", hdID(r), "false").Encode())
		hdWantDone(t, rec, "adopt_target")
		hist, err := e.env.DB.ListDecisionsSince(context.Background(), time.Time{})
		if err != nil || len(hist) != 1 || hist[0].CreatedBy != "web:User" {
			t.Errorf("decisions = %+v %v, want one created by web:User", hist, err)
		}
		if got := p281Audit(t, e.env.DB, auditDecision); len(got) != 1 || got[0].ActorName != "User" || !strings.Contains(got[0].Detail, `"kind":"adopt_target"`) {
			t.Errorf("decision audit = %+v", got)
		}
	}
}
