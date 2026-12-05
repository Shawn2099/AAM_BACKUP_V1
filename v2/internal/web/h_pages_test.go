package web

// ---------------------------------------------------------------------------
// M5-C13 tests: restore page, reports page, POST /settings/restart, the not-set-up page,
// the template parse check (WEB-901) and the no-script scan (WEB-902).
//
// IDs follow M5.md row C13 (WEB-713..720, 901, 902). Spec 17 numbers the same behaviour
// differently (D-128): s13.7 uses WEB-713..720 for the Settings secret, password and restart
// rows, and WEB-801..805 for restore and reports. Each test names the spec row it covers:
//
//   TestWEB713_RestoreFYMode        spec WEB-801  restore page, fy mode with NAS (s6.12)
//   TestWEB714_RestoreWholeDrive    spec WEB-802  restore page, whole_drive (s6.12)
//   TestWEB715_RestoreNASOff        spec WEB-803  restore page, no [nas] table (s6.12)
//   TestWEB716_RestorePathEscaped   spec WEB-804  nas.path with '<' is escaped (s6.12)
//   TestWEB717_ReportsList          spec WEB-805  reports page: completed periods, 90 days (s6.13)
//   TestWEB718_NotSetUpPage         spec s5.2, WEB-221  not-set-up answer renders notsetup.html, 503
//   TestWEB719_RestartOK            spec WEB-719  POST /settings/restart, s6.11 steps 1-2
//   TestWEB720_RestartWhileRunning  spec WEB-720  POST /settings/restart with a RUNNING backup or
//                                                 weekly_audit row (s6.11 step 1)
//   TestWEB901_TemplatesParse       spec WEB-901  New with the embedded templates
//   TestWEB902_NoScriptInTemplates  spec WEB-902  no <script and no on*= attribute in any template
//
// Every request goes through routeTable(d) with the production gate, against real SQLite (tempenv)
// and the real secrets store. The restore, reports and restart routes are still the 501 placeholder
// of routes.go (notBuilt), so the page tests fail on assertions until their handlers land.
//
// Design this file assumes (the report lists each one):
//   - The restart form posts no fields. Spec 17 names no "confirm" field and no "maintenance flag"
//     for the restart, so the test sends an empty form body (same-origin, hdFormHdr).
//   - The restart answer is 200 with the text "Restarting. Open https://<listen host>:<port>/status in
//     about 2 minutes." (the listen host is the saved dashboard.listen, aam.test here). Restart runs in
//     a goroutine after the answer; the test waits for the call on a channel.
//   - A restart while a RUNNING backup or weekly_audit row exists answers 409 "A backup is running
//     until about <HH:MM>. Restart after it ends." The HH:MM is the IST time of the row's deadline_at,
//     as 17 s6.11 step 4 uses it for the settings 409. Spec 17 does not say which time it means.
//   - The not-set-up answer renders templates/notsetup.html (pageFiles key "notsetup"); the current
//     gate writes the shared message page instead, so TestWEB718 fails on the template check.
//   - The reports list links /reports/weekly/<Monday>.{html,csv} and /reports/monthly/<YYYY-MM>.{html,csv}
//     (17 s6.13 file form). M5 has no PDF build, so no .pdf link appears.
//
// Clock: srvNow = 2027-01-15 08:00 UTC (13:30 IST). The reports test uses 2026-11-27 (spec WEB-805).
// ---------------------------------------------------------------------------

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// pgTemplateNames is the template list of 17 s7 (the files of web/templates, layout included).
var pgTemplateNames = []string{
	"layout", "login", "message", "status", "runs", "run", "decisions", "settings",
	"restore", "reports", "notsetup",
}

// pgReportLinkRe matches a report download link of the reports page.
var pgReportLinkRe = regexp.MustCompile(`/reports/(weekly|monthly)/([0-9-]+)\.(html|csv|pdf)`)

// pgOnAttrRe matches an inline event handler attribute such as onclick=.
var pgOnAttrRe = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)

// ---- fixtures -------------------------------------------------------------

// pgConfig is a valid config for the page tests. mode is "fy" or "whole_drive". A nasPath of ""
// leaves out the [nas] table. Paths go through strconv.Quote, so a UNC path keeps its backslashes.
func pgConfig(t *testing.T, mode, nasPath string, retentionDays int) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("schema_version = 1\nfirm_name = \"Test Firm\"\n")
	fmt.Fprintf(&b, "[source]\nmode = %q\npath = %s\n", mode, strconv.Quote(t.TempDir()))
	b.WriteString("[cloud]\nbucket = \"test-bucket\"\nschedule = \"daily 18:00\"\nmax_hours = 6\n")
	if nasPath != "" {
		fmt.Fprintf(&b, "[nas]\npath = %s\nusername = \"aam\"\nschedule = \"daily 20:00\"\nmax_hours = 8\n"+
			"versions_retention_days = %d\n", strconv.Quote(nasPath), retentionDays)
	}
	b.WriteString("[notifications]\nsmtp_host = \"smtp.gmail.com\"\nsmtp_port = 587\n" +
		"smtp_username = \"a@example.test\"\nsender = \"a@example.test\"\nalerts = [\"ops@example.test\"]\n")
	b.WriteString("[dashboard]\nlisten = \"aam.test:8443\"\n")
	return b.String()
}

// pgLog is the log sink of the restart tests. The goroutine that calls Restart writes to it, so
// reads go through the mutex.
type pgLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *pgLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *pgLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// pgEnv is the dashboard of hdEnv with a Restart that reports each call on restarts and returns
// restartErr. The server is set up. Its log is pgLog.
type pgEnv struct {
	*hdE
	restarts   chan struct{}
	restartErr error
	log        *pgLog
}

// pgEnvNew builds the server with routeTable(d) at now, like hdEnv, with the Restart seam above.
func pgEnvNew(t *testing.T, configTOML string, now time.Time, opts ...func(*ServerDeps)) *pgEnv {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: configTOML})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	key, err := env.Secrets.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey: %v", err)
	}
	pl := &pgLog{}
	logger := slog.New(slog.NewTextHandler(pl, &slog.HandlerOptions{Level: slog.LevelDebug}))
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
	w := &hdRunner{Runner: rn}
	pe := &pgEnv{restarts: make(chan struct{}, 8), log: pl}
	d := ServerDeps{
		Paths:   env.Paths,
		Store:   env.DB,
		Config:  cfg,
		Secrets: env.Secrets,
		Runner:  w,
		Jobs:    sched.Jobs,
		Restart: func() error {
			pe.restarts <- struct{}{}
			return pe.restartErr
		},
		Now:  clock,
		Log:  logger,
		Rand: rand.Reader,
	}
	for _, o := range opts {
		o(&d)
	}
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	pe.hdE = &hdE{srvEnv: &srvEnv{env: env, srv: srv, key: key, logs: new(bytes.Buffer)}, run: w, now: now}
	pe.ready(t)
	attBaseline(t, env, "cloud", now)
	if env.Config.NAS != nil {
		attBaseline(t, env, "nas", now)
	}
	hstSetTime(t, env, store.KeyInstalledAt, attOldInstall)
	return pe
}

// pgWaitRestart waits for the Restart call of the handler (a goroutine after the answer) and returns
// how many calls came in total. 0 means none came within 2 s.
func pgWaitRestart(pe *pgEnv) int {
	select {
	case <-pe.restarts:
	case <-time.After(2 * time.Second):
		return 0
	}
	return 1 + pgDrainRestarts(pe, 150*time.Millisecond)
}

// pgDrainRestarts counts the Restart calls that arrive within d.
func pgDrainRestarts(pe *pgEnv, d time.Duration) int {
	n := 0
	timeout := time.After(d)
	for {
		select {
		case <-pe.restarts:
			n++
		case <-timeout:
			return n
		}
	}
}

// pgWaitLog waits up to 2 s for a log line that contains s.
func pgWaitLog(pe *pgEnv, s string) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(pe.log.String(), s) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// pgRunningRow seeds a RUNNING row of job on target with deadline_at two hours after srvNow, which is
// 15:30 IST (the time the restart 409 must show).
func pgRunningRow(t *testing.T, pe *pgEnv, job, target string) {
	t.Helper()
	id := hstAddRun(t, pe.env, hstRun{
		Job: job, Target: target, Status: string(status.Running), Started: srvNow.Add(-10 * time.Minute),
	})
	hstSQL(t, pe.env, `UPDATE runs SET deadline_at = ? WHERE id = ?`, buildinfo.TS(srvNow.Add(2*time.Hour)), id)
}

// pgRestore is GET /restore as a viewer (answer 200); it returns the body.
func pgRestore(t *testing.T, e *hdE) string {
	t.Helper()
	rec := hdDo(t, e, hdViewer, http.MethodGet, "/restore", nil, "")
	shWantCode(t, rec, http.StatusOK)
	return rec.Body.String()
}

// pgWantNoForm checks that the restore page has no form of its own: the layout's logout form is the
// only form and there is no input (17 s6.12 "plain text instructions, no forms").
func pgWantNoForm(t *testing.T, body string) {
	t.Helper()
	if n := strings.Count(body, "<form"); n != 1 || strings.Contains(body, "<input") {
		t.Errorf("page has %d <form> elements (1 is the layout logout form) and input elements: %t, want 1 and none",
			n, strings.Contains(body, "<input"))
	}
}

// pgWantPeriodLinks checks the report links of one kind on the reports page: the .html links, in page
// order, are exactly want (newest first), and each has a .csv link.
func pgWantPeriodLinks(t *testing.T, body, kind string, want []string) {
	t.Helper()
	var got []string
	seen := map[string]bool{}
	for _, m := range pgReportLinkRe.FindAllStringSubmatch(body, -1) {
		if m[1] != kind || m[3] != "html" || seen[m[2]] {
			continue
		}
		seen[m[2]] = true
		got = append(got, m[2])
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s periods on the page = %v, want %v (completed, within 90 days, newest first)", kind, got, want)
	}
	for _, id := range want {
		if link := "/reports/" + kind + "/" + id + ".csv"; !strings.Contains(body, link) {
			t.Errorf("page lacks the csv link %s", link)
		}
	}
}

// ---- WEB-713..716: GET /restore (17 s6.12) --------------------------------

// TestWEB713_RestoreFYMode is spec WEB-801: fy mode with a NAS. The page names the FY mirror folder,
// the older-copies folder, the retention days and the cloud restore text.
func TestWEB713_RestoreFYMode(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "fy", `\\nas\b\Data`, 45), srvNow)
	body := pgRestore(t, e)
	hstWantContains(t, body,
		`The backup of FY26-27 is in this folder`,
		`\\nas\b\Data\FY26-27`,
		`\\nas\b\Data\_versions\`,
		"AAM Backup removes the folders that are older than 45 days.",
		"It is not a full copy.",
		"Do not copy over the live files before you check them.",
		"Restore from cloud",
		`C:\Restored\`,
		"AAM Backup does not overwrite any file",
		"gcs-noncurrent-restore.md",
	)
	// The whole_drive form of the older-copies folder must not appear in fy mode.
	hstWantAbsent(t, body, `\\nas\b\_versions\`, `http-equiv="refresh"`)
	pgWantNoForm(t, body)
}

// TestWEB714_RestoreWholeDrive is spec WEB-802: whole_drive mode. The older-copies folder is the parent
// of nas.path, and the mirror line is the nas.path itself.
func TestWEB714_RestoreWholeDrive(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "whole_drive", `\\nas\b\Data`, 45), srvNow)
	body := pgRestore(t, e)
	hstWantContains(t, body,
		`\\nas\b\_versions\`,
		`\\nas\b\Data`,
		"AAM Backup removes the folders that are older than 45 days.",
		`C:\Restored\`,
	)
	hstWantAbsent(t, body, `\\nas\b\Data\_versions\`, "Mirror of FY")
	pgWantNoForm(t, body)
}

// TestWEB715_RestoreNASOff is spec WEB-803: no [nas] table, so no NAS section. The cloud section stays.
func TestWEB715_RestoreNASOff(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "fy", "", 0), srvNow)
	body := pgRestore(t, e)
	hstWantAbsent(t, body, "Mirror", "Older copies", "_versions", "Folders older than")
	hstWantContains(t, body, "Restore from cloud", `C:\Restored\`)
	pgWantNoForm(t, body)
}

// TestWEB716_RestorePathEscaped is spec WEB-804: a nas.path with '<' is escaped in every place it is
// shown (html/template), and the raw text never reaches the page.
func TestWEB716_RestorePathEscaped(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "fy", `\\nas\b\D<a>`, 45), srvNow)
	body := pgRestore(t, e)
	hstWantContains(t, body, `\\nas\b\D&lt;a&gt;\_versions\`)
	hstWantAbsent(t, body, `D<a>`)
}

// ---- WEB-717: GET /reports (17 s6.13, period list of 16 s6.1) -------------

// TestWEB717_ReportsList is spec WEB-805 at 2026-11-27 (a Friday). Completed weekly periods are the
// report Mondays whose period ended by now (the last is 2026-11-23, ended Tue 2026-11-24) and whose
// start is within 90 days (start >= 2026-08-29). The start of 2026-08-31 is 2026-08-25, so it is out.
// Completed months are 2026-10 and 2026-09; 2026-11 has not ended and 2026-08 starts before 2026-08-29.
func TestWEB717_ReportsList(t *testing.T) {
	now := time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)
	e := hdEnv(t, pgConfig(t, "fy", "", 0), now)
	rec := hdDo(t, e, hdViewer, http.MethodGet, "/reports", nil, "")
	shWantCode(t, rec, http.StatusOK)
	body := rec.Body.String()

	pgWantPeriodLinks(t, body, "weekly", []string{
		"2026-11-23", "2026-11-16", "2026-11-09", "2026-11-02", "2026-10-26", "2026-10-19",
		"2026-10-12", "2026-10-05", "2026-09-28", "2026-09-21", "2026-09-14", "2026-09-07",
	})
	pgWantPeriodLinks(t, body, "monthly", []string{"2026-10", "2026-09"})
	hstWantAbsent(t, body, ".pdf", `http-equiv="refresh"`)
}

// ---- WEB-718: not set up (17 s5.2) ----------------------------------------

// TestWEB718_NotSetUpPage is spec s5.2 and WEB-221: with an empty admin_hash every route except /health and
// /static/app.css answers 503 with the not-set-up page. The page is templates/notsetup.html.
func TestWEB718_NotSetUpPage(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "fy", "", 0), srvNow)
	e.setSetting(t, "admin_hash", "")
	for _, c := range []struct {
		name string
		sess hdSess
		path string
	}{
		{"anonymous status", hdNone, "/status"},
		{"viewer restore", hdViewer, "/restore"},
		{"admin settings", hdAdmin, "/settings"},
	} {
		rec := hdDo(t, e, c.sess, http.MethodGet, c.path, nil, "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: answer %d, want 503", c.name, rec.Code)
		}
		hstWantContains(t, rec.Body.String(), "AAM Backup has no admin password yet", "aam set-password admin")
		hstWantAbsent(t, rec.Body.String(), `http-equiv="refresh"`)
	}

	// /health is the exception: it answers its JSON, never the not-set-up page (WEB-856).
	rec := hdDo(t, e, hdNone, http.MethodGet, "/health", nil, "")
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("/health Content-Type = %q, want application/json", ct)
	}
	hstWantContains(t, rec.Body.String(), `"service":"ok"`)

	// The page itself is a template of its own (17 s5.2 "renders notsetup.html"). The shared message
	// page carries the same text, so the answer above cannot show which template rendered it.
	if _, ok := pageFiles["notsetup"]; !ok {
		t.Errorf("pageFiles has no notsetup page: the not-set-up answer must render templates/notsetup.html (17 s5.2)")
	}
	if _, err := fs.Stat(templateFS, "templates/notsetup.html"); err != nil {
		t.Errorf("templates/notsetup.html: %v", err)
	}
}

// ---- WEB-719, WEB-720: POST /settings/restart (17 s6.11) -------------------

// pgRestartingPage is the text of GET /settings/restarting for the pgConfig listen address.
const pgRestartingPage = "AAM Backup is restarting. Open https://aam.test:8443/status in about 2 minutes."

func init() {
	// The handler waits restartAfter before Restart so the browser's GET is served first (R1); tests do not wait.
	restartAfter = 0
}

// pgWantRestarting checks the R1 answer of a restart POST: 303 to /settings/restarting, and that page (GET, as a
// viewer) shows the restarting text with no refresh tag.
func pgWantRestarting(t *testing.T, pe *pgEnv, rec *httptest.ResponseRecorder) {
	t.Helper()
	shWantCode(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/settings/restarting" {
		t.Fatalf("Location = %q, want /settings/restarting", loc)
	}
	page := hdDo(t, pe.hdE, hdViewer, http.MethodGet, "/settings/restarting", nil, "")
	shWantCode(t, page, http.StatusOK)
	hstWantContains(t, page.Body.String(), pgRestartingPage)
	hstWantAbsent(t, page.Body.String(), `http-equiv="refresh"`)
}

// TestWEB719_RestartOK is spec WEB-719: no RUNNING backup or weekly_audit row. Since R1 (fix-batch-203) the answer
// is a 303 to GET /settings/restarting, which shows the restarting text with no refresh tag, and Restart is called
// once after the answer. A QUEUED backup and a RUNNING weekly_report do not block (step 1 names RUNNING backup or
// weekly_audit only). A Restart error is logged at ERROR and the answer is still sent.
func TestWEB719_RestartOK(t *testing.T) {
	post := func(pe *pgEnv) *httptest.ResponseRecorder {
		return hdDo(t, pe.hdE, hdAdmin, http.MethodPost, "/settings/restart", hdFormHdr, "")
	}

	t.Run("no heavy row: restarting page and one Restart call", func(t *testing.T) {
		pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow)
		rec := post(pe)
		pgWantRestarting(t, pe, rec)
		hstWantAbsent(t, rec.Body.String(), `http-equiv="refresh"`)
		if n := pgWaitRestart(pe); n != 1 {
			t.Errorf("Restart called %d times, want 1", n)
		}
	})

	t.Run("QUEUED backup does not block", func(t *testing.T) {
		pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow)
		hstAddRun(t, pe.env, hstRun{Status: string(status.Queued), Started: srvNow, Sched: srvNow})
		rec := post(pe)
		pgWantRestarting(t, pe, rec)
		if n := pgWaitRestart(pe); n != 1 {
			t.Errorf("Restart called %d times, want 1", n)
		}
	})

	t.Run("RUNNING weekly_report does not block", func(t *testing.T) {
		pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow)
		hstAddRun(t, pe.env, hstRun{
			Job: "weekly_report", Target: "cloud", Status: string(status.Running), Started: srvNow.Add(-10 * time.Minute),
		})
		rec := post(pe)
		pgWantRestarting(t, pe, rec)
		if n := pgWaitRestart(pe); n != 1 {
			t.Errorf("Restart called %d times, want 1", n)
		}
	})

	t.Run("settings page carries the Restart form (s6.11, D-136 a)", func(t *testing.T) {
		e := hdEnv(t, pgConfig(t, "fy", "", 0), srvNow)
		rec := hdDo(t, e, hdAdmin, http.MethodGet, "/settings", nil, "")
		shWantCode(t, rec, http.StatusOK)
		hstWantContains(t, rec.Body.String(), `action="/settings/restart"`)
	})

	t.Run("Restart error is logged and the page is still sent", func(t *testing.T) {
		pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow)
		pe.restartErr = errors.New("service manager refused the restart")
		rec := post(pe)
		pgWantRestarting(t, pe, rec)
		if n := pgWaitRestart(pe); n != 1 {
			t.Errorf("Restart called %d times, want 1", n)
		}
		if !pgWaitLog(pe, "level=ERROR") {
			t.Errorf("no ERROR log line after a failed Restart; log: %q", pe.log.String())
		}
	})
}

// TestWEB720_RestartWhileRunning is spec WEB-720: a RUNNING backup or weekly_audit row answers 409 with
// the HH:MM of its deadline_at, and Restart is not called.
func TestWEB720_RestartWhileRunning(t *testing.T) {
	const msg = "A backup is running until about 15:30. Restart AAM Backup after it ends."
	for _, c := range []struct{ name, job string }{
		{"RUNNING backup", "backup"},
		{"RUNNING weekly_audit", "weekly_audit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow)
			pgRunningRow(t, pe, c.job, "cloud")
			rec := hdDo(t, pe.hdE, hdAdmin, http.MethodPost, "/settings/restart", hdFormHdr, "")
			shWantCode(t, rec, http.StatusConflict)
			hstWantContains(t, rec.Body.String(), msg)
			if n := pgDrainRestarts(pe, 150*time.Millisecond); n != 0 {
				t.Errorf("Restart called %d times while a heavy row runs, want 0", n)
			}
		})
	}
}

// TestR1_RestartingPageHasNoSideEffect (R1, fix-batch-203): GET /settings/restarting, loaded and refreshed by any
// session, shows the restarting text and never restarts.
func TestR1_RestartingPageHasNoSideEffect(t *testing.T) {
	pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow)
	for _, s := range []hdSess{hdViewer, hdAdmin, hdAdmin} {
		rec := hdDo(t, pe.hdE, s, http.MethodGet, "/settings/restarting", nil, "")
		shWantCode(t, rec, http.StatusOK)
		hstWantContains(t, rec.Body.String(), pgRestartingPage)
	}
	if n := pgDrainRestarts(pe, 150*time.Millisecond); n != 0 {
		t.Errorf("Restart called %d times by GET /settings/restarting, want 0", n)
	}
}

// TestR1_RestartGuardJustStarted (R1, fix-batch-203): a restart POST while the service has run under 2 minutes
// answers 409 "AAM started less than 2 minutes ago. If you saved a setting since then, wait 2 minutes. Then press "Restart AAM" again." and restarts nothing; from 2 minutes on it restarts. A negative
// uptime (clock trouble) does not block.
func TestR1_RestartGuardJustStarted(t *testing.T) {
	cases := []struct {
		name    string
		uptime  time.Duration
		blocked bool
	}{
		{"5 s after the start", 5 * time.Second, true},
		{"1 min 59 s after the start", 2*time.Minute - time.Second, true},
		{"2 min after the start", 2 * time.Minute, false},
		{"1 h after the start", time.Hour, false},
		{"negative uptime", -time.Minute, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pe := pgEnvNew(t, pgConfig(t, "fy", "", 0), srvNow, func(d *ServerDeps) {
				d.Uptime = func() time.Duration { return c.uptime }
			})
			rec := hdDo(t, pe.hdE, hdAdmin, http.MethodPost, "/settings/restart", hdFormHdr, "")
			if c.blocked {
				shWantCode(t, rec, http.StatusConflict)
				hstWantContains(t, rec.Body.String(), "AAM Backup started less than 2 minutes ago. If you saved a setting since then, wait 2 minutes. Then press &#34;Restart AAM Backup&#34; again.")
				if n := pgDrainRestarts(pe, 150*time.Millisecond); n != 0 {
					t.Errorf("Restart called %d times within 2 minutes of the start, want 0", n)
				}
				return
			}
			pgWantRestarting(t, pe, rec)
			if n := pgWaitRestart(pe); n != 1 {
				t.Errorf("Restart called %d times, want 1", n)
			}
		})
	}
}

// ---- WEB-901, WEB-902: templates (17 s2, s7) --------------------------------

// TestWEB901_TemplatesParse is spec WEB-901: New with the embedded templates has no error, every page
// of the s7 list has its template file and is parsed, and no file of templates/ is left unused.
func TestWEB901_TemplatesParse(t *testing.T) {
	if _, err := New(ServerDeps{}); err != nil {
		t.Fatalf("New with the embedded templates: %v", err)
	}
	if _, err := parsePageTemplates(); err != nil {
		t.Fatalf("parsePageTemplates: %v", err)
	}
	for _, page := range pgTemplateNames {
		if page == "layout" {
			continue
		}
		file, ok := pageFiles[page]
		if !ok {
			t.Errorf("page %q has no template file in pageFiles", page)
			continue
		}
		if _, err := fs.Stat(templateFS, file); err != nil {
			t.Errorf("%s: %v", file, err)
		}
		if _, ok := pageTemplates[page]; !ok {
			t.Errorf("page %q is not parsed", page)
		}
	}

	listed := map[string]bool{"templates/layout.html": true}
	for _, file := range pageFiles {
		listed[file] = true
	}
	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		t.Fatalf("read templates: %v", err)
	}
	for _, e := range entries {
		if name := "templates/" + e.Name(); !listed[name] {
			t.Errorf("%s is not parsed by any page", name)
		}
	}
}

// TestWEB902_NoScriptInTemplates is spec WEB-902: every template of the s7 list exists, and no template
// has a <script element, an on*= event attribute or a javascript: URL (the CSP is default-src 'none').
func TestWEB902_NoScriptInTemplates(t *testing.T) {
	for _, name := range pgTemplateNames {
		if _, err := fs.Stat(templateFS, "templates/"+name+".html"); err != nil {
			t.Errorf("templates/%s.html: %v", name, err)
		}
	}

	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		t.Fatalf("read templates: %v", err)
	}
	for _, e := range entries {
		src, err := fs.ReadFile(templateFS, "templates/"+e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		text := string(src)
		lower := strings.ToLower(text)
		if strings.Contains(lower, "<script") {
			t.Errorf("%s has a <script element", e.Name())
		}
		if m := pgOnAttrRe.FindString(text); m != "" {
			t.Errorf("%s has an event attribute %q", e.Name(), strings.TrimSpace(m))
		}
		if strings.Contains(lower, "javascript:") {
			t.Errorf("%s has a javascript: URL", e.Name())
		}
	}
}
