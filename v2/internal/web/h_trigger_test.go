package web

// ---------------------------------------------------------------------------
// M5-C11 tests: run-now handler POST /trigger/{job} (17 s6.10; s13.7 WEB-601..604).
// WEB-605 (weekly_audit on nas) is M6-C16 and lives in m6_deferred_test.go.
//
// IDs follow M5.md row C11. Spec 17 s13.7 uses the same numbers, so there is no renumbering here
// (D-102 does not apply to this range).
//
// Real SQLite (tempenv), the real runner.Runner (07) and the real notifier. The only fake is the
// Enqueuer of ServerDeps.Runner: htRunner wraps the production runner, records every Enqueue call
// and the OccurrenceResult lists the real runner returned, and can answer an error instead (for the
// 409 and 500 rows). Every request goes through routeTable(d) with the production gate, so the
// admin-fresh and CSRF rules are the real ones.
//
// Design this file assumes (the report lists each one):
//   - The handler calls ServerDeps.Runner.Enqueue exactly once for a valid request, with
//     runner.ManualRequest{Job: job, Target: target, Actor: "web:admin"}. The manual trigger is
//     implied by the call (ManualRequest has no trigger field).
//   - The handler checks, in this order: job is "backup" or "weekly_audit" (else 404), then the
//     form field "target" is an enabled target with a job-table row for the job (else 400). Only
//     after both does it call Enqueue. A bad target must never reach Enqueue, even though the
//     runner's own Targets map in these tests holds "nas" with NAS off.
//   - ErrBusy (errors.Is) -> 409 message page with the text of 17 s6.10 step 4 and the naming-contract
//     labels: job "backup" = "Backup", target "cloud" = "Cloud Backup" (03 s7.0).
//   - Any other Enqueue error -> 500 (D-121 uses the same rule).
//   - Success -> 303 Location "/status?done=run_now" (weekly_audit: "done=verify_now") (hdWantDone). The log line "enqueue" at INFO has
//     job, target and actor (17 s9).
//   - The runner's manual row carries the actor in detail_json ("actor": "web:admin"); the store has
//     no actor column.
//   - One manual Enqueue in fy mode writes one QUEUED row per pass (D-124): the rows of the call are
//     exactly the RowIDs of the results. In whole_drive mode there is no FY, so the rows and passes
//     have FY "" (D-119).
//
// Until h_trigger.go lands, every answer is the 501 placeholder and the tests fail on assertions.
// ---------------------------------------------------------------------------

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// htRunner is the value in ServerDeps.Runner: the production runner with three additions. Every
// Enqueue call is recorded; results keeps the OccurrenceResult list of each call that succeeded;
// fail, when set, is returned instead of calling the runner.
type htRunner struct {
	*runner.Runner
	calls   []runner.ManualRequest
	results [][]runner.OccurrenceResult
	fail    error
}

func (w *htRunner) Enqueue(ctx context.Context, m runner.ManualRequest) ([]runner.OccurrenceResult, error) {
	w.calls = append(w.calls, m)
	if w.fail != nil {
		return nil, w.fail
	}
	res, err := w.Runner.Enqueue(ctx, m)
	if err == nil {
		w.results = append(w.results, res)
	}
	return res, err
}

// htE is the server over a real temp environment (see hdEnv). It embeds the decisions fixture so the
// hd helpers (hdDo, hdCookie, hdWantDone, hdJSON) and the srv helpers (srvCheckCell) apply.
type htE struct {
	*hdE
	rn *htRunner
}

// htEnv builds the server with routeTable(d) at clock now, with the real runner and notifier, the
// same way as hdEnv. Both targets have a baseline and the install date is old, so a run is not a
// first upload.
func htEnv(t *testing.T, configTOML string, now time.Time) *htE {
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
	nt := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  cfg,
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{}, nil },
		Send:    hdSend,
		Paths:   env.Paths,
		Now:     clock,
		Log:     logger,
	})
	rn, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Targets:  map[string]target.Target{"cloud": nil, "nas": nil},
		Notify:   nt,
		Config:   cfg,
		Paths:    env.Paths,
		Now:      clock,
		Log:      logger,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	w := &htRunner{Runner: rn}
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
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e := &hdE{srvEnv: &srvEnv{env: env, srv: srv, key: key, logs: logs}, now: now}
	e.ready(t)
	attBaseline(t, env, "cloud", now)
	if env.Config.NAS != nil {
		attBaseline(t, env, "nas", now)
	}
	hstSetTime(t, env, store.KeyInstalledAt, attOldInstall)
	return &htE{hdE: e, rn: w}
}

// htPost is the admin (or the session s given) form POST to path, same-origin.
func htPost(t *testing.T, e *htE, s hdSess, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return hdDo(t, e.hdE, s, http.MethodPost, path, hdFormHdr, form.Encode())
}

// htRuns lists the rows of job for target, any status.
func htRuns(t *testing.T, e *htE, job, target string) []store.Run {
	t.Helper()
	j, tg := job, target
	runs, err := e.env.DB.ListRuns(context.Background(), store.RunFilter{Job: &j, Target: &tg, Limit: 1000})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	return runs
}

// htActor is the actor of a manual row, read from detail_json ("" when none).
func htActor(t *testing.T, r store.Run) string {
	t.Helper()
	if r.DetailJSON == "" {
		return ""
	}
	s, _ := hdJSON(t, r.DetailJSON)["actor"].(string)
	return s
}

// htWantCall checks that Enqueue was called exactly once, with want.
func htWantCall(t *testing.T, e *htE, want runner.ManualRequest) {
	t.Helper()
	if n := len(e.rn.calls); n != 1 {
		t.Fatalf("Enqueue called %d times, want 1", n)
	}
	if got := e.rn.calls[0]; got != want {
		t.Errorf("Enqueue(%+v), want %+v", got, want)
	}
}

// htWantNoRun checks that Enqueue was never called and that no row of job exists for any target
// (4xx answers). Both targets are looked at, so a row written to the wrong target is caught too.
func htWantNoRun(t *testing.T, e *htE, job string) {
	t.Helper()
	if n := len(e.rn.calls); n != 0 {
		t.Errorf("Enqueue called %d times, want 0", n)
	}
	for _, tg := range []string{"cloud", "nas"} {
		if rows := htRuns(t, e, job, tg); len(rows) != 0 {
			t.Errorf("%d %s rows of %s written, want none", len(rows), job, tg)
		}
	}
}

// htRunRows checks the rows of the one successful Enqueue call against the passes the real runner
// returned (D-124): one row per pass, all QUEUED, trigger manual, actor web:admin, FY and pass order
// as the pass says, and no other row of job/target. It returns the passes.
func htRunRows(t *testing.T, e *htE, job, target string, actor ...string) []runner.PassSpec {
	t.Helper()
	wantActor := "web:admin"
	if len(actor) > 0 {
		wantActor = actor[0]
	}
	if len(e.rn.results) != 1 {
		t.Fatalf("the runner answered %d times, want 1", len(e.rn.results))
	}
	var ids []int64
	var passes []runner.PassSpec
	for _, res := range e.rn.results[0] {
		ids = append(ids, res.RowIDs...)
		passes = append(passes, res.Passes...)
	}
	if len(ids) == 0 {
		t.Fatalf("the runner wrote no rows for %s of %s", job, target)
	}
	if len(ids) != len(passes) {
		t.Errorf("the runner wrote %d rows for %d passes, want one row per pass (D-124)", len(ids), len(passes))
	}
	rows := map[int64]store.Run{}
	for _, r := range htRuns(t, e, job, target) {
		rows[r.ID] = r
	}
	gotPasses := map[string]int{}
	for _, id := range ids {
		r, ok := rows[id]
		if !ok {
			t.Errorf("row %d of the runner's answer is not in the table", id)
			continue
		}
		if r.Status != "QUEUED" || r.Trigger != "manual" {
			t.Errorf("row %d status %q trigger %q, want QUEUED manual", id, r.Status, r.Trigger)
		}
		if got := htActor(t, r); got != wantActor {
			t.Errorf("row %d actor %q, want %s", id, got, wantActor)
		}
		gotPasses[fmt.Sprintf("%s/%d", r.FY, r.PassOrder)]++
	}
	wantPasses := map[string]int{}
	for _, p := range passes {
		wantPasses[fmt.Sprintf("%s/%d", p.FY, p.Order)]++
	}
	if !reflect.DeepEqual(gotPasses, wantPasses) {
		t.Errorf("rows (FY/pass) %v, want %v from the passes", gotPasses, wantPasses)
	}
	if n := len(rows); n != len(ids) {
		t.Errorf("the table holds %d %s rows of %s, want %d (the rows of this call)", n, job, target, len(ids))
	}
	return passes
}

// htHasFY reports whether one of the passes is of FY fy.
func htHasFY(passes []runner.PassSpec, fy string) bool {
	for _, p := range passes {
		if p.FY == fy {
			return true
		}
	}
	return false
}

// htWantEnqueueLog checks the INFO record of the run-now request (17 s9): one "enqueue" line with
// job, target and actor.
func htWantEnqueueLog(t *testing.T, e *htE, job, target string) {
	t.Helper()
	for _, line := range strings.Split(e.logs.String(), "\n") {
		if !strings.Contains(line, "msg=enqueue") {
			continue
		}
		for _, want := range []string{"level=INFO", "job=" + job, "target=" + target, "actor=web:admin"} {
			if !strings.Contains(line, want) {
				t.Errorf("enqueue log line %q lacks %q", line, want)
			}
		}
		return
	}
	t.Errorf("no msg=enqueue record in the logs")
}

// htWantMessage checks a message page: the status code and each line in the body.
func htWantMessage(t *testing.T, rec *httptest.ResponseRecorder, code int, lines ...string) {
	t.Helper()
	if rec.Code != code {
		t.Fatalf("POST /trigger = %d, want %d; body starts %.200q", rec.Code, code, rec.Body.String())
	}
	for _, l := range lines {
		if !strings.Contains(rec.Body.String(), l) {
			t.Errorf("body does not contain %q", l)
		}
	}
}

func htWantCode(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("POST /trigger = %d, want %d; body starts %.200q", rec.Code, want, rec.Body.String())
	}
}

// WEB-601 cloud fy mode: 303 done=run_now; Enqueue called once with {backup, cloud, web:admin}; the
// real runner's rows (one per pass, D-124) are manual and carry the actor; the current FY is a pass.
// The sub-cases cover whole_drive (no FY, D-119) and nas when the NAS is configured.
func TestWEB601_TriggerBackupOK(t *testing.T) {
	t.Run("cloud fy mode", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := htEnv(t, cfg, srvNow)
		rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"cloud"}})
		hdWantDone(t, rec, "run_now")
		htWantCall(t, e, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "web:admin"})
		passes := htRunRows(t, e, "backup", "cloud")
		// D-124: the previous FY is active in this fixture, so its pass gets its own row too.
		for _, fy := range []string{vwFY, hdPrev} {
			if !htHasFY(passes, fy) {
				t.Errorf("passes %v hold no pass of FY %s", passes, fy)
			}
		}
		htWantEnqueueLog(t, e, "backup", "cloud")
	})

	t.Run("cloud whole_drive has no FY", func(t *testing.T) {
		cfg, _ := hstConfig(t, "whole_drive", false)
		e := htEnv(t, cfg, srvNow)
		rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"cloud"}})
		hdWantDone(t, rec, "run_now")
		htWantCall(t, e, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "web:admin"})
		passes := htRunRows(t, e, "backup", "cloud")
		for _, p := range passes {
			if p.FY != "" {
				t.Errorf("whole_drive pass FY %q, want empty", p.FY)
			}
		}
		for _, r := range htRuns(t, e, "backup", "cloud") {
			if r.FY != "" {
				t.Errorf("whole_drive row %d FY %q, want empty", r.ID, r.FY)
			}
		}
	})

	t.Run("nas when configured", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", true)
		e := htEnv(t, cfg, srvNow)
		rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"nas"}})
		hdWantDone(t, rec, "run_now")
		htWantCall(t, e, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "web:admin"})
		htRunRows(t, e, "backup", "nas")
	})
}

// WEB-601 roles (owner 2026-12-05): no session -> 303 login and nothing is enqueued. A User and an Admin with an
// old login both start the run, and the actor names the role that did it.
func TestWEB601_TriggerRoles(t *testing.T) {
	t.Run("none", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := htEnv(t, cfg, srvNow)
		rec := htPost(t, e, hdNone, "/trigger/backup", url.Values{"target": {"cloud"}})
		srvCheckCell(t, rec, srvLoginPOST, http.MethodPost, "/trigger/backup")
		htWantNoRun(t, e, "backup")
	})
	for _, c := range []struct {
		name  string
		sess  hdSess
		actor string
	}{
		{"user", hdViewer, "web:viewer"},
		{"admin-stale", hdStale, "web:admin"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, _ := hstConfig(t, "fy", false)
			e := htEnv(t, cfg, srvNow)
			rec := htPost(t, e, c.sess, "/trigger/backup", url.Values{"target": {"cloud"}})
			hdWantDone(t, rec, "run_now")
			htWantCall(t, e, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: c.actor})
			htRunRows(t, e, "backup", "cloud", c.actor)
		})
	}
}

// WEB-601 CSRF (sub-case of the row): a cross-site or foreign-origin POST by an admin with a fresh
// session is rejected by CrossOriginProtection: 403, no Set-Cookie, no Enqueue, no row.
func TestWEB601_TriggerCrossOrigin(t *testing.T) {
	const form = "application/x-www-form-urlencoded"
	variants := []struct {
		name string
		hdr  map[string]string
	}{
		{"sec-fetch-site-cross-site", map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": form}},
		{"origin-evil", map[string]string{"Origin": "https://evil.example", "Content-Type": form}},
	}
	for _, v := range variants {
		for _, sess := range []hdSess{hdAdmin, hdViewer} {
			t.Run(v.name, func(t *testing.T) {
				cfg, _ := hstConfig(t, "fy", false)
				e := htEnv(t, cfg, srvNow)
				rec := hdDo(t, e.hdE, sess, http.MethodPost, "/trigger/backup", v.hdr,
					url.Values{"target": {"cloud"}}.Encode())
				srvCheckCell(t, rec, srvCell{code: http.StatusForbidden}, http.MethodPost, "/trigger/backup")
				if got := rec.Header().Get("Set-Cookie"); got != "" {
					t.Errorf("Set-Cookie %q on a rejected request", got)
				}
				htWantNoRun(t, e, "backup")
			})
		}
	}
}

// WEB-602 409: a backup of cloud is already QUEUED or RUNNING. The real runner refuses (ErrBusy inside
// its enqueue transaction) and the handler answers 409 with the 17 s6.10 message and writes no row.
// The sub-cases: an ErrBusy wrapped by the Enqueuer (errors.Is), and a non-busy error, which is 500
// (17 s6.10 step 4, D-121).
func TestWEB602_TriggerBusy(t *testing.T) {
	const busy = "A backup for the cloud is already waiting or running."
	const notStarted = "AAM Backup did not start it again."

	t.Run("real runner, a row is already queued", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := htEnv(t, cfg, srvNow)
		attAddRun(t, e.env, attRun{vwRun: vwRun{Status: "QUEUED", FY: vwFY, Started: time.Time{}}})
		before := len(htRuns(t, e, "backup", "cloud"))
		rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"cloud"}})
		htWantMessage(t, rec, http.StatusConflict, busy, notStarted)
		if got := rec.Header().Get("Location"); got != "" {
			t.Errorf("409 answer has Location %q, want none", got)
		}
		if n := len(e.rn.calls); n != 1 {
			t.Errorf("Enqueue called %d times, want 1", n)
		}
		if after := len(htRuns(t, e, "backup", "cloud")); after != before {
			t.Errorf("rows of backup/cloud %d -> %d, a refused run must write no row", before, after)
		}
	})

	t.Run("wrapped ErrBusy from the Enqueuer", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := htEnv(t, cfg, srvNow)
		e.rn.fail = fmt.Errorf("enqueue backup/cloud: %w", runner.ErrBusy)
		rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"cloud"}})
		htWantMessage(t, rec, http.StatusConflict, busy, notStarted)
	})

	t.Run("other enqueue error is 500", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := htEnv(t, cfg, srvNow)
		e.rn.fail = errors.New("store: database is locked")
		rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"cloud"}})
		htWantCode(t, rec, http.StatusInternalServerError)
		if strings.Contains(rec.Body.String(), "already waiting or running") {
			t.Errorf("500 answer uses the busy message")
		}
		if got := rec.Header().Get("Location"); got != "" {
			t.Errorf("500 answer has Location %q, want none", got)
		}
	})
}

// WEB-603 404: a job other than backup or weekly_audit (17 s6.10 step 1). The job is checked before the
// target, so a bad job with no target is still 404. Nothing is enqueued.
func TestWEB603_TriggerBadJob(t *testing.T) {
	for _, job := range []string{"maintenance", "x"} {
		t.Run(job, func(t *testing.T) {
			cfg, _ := hstConfig(t, "fy", false)
			e := htEnv(t, cfg, srvNow)
			rec := htPost(t, e, hdAdmin, "/trigger/"+job, url.Values{"target": {"cloud"}})
			htWantCode(t, rec, http.StatusNotFound)
			htWantNoRun(t, e, job)
		})
	}
	t.Run("bad job with no target is still 404", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := htEnv(t, cfg, srvNow)
		rec := htPost(t, e, hdAdmin, "/trigger/maintenance", url.Values{})
		htWantCode(t, rec, http.StatusNotFound)
		htWantNoRun(t, e, "maintenance")
	})
}

// WEB-604 400: the form target must be an enabled target with a job-table row for the job (17 s6.10
// step 2). nas with the NAS off, a missing target, an empty target and an unknown target are 400.
// Nothing is enqueued; the runner's Targets map holds nas here, so the handler must refuse it itself.
func TestWEB604_TriggerBadTarget(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false) // no [nas] section: nas is not enabled
	cases := []struct {
		name string
		form url.Values
	}{
		{"nas when NAS off", url.Values{"target": {"nas"}}},
		{"missing target", url.Values{}},
		{"empty target", url.Values{"target": {""}}},
		{"unknown target", url.Values{"target": {"dropbox"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := htEnv(t, cfg, srvNow)
			rec := htPost(t, e, hdAdmin, "/trigger/backup", c.form)
			htWantCode(t, rec, http.StatusBadRequest)
			htWantNoRun(t, e, "backup")
		})
	}
}
