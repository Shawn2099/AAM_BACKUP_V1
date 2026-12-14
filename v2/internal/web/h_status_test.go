package web

// ---------------------------------------------------------------------------
// M5-C09 tests: status page, runs list and run detail (17 s6.7, s6.8, s6.9).
//
// IDs follow M5.md row C09 (WEB-707..712). Spec 17 s13.7 also uses 707..712 for Settings (C12);
// D-102 applies, the spec table needs renumbering. The M5.md row gives only the IDs, so the scenario of
// each ID below is designed here from s6.7 to s6.9:
//   WEB-707  status page parts in the s6.7 order (banners, hero, decisions, progress, strips, footer)
//   WEB-708  status snapshot wiring (D-096): source folders in P4, first-use FY writes (s6.7 via
//            fy.EffectivePrev Init), Problems at WARN, installed_at install floor
//   WEB-709  runs list: newest 200, newest first, columns, no refresh (s6.8)
//   WEB-710  runs list target filter: enabled targets only, anything else 400 (s6.8)
//   WEB-711  run detail id: regex and not-found 404 (s6.9)
//   WEB-712  run detail content: detail_json sections, unreadable JSON, fault block, catch-up note,
//            superseded link, run_dir as text, locked paths cap (s6.9)
// Also here, because the existing copies are skipped or deferred:
//   WEB-429  the status page as a component (equivalent of the skipped test in view_attention_test.go;
//            its expectation "Yes, but something needs your attention. Read the rows below." contradicts s6.7.1, see the report)
//   WEB-227  refresh tags of F39 for /status, /runs and /runs/{id} (the rest of WEB-227 is in
//            server_test.go and stays deferred)
//
// Every test goes through routeTable(d) and the real SQLite store (tempenv). The only production
// names used are the route table, ServerDeps, the status/faults/store packages and BuildHero's
// output as rendered. Helpers use the hst prefix. Shared fixtures: srvEnv, srvReq, srvSessViewer,
// tlsLogger, attBaseline, attInc, attIncident, attPtr, attOldInstall, vwIST, vwFY, vwFaultTitle.
//
// Clock: srvNow = 2027-01-15 08:00 UTC = 13:30 IST, so "Last Updated 13:30:00" and the install
// 48 h earlier is 13 Jan 2027 in IST.
// ---------------------------------------------------------------------------

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// hstPrevFY is the previous FY at srvNow (FY26-27 is the current one).
const hstPrevFY = "FY25-26"

// hstLockedPathsCap is the LockedPathsCap of s6.9. Neither the spec nor the code gives a value, so
// 20 is PROPOSED here; the report lists it as an owner decision.
const hstLockedPathsCap = 20

// ---- fixtures -------------------------------------------------------------

// hstConfig is a valid config for the dashboard tests. mode is "fy" or "whole_drive". The returned
// source path is the source.path the server reads (P4 folder names start from it).
func hstConfig(t *testing.T, mode string, withNAS bool) (string, string) {
	t.Helper()
	src := t.TempDir()
	var b strings.Builder
	b.WriteString("schema_version = 1\nfirm_name = \"Test Firm\"\n")
	fmt.Fprintf(&b, "[source]\nmode = %q\npath = %s\n", mode, strconv.Quote(src))
	b.WriteString("[cloud]\nbucket = \"test-bucket\"\nschedule = \"daily 18:00\"\nmax_hours = 6\n")
	if withNAS {
		fmt.Fprintf(&b, "[nas]\npath = %s\nusername = \"aam\"\nschedule = \"daily 20:00\"\nmax_hours = 8\n",
			strconv.Quote(t.TempDir()))
	}
	b.WriteString("[notifications]\nsmtp_host = \"smtp.gmail.com\"\nsmtp_port = 587\n" +
		"smtp_username = \"a@example.test\"\nsender = \"a@example.test\"\nalerts = [\"ops@example.test\"]\n")
	return b.String(), src
}

// hstEnv is the dashboard server over a temp DB with configTOML, set up (admin_hash), with
// baseline_since for every enabled target and installed_at when installed is not zero. Logs go to
// e.logs. ServerDeps carries the real job table (sched.Jobs) and the config through Config.
func hstEnv(t *testing.T, configTOML string, installed time.Time) *srvEnv {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: srvNow, ConfigTOML: configTOML})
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
		Config:  func() *config.Config { return env.Config },
		Secrets: env.Secrets,
		Runner:  e.runner,
		Jobs:    sched.Jobs,
		Restart: func() error {
			e.restarts++
			return nil
		},
		Now:  func() time.Time { return srvNow },
		Log:  logger,
		Rand: rand.Reader,
	}
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e.srv = srv
	e.ready(t)
	attBaseline(t, env, "cloud", srvNow)
	if env.Config.NAS != nil {
		attBaseline(t, env, "nas", srvNow)
	}
	if !installed.IsZero() {
		hstSetTime(t, env, store.KeyInstalledAt, installed)
	}
	return e
}

func hstSetTime(t *testing.T, env *tempenv.Env, key string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error { return tx.SetTime(ctx, key, at) }); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

// hstSetting reads a raw setting back from the store.
func hstSetting(t *testing.T, env *tempenv.Env, key string) (string, bool) {
	t.Helper()
	v, ok, err := env.DB.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatalf("GetSetting(%s): %v", key, err)
	}
	return v, ok
}

// hstSQL runs raw SQL on the writer pool. Used only to plant values the store API does not write
// (unreadable detail_json, run_dir).
func hstSQL(t *testing.T, env *tempenv.Env, query string, args ...any) {
	t.Helper()
	if err := env.DB.ExecWriterForTest(context.Background(), query, args...); err != nil {
		t.Fatalf("sql %q: %v", query, err)
	}
}

// hstRun is one seeded backup row, driven through the real lifecycle (InsertRun, MarkRunning,
// SetPhase, MergeDetail, Finish). Empty Job, Target, FY and Trigger take backup, cloud, FY26-27 and
// "scheduled" (the production trigger word; the vwAddRun helper writes "schedule" and must not be used
// for catch-up rows). Status QUEUED stops after the insert; RUNNING stops after MarkRunning.
type hstRun struct {
	Job, Target, FY string
	Trigger         string
	Status          string // a status.Status value as a string
	Reason          string // StatusReason
	Fault           string // FaultCode
	Phase           string // RUNNING rows
	Sched, Started  time.Time
	Ended           time.Time
	Detail          string // QUEUED/RUNNING: merged; terminal: the Finish patch
	Planned         *int64 // planned_deletes
}

func hstAddRun(t *testing.T, env *tempenv.Env, r hstRun) int64 {
	t.Helper()
	ctx := context.Background()
	if r.Job == "" {
		r.Job = "backup"
	}
	if r.Target == "" {
		r.Target = "cloud"
	}
	if r.FY == "" {
		r.FY = vwFY
	}
	if r.Trigger == "" {
		r.Trigger = "scheduled"
	}
	if r.Sched.IsZero() {
		r.Sched = r.Started
	}
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		nid, err := tx.InsertRun(ctx, store.NewRun{
			Job: r.Job, Target: r.Target, FY: r.FY, Trigger: r.Trigger,
			ScheduledFor: r.Sched, Status: "QUEUED", AppVersion: "test",
		})
		if err != nil {
			return err
		}
		id = nid
		if r.Status == string(status.Queued) {
			if r.Detail != "" {
				return tx.MergeDetail(ctx, id, r.Detail)
			}
			return nil
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: r.Started, BootID: "boot-test", PID: 1}); err != nil {
			return err
		}
		if r.Phase != "" {
			if err := tx.SetPhase(ctx, id, r.Phase); err != nil {
				return err
			}
		}
		if r.Status == string(status.Running) {
			if r.Detail != "" {
				return tx.MergeDetail(ctx, id, r.Detail)
			}
			return nil
		}
		ended := r.Ended
		if ended.IsZero() {
			ended = r.Sched.Add(time.Hour)
		}
		var fault *string
		if r.Fault != "" {
			fault = &r.Fault
		}
		patch := r.Detail
		if patch == "" {
			patch = "{}"
		}
		return tx.Finish(ctx, id, store.Terminal{
			Status: r.Status, StatusReason: r.Reason, FaultCode: fault,
			EndedAt: ended, PlannedDeletes: r.Planned, DetailPatch: patch,
		})
	})
	if err != nil {
		t.Fatalf("seed run %+v: %v", r, err)
	}
	return id
}

// hstGoodRuns gives every enabled target a SUCCESS backup 20 h before srvNow, so both targets have a
// good row of the current FY and are green.
func hstGoodRuns(t *testing.T, env *tempenv.Env) {
	t.Helper()
	for _, tg := range []string{"cloud", "nas"} {
		if tg == "nas" && env.Config.NAS == nil {
			continue
		}
		hstAddRun(t, env, hstRun{Target: tg, Status: string(status.Success), Started: srvNow.Add(-20 * time.Hour)})
	}
}

func hstGet(t *testing.T, e *srvEnv, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, srvReq{method: http.MethodGet, path: path, sess: srvSessViewer})
}

func hstWantCode(t *testing.T, rec *httptest.ResponseRecorder, path string, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("GET %s = %d, want %d; body starts %.120q", path, rec.Code, want, rec.Body.String())
	}
}

func hstWantContains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("page lacks %q", w)
		}
	}
}

func hstWantAbsent(t *testing.T, body string, absent ...string) {
	t.Helper()
	for _, a := range absent {
		if strings.Contains(body, a) {
			t.Errorf("page has %q, want none", a)
		}
	}
}

// hstRunLinkRe matches the id links of a runs list or a superseded link.
var hstRunLinkRe = regexp.MustCompile(`href="/runs/([0-9]+)"`)

// hstRunLinks returns the distinct run ids linked from body, in page order.
func hstRunLinks(body string) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, m := range hstRunLinkRe.FindAllStringSubmatch(body, -1) {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// hstWantIDs compares the run ids of a list as sets.
func hstWantIDs(t *testing.T, got []int64, want ...int64) {
	t.Helper()
	g := map[int64]bool{}
	for _, id := range got {
		g[id] = true
	}
	w := map[int64]bool{}
	for _, id := range want {
		w[id] = true
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("run ids = %v, want the set %v", got, want)
	}
}

// hstRefreshRe matches every meta refresh tag (17 s6.7, F39). The attribute order is free.
var hstRefreshRe = regexp.MustCompile(`(?i)<meta[^>]*http-equiv\s*=\s*"?refresh"?[^>]*>`)
var hstRefreshContentRe = regexp.MustCompile(`(?i)content\s*=\s*"?([^"\s>]+)"?`)

// hstRefreshContents returns the content value of each refresh tag in body.
func hstRefreshContents(body string) []string {
	var out []string
	for _, tag := range hstRefreshRe.FindAllString(body, -1) {
		if m := hstRefreshContentRe.FindStringSubmatch(tag); m != nil {
			out = append(out, m[1])
		} else {
			out = append(out, "")
		}
	}
	return out
}

// ---- WEB-707: status page section order -----------------------------------

// WEB-707: GET /status (viewer) lists, in this order: banners, hero, open decisions, running progress,
// the strips, the footer (17 s6.7). Every part is present in the seeded page.
func TestWEB707_StatusSectionOrder(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	e.setSetting(t, store.KeyMailBanner, `{"code":"AAM-MAIL-02","since":"2027-01-14T08:00:00Z"}`)
	hstGoodRuns(t, env)
	attAddRun(t, env, attRun{vwRun: vwRun{
		Status: "BLOCKED", Reason: "target", Fault: faults.CodeDST09, Started: srvNow.Add(-2 * time.Hour),
		Detail: `{"verdicts":[{"guard":"TARGET","code":"AAM-DST-09","metrics":{}}]}`,
	}})
	attIncident(t, env, attInc("blocked", "ACTION", faults.CodeDST09, "cloud", "", "TARGET"))
	hstAddRun(t, env, hstRun{
		Target: "nas", Status: string(status.Running), Phase: "transfer", Started: srvNow.Add(-10 * time.Minute),
		Detail: `{"progress":{"bytes":1073741824,"total_bytes":4294967296,"transfers":12,"total_transfers":40,"updated_at":"2027-01-15T07:50:00Z"}}`,
	})

	rec := hstGet(t, e, "/status")
	hstWantCode(t, rec, "/status", http.StatusOK)
	body := rec.Body.String()
	order := []string{
		"AAM Backup could not send email since",
		`id="hero-title"`,
		"Use This Destination",
		"Copying",
		`href="/runs?target=cloud"`,
		"Last Updated",
	}
	last := -1
	for _, part := range order {
		i := strings.Index(body, part)
		if i < 0 {
			t.Errorf("status page lacks %q", part)
			continue
		}
		if i < last {
			t.Errorf("%q is at %d, before the part above it (at %d): section order of s6.7 broken", part, i, last)
		}
		last = i
	}
}

// ---- WEB-708: status snapshot wiring (D-096) ------------------------------

// WEB-708: the status handler fills what the view layer needs from the snapshot (D-096): the source
// folder of each target in P4 and P6 prompts (PromptInput.SourcePaths), the previous FY state written
// in the same writer transaction when absent (EffectivePrev Init), Problems logged at WARN, and the
// install floor from installed_at (HeroFY.InstalledAt).
func TestWEB708_StatusSnapshotWiring(t *testing.T) {
	t.Run("p4_shows_source_folder", func(t *testing.T) {
		cfg, src := hstConfig(t, "fy", false)
		e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
		hstAddRun(t, e.env, hstRun{
			FY: hstPrevFY, Status: string(status.Blocked), Reason: "g1", Fault: faults.CodeSRC03,
			Started: srvNow.Add(-40 * 24 * time.Hour),
		})
		attIncident(t, e.env, attInc("blocked", "ACTION", faults.CodeSRC03, "cloud", hstPrevFY, "G1"))
		rec := hstGet(t, e, "/status")
		hstWantCode(t, rec, "/status", http.StatusOK)
		hstWantContains(t, rec.Body.String(), "Stop Backing Up This Folder (Keep The Backup)", src+`\`+hstPrevFY)
	})

	t.Run("first_use_writes_fy_state", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", true)
		e := hstEnv(t, cfg, attOldInstall)
		hstWantCode(t, hstGet(t, e, "/status"), "/status", http.StatusOK)
		for _, tg := range []string{"cloud", "nas"} {
			got, ok := hstSetting(t, e.env, store.KeyFYState(tg, hstPrevFY))
			if !ok || got != "active" {
				t.Errorf("fy_state:%s:%s = %q (set %v) after the first status page, want active written", tg, hstPrevFY, got, ok)
			}
		}
	})

	t.Run("installed_after_fy_start_retires_previous", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
		rec := hstGet(t, e, "/status")
		hstWantCode(t, rec, "/status", http.StatusOK)
		hstWantAbsent(t, rec.Body.String(), "does not back up this folder", "backup kept", "Whole Drive")
		hstWantAbsent(t, rec.Body.String(), "FY25-26 (Last Year)")
		if got, _ := hstSetting(t, e.env, store.KeyFYState("cloud", hstPrevFY)); got != "retired" {
			t.Errorf("fy_state:cloud:%s = %q, want retired written by the install floor", hstPrevFY, got)
		}
	})

	t.Run("unparsable_stored_state_logs_warn", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", true)
		e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
		e.setSetting(t, store.KeyFYState("nas", hstPrevFY), "bogus")
		hstWantCode(t, hstGet(t, e, "/status"), "/status", http.StatusOK)
		logs := e.logs.String()
		if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "not understood") {
			t.Errorf("log lacks a WARN for the stored fy_state (EffectivePrev Problems); got %q", logs)
		}
	})

	t.Run("unparsable_mail_banner_warns_once", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
		e.setSetting(t, store.KeyMailBanner, "not json")
		rec := hstGet(t, e, "/status")
		hstWantCode(t, rec, "/status", http.StatusOK)
		hstWantAbsent(t, rec.Body.String(), "Mail is not working", "Mail could not be sent")
		if n := strings.Count(e.logs.String(), "level=WARN"); n != 1 {
			t.Errorf("WARN lines for one request = %d, want exactly 1 for the unreadable mail_banner (s6.7.5)", n)
		}
	})

	t.Run("missing_installed_at_logs_warn", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", false)
		e := hstEnv(t, cfg, time.Time{})
		hstWantCode(t, hstGet(t, e, "/status"), "/status", http.StatusOK)
		if logs := e.logs.String(); !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "installed_at unknown") {
			t.Errorf("log lacks a WARN for the unknown install time (EffectivePrev Problems); got %q", logs)
		}
	})
}

// ---- WEB-709: runs list ----------------------------------------------------

// WEB-709: GET /runs (viewer) lists the newest 200 rows of all jobs, newest first, one link per id,
// with the columns of s6.8 (job, target, fy, trigger, status label, fault title). No refresh tag.
func TestWEB709_RunsList(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	const backups = 202
	var all []int64
	for i := 1; i <= backups; i++ {
		at := srvNow.Add(time.Duration(i-backups-1) * time.Minute) // ascending with the id
		r := hstRun{Status: string(status.Success), Started: at}
		if i == backups {
			r = hstRun{Status: string(status.Failed), Reason: "fault", Fault: faults.CodeSRC02, Started: at}
		}
		all = append(all, hstAddRun(t, env, r))
	}
	audit := hstAddRun(t, env, hstRun{
		Job: "weekly_audit", Status: string(status.Verified), Started: srvNow.Add(time.Minute),
	})
	all = append(all, audit)

	rec := hstGet(t, e, "/runs")
	hstWantCode(t, rec, "/runs", http.StatusOK)
	body := rec.Body.String()

	want := make([]int64, 0, 200)
	for i := len(all) - 1; i >= len(all)-200; i-- {
		want = append(want, all[i])
	}
	if got := hstRunLinks(body); !reflect.DeepEqual(got, want) {
		t.Errorf("runs list ids: got %d ids %v..., want the newest 200 newest first (first %d, last %d)",
			len(got), hstFirstN(got, 3), want[0], want[len(want)-1])
	}
	hstWantContains(t, body, "Weekly Check", "Failed", vwFaultTitle(t, faults.CodeSRC02), vwFY, "Date And Time")
	if refresh := hstRefreshContents(body); len(refresh) != 0 {
		t.Errorf("runs list has refresh tags %v, want none (s6.8)", refresh)
	}
}

// hstFirstN returns at most n leading ids, for error messages.
func hstFirstN(ids []int64, n int) []int64 {
	if len(ids) < n {
		return ids
	}
	return ids[:n]
}

// A missed backup is written later than its planned time, so its id is higher than that of a later
// backup. The list is ordered by the time shown, not by id.
func TestWEB709_RunsListOrderByShownTime(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	newer := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-time.Hour)})
	older := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})

	rec := hstGet(t, e, "/runs")
	hstWantCode(t, rec, "/runs", http.StatusOK)
	if got, want := hstRunLinks(rec.Body.String()), []int64{newer, older}; !reflect.DeepEqual(got, want) {
		t.Errorf("runs list ids = %v, want %v (newest time first)", got, want)
	}
}

// A message page shows the menu to a logged-in user only. A viewer gets no Settings entry.
func TestMessagePageMenu(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	const menu = `<nav aria-label="Main">`

	rec := hstGet(t, e, "/runs/999")
	hstWantCode(t, rec, "/runs/999", http.StatusNotFound)
	body := rec.Body.String()
	hstWantContains(t, body, menu, `href="/runs"`)
	if strings.Contains(body, `href="/reports"`) || strings.Contains(body, `href="/decisions"`) {
		t.Error("the menu links a removed page")
	}
	if strings.Contains(body, `href="/settings"`) || strings.Contains(body, `href="/restore"`) {
		t.Error("a User got an Admin entry")
	}

	rec = e.do(t, srvReq{method: http.MethodGet, path: "/runs/999", sess: srvSessNone})
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/login") {
		t.Errorf("GET /runs/999 without a session = %d %q, want 303 to /login", rec.Code, loc)
	}
	rec = e.do(t, srvReq{method: http.MethodGet, path: "/no-such-page", sess: srvSessNone})
	if strings.Contains(rec.Body.String(), menu) {
		t.Error("GET /no-such-page without a session shows the menu")
	}
}

// The runs list has no version footer (W3: the Dashboard keeps it).
func TestRunsListFooter(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	rec := hstGet(t, e, "/runs")
	hstWantCode(t, rec, "/runs", http.StatusOK)
	if body := rec.Body.String(); strings.Contains(body, "Last Updated") || strings.Contains(body, "<footer") {
		t.Error("the runs list must have no footer")
	}
}

// ---- WEB-710: runs list target filter ---------------------------------------

// WEB-710: the target filter of GET /runs takes ” (all) or an enabled target and nothing else
// (400). A target not in the config (nas absent) is a 400 too.
func TestWEB710_RunsTargetFilter(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	at := srvNow.Add(-5 * time.Hour)
	c1 := hstAddRun(t, env, hstRun{Target: "cloud", Status: string(status.Success), Started: at})
	c2 := hstAddRun(t, env, hstRun{Target: "cloud", Status: string(status.Success), Started: at.Add(time.Minute)})
	n1 := hstAddRun(t, env, hstRun{Target: "nas", Status: string(status.Success), Started: at.Add(2 * time.Minute)})
	n2 := hstAddRun(t, env, hstRun{Target: "nas", Status: string(status.Success), Started: at.Add(3 * time.Minute)})
	n3 := hstAddRun(t, env, hstRun{Target: "nas", Status: string(status.Success), Started: at.Add(4 * time.Minute)})

	t.Run("empty_and_all_rows", func(t *testing.T) {
		for _, p := range []string{"/runs", "/runs?target="} {
			rec := hstGet(t, e, p)
			hstWantCode(t, rec, p, http.StatusOK)
			hstWantIDs(t, hstRunLinks(rec.Body.String()), c1, c2, n1, n2, n3)
		}
	})
	t.Run("cloud_only", func(t *testing.T) {
		rec := hstGet(t, e, "/runs?target=cloud")
		hstWantCode(t, rec, "/runs?target=cloud", http.StatusOK)
		hstWantIDs(t, hstRunLinks(rec.Body.String()), c1, c2)
	})
	t.Run("nas_only", func(t *testing.T) {
		rec := hstGet(t, e, "/runs?target=nas")
		hstWantCode(t, rec, "/runs?target=nas", http.StatusOK)
		hstWantIDs(t, hstRunLinks(rec.Body.String()), n1, n2, n3)
	})
	t.Run("unknown_target_400", func(t *testing.T) {
		for _, p := range []string{"/runs?target=bogus", "/runs?target=NAS", "/runs?target=cloud%20"} {
			hstWantCode(t, hstGet(t, e, p), p, http.StatusBadRequest)
		}
	})
	t.Run("disabled_target_400", func(t *testing.T) {
		cloudOnly, _ := hstConfig(t, "fy", false)
		e2 := hstEnv(t, cloudOnly, srvNow.Add(-48*time.Hour))
		hstAddRun(t, e2.env, hstRun{Target: "cloud", Status: string(status.Success), Started: at})
		hstWantCode(t, hstGet(t, e2, "/runs?target=nas"), "/runs?target=nas", http.StatusBadRequest)
		hstWantCode(t, hstGet(t, e2, "/runs?target=cloud"), "/runs?target=cloud", http.StatusOK)
	})
}

// ---- WEB-711: run detail id and not-found -----------------------------------

// WEB-711: GET /runs/{id} (viewer): an id that does not match ^[1-9][0-9]{0,18}$ is 404, a valid
// id with no row is 404 (ErrNotFound), a real id is 200. Paths below the id are unknown routes (404).
func TestWEB711_RunDetailID(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})

	t.Run("real_id_200", func(t *testing.T) {
		p := "/runs/" + strconv.FormatInt(id, 10)
		hstWantCode(t, hstGet(t, e, p), p, http.StatusOK)
	})
	t.Run("malformed_ids_404", func(t *testing.T) {
		for _, p := range []string{"/runs/0", "/runs/01", "/runs/-1", "/runs/abc", "/runs/12345678901234567890"} {
			hstWantCode(t, hstGet(t, e, p), p, http.StatusNotFound)
		}
	})
	t.Run("missing_row_404", func(t *testing.T) {
		for _, p := range []string{"/runs/" + strconv.FormatInt(id+1000, 10), "/runs/9223372036854775807"} {
			hstWantCode(t, hstGet(t, e, p), p, http.StatusNotFound)
		}
	})
	t.Run("sub_path_404", func(t *testing.T) {
		p := "/runs/" + strconv.FormatInt(id, 10) + "/x"
		hstWantCode(t, hstGet(t, e, p), p, http.StatusNotFound)
	})
}

// ---- WEB-712: run detail content -------------------------------------------

// WEB-712: the run detail shows the row in plain English and the detail_json sections of s6.9:
// verdicts with the code title, plan, deletes held, locked paths, unknown fields ignored, the fault
// block (title, what, risk, steps), the catch-up note (strictly more than CatchupThreshold after the
// schedule, trigger scheduled only), superseded_by as a link, run_dir as text and no file link.
// An unreadable detail_json shows "AAM could not read the details of this run." and the rest of the page.
func TestWEB712_RunDetailContent(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	now := srvNow

	// Row A is an old COPY_ONLY row as migration 002 leaves it: PARTIAL errors, AAM-RUN-02, with its old
	// plan and deletes_held detail (history). The page still lists the plan; it no longer shows
	// "Deletes held back" (P43: deletions are never held).
	detailA := fmt.Sprintf(`{"verdicts":[{"guard":"G3","verdict":"BLOCK","code":%q}],`+
		`"plan":{"raw":1234,"moves":567,"real":8189,"allowance":4545,"already_deleted":6006,"max_delete":7777,`+
		`"decision_cap":1200,"top_folders":[{"path":"Old Scans","deletes":555}]},`+
		`"deletes_held":9317,"locked_count":2,"locked_paths":["Ledger 2026.xlsx","Cash Book.xls"],`+
		`"verify":{"result":"OK"},"transport":{"status":"OK"},"killed":false,"exit_code":4217,`+
		`"shutdown":{"requested":false},"first_upload":{"total_bytes":100},"missed_count":3,`+
		`"actor":"web:admin","clock":{"result":"OK"},"zzz_future":"zzz-future-field"}`, "AAM-DEL-01")
	a := hstAddRun(t, env, hstRun{
		Status: string(status.Partial), Reason: "errors", Fault: faults.CodeRUN02, Planned: attPtr(int64(100)),
		Sched: now.Add(-2 * time.Hour), Started: now.Add(-2*time.Hour + 10*time.Minute), Detail: detailA,
	})
	hstSQL(t, env, "UPDATE runs SET run_dir = ? WHERE id = ?", `D:\Runs\r1`, a)

	// superseded_by: a QUEUED row superseded by a (store Supersede writes detail_json.superseded_by).
	b := hstAddRun(t, env, hstRun{Status: string(status.Queued), Sched: now.Add(-1 * time.Hour)})
	if err := env.DB.Write(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Supersede(context.Background(), []int64{b}, a)
		return err
	}); err != nil {
		t.Fatalf("supersede: %v", err)
	}

	// unreadable detail_json.
	c := hstAddRun(t, env, hstRun{Status: string(status.Failed), Reason: "fault", Fault: faults.CodeSRC02, Started: now.Add(-5 * time.Hour)})
	hstSQL(t, env, "UPDATE runs SET detail_json = ? WHERE id = ?", "{not json", c)

	// catch-up boundary: exactly 5 min is not a catch-up, a manual run is never one.
	d := hstAddRun(t, env, hstRun{Status: string(status.Success), Sched: now.Add(-3 * time.Hour), Started: now.Add(-3*time.Hour + 5*time.Minute)})
	m := hstAddRun(t, env, hstRun{Trigger: "manual", Status: string(status.Success), Sched: now.Add(-4 * time.Hour), Started: now.Add(-4*time.Hour + 2*time.Hour)})

	// the locked-paths cap: 25 paths stored, the page lists the first hstLockedPathsCap.
	var locked []string
	for i := 1; i <= 25; i++ {
		locked = append(locked, fmt.Sprintf("Locked %02d.xlsx", i))
	}
	lockedJSON, err := json.Marshal(map[string]any{"locked_count": 25, "locked_paths": locked})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	f := hstAddRun(t, env, hstRun{Status: string(status.SkippedFiles), Sched: now.Add(-6 * time.Hour), Started: now.Add(-6 * time.Hour), Detail: string(lockedJSON)})

	t.Run("row_a_sections", func(t *testing.T) {
		rec := hstGetAdmin(t, e, fmt.Sprintf("/runs/%d", a))
		hstWantCode(t, rec, fmt.Sprintf("/runs/%d", a), http.StatusOK)
		body := rec.Body.String()
		hstWantContains(t, body,
			status.Label(status.Partial, "errors", 0),
			vwFaultTitle(t, faults.CodeRUN02),
			"This backup started more than 5 minutes after its planned time",
			"1234", "567", "8189", "4545", "6006", "7777", "1200", "Old Scans", "555",
			"Ledger 2026.xlsx", "Cash Book.xls",
			"4217", ">Admin<",
			`D:\Runs\r1`,
		)
		hstWantAbsent(t, body, "zzz-future-field", `href="D:`, "Deletes held back", "9317")
		row, err := e.env.DB.GetRun(context.Background(), a)
		if err != nil {
			t.Fatal(err)
		}
		fr := faults.RenderFor(faults.CodeRUN02, notify.RunVars(row, faults.CodeRUN02, e.env.Config), faults.SurfaceWeb)
		hstWantContains(t, body, html.EscapeString(fr.What), html.EscapeString(fr.Risk))
		for _, s := range fr.Steps {
			hstWantContains(t, body, html.EscapeString(s))
		}
	})
	t.Run("superseded_link", func(t *testing.T) {
		rec := hstGet(t, e, fmt.Sprintf("/runs/%d", b))
		hstWantCode(t, rec, fmt.Sprintf("/runs/%d", b), http.StatusOK)
		hstWantContains(t, rec.Body.String(), fmt.Sprintf(`href="/runs/%d"`, a))
	})
	t.Run("unreadable_detail", func(t *testing.T) {
		rec := hstGet(t, e, fmt.Sprintf("/runs/%d", c))
		hstWantCode(t, rec, fmt.Sprintf("/runs/%d", c), http.StatusOK)
		hstWantContains(t, rec.Body.String(), "AAM Backup could not read the details of this backup.", vwFaultTitle(t, faults.CodeSRC02), status.Label(status.Failed, "", 0))
	})
	t.Run("catch_up_note_boundary", func(t *testing.T) {
		for _, id := range []int64{d, m} {
			rec := hstGet(t, e, fmt.Sprintf("/runs/%d", id))
			hstWantCode(t, rec, fmt.Sprintf("/runs/%d", id), http.StatusOK)
			hstWantAbsent(t, rec.Body.String(), "This backup started more than 5 minutes after its planned time")
		}
	})
	t.Run("locked_paths_cap", func(t *testing.T) {
		rec := hstGet(t, e, fmt.Sprintf("/runs/%d", f))
		hstWantCode(t, rec, fmt.Sprintf("/runs/%d", f), http.StatusOK)
		body := rec.Body.String()
		hstWantContains(t, body, status.Label(status.SkippedFiles, "", 25), "Locked 01.xlsx",
			fmt.Sprintf("Locked %02d.xlsx", hstLockedPathsCap))
		hstWantAbsent(t, body, fmt.Sprintf("Locked %02d.xlsx", hstLockedPathsCap+1))
	})
}

// ---- WEB-227 (F39): refresh tags on the pages of this chunk ----------------

// WEB-227 (part): /status carries one meta refresh of 30 s; /runs has none; /runs/{id} carries 15 s
// only while the row is QUEUED or RUNNING, and none for a terminal row (F39, 17 s6.7, s6.8, s6.9).
// The rest of WEB-227 (login, settings, decisions, restore, reports, notsetup, message) is in
// server_test.go and stays deferred to their chunks.
func TestWEB227_StatusAndRunRefreshTags(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	hstGoodRuns(t, env)
	q := hstAddRun(t, env, hstRun{Status: string(status.Queued), Sched: srvNow.Add(-30 * time.Minute)})
	r := hstAddRun(t, env, hstRun{Status: string(status.Running), Started: srvNow.Add(-10 * time.Minute)})
	s := hstAddRun(t, env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})

	cases := []struct {
		path string
		want []string // content values of the refresh tags, in order
	}{
		{"/status", []string{"30"}},
		{"/runs", nil},
		{fmt.Sprintf("/runs/%d", q), []string{"15"}},
		{fmt.Sprintf("/runs/%d", r), []string{"15"}},
		{fmt.Sprintf("/runs/%d", s), nil},
	}
	for _, c := range cases {
		rec := hstGet(t, e, c.path)
		hstWantCode(t, rec, c.path, http.StatusOK)
		got := hstRefreshContents(rec.Body.String())
		if len(got) != len(c.want) || (len(got) > 0 && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("GET %s refresh tags = %v, want %v", c.path, got, c.want)
		}
	}
}

// ---- WEB-429: status page as a component -----------------------------------

// WEB-429: GET /status (viewer) answers 200 with the hero, the open prompt, the version and 7 "This week"
// cells per enabled target, each linking to /runs?target=<t>. The cloud target block is an ACTION
// incident, so the hero is red (s6.7.1 "an open incident of kind ACTION raises the colour to red").
// This replaces the skipped TestWEB429_StatusPageComponent in view_attention_test.go, whose
// "Yes, but something needs your attention. Read the rows below." contradicts that rule.
func TestWEB429_StatusPageSeededComponent(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	hstGoodRuns(t, env)
	attAddRun(t, env, attRun{vwRun: vwRun{
		Status: "BLOCKED", Reason: "target", Fault: faults.CodeDST09, Started: srvNow.Add(-2 * time.Hour),
		Detail: `{"verdicts":[{"guard":"TARGET","code":"AAM-DST-09","metrics":{}}]}`,
	}})
	attIncident(t, env, attInc("blocked", "ACTION", faults.CodeDST09, "cloud", "", "TARGET"))

	rec := hstGet(t, e, "/status")
	hstWantCode(t, rec, "/status", http.StatusOK)
	body := rec.Body.String()
	hstWantContains(t, body,
		`<section class="hero red"`,
		headSomeNot,
		"Use This Destination",
		"Last Updated 13:30:00",
		buildinfo.Version,
	)
	for _, tg := range []string{"cloud", "nas"} {
		if n := strings.Count(body, `href="/runs?target=`+tg+`"`); n != 7 {
			t.Errorf("week cells for %s = %d, want 7", tg, n)
		}
	}
}

// The dashboard is the only list of open problems, so a decision card shows its fault code, and says
// "Approved" once the decision is made.
func TestDashboardPromptCodeAndApproved(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	hdAdoptReady(t, e)
	body := hdDo(t, e, hdAdmin, http.MethodGet, "/status", nil, "").Body.String()
	hstWantContains(t, body, "Fault Code "+faults.CodeDST09, ">Needs Your Action</p>")

	attDecision(t, e.env, store.Decision{
		Kind: "adopt_target", Target: "cloud", ParamsJSON: `{}`, CreatedBy: "web:admin",
		CreatedAt: srvNow.Add(-time.Hour), State: "OPEN",
	})
	body = hdDo(t, e, hdAdmin, http.MethodGet, "/status", nil, "").Body.String()
	hstWantContains(t, body, ">Approved</p>", "AAM Backup uses this destination in the next backup.")
}
