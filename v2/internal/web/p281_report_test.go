package web

// P281: the dashboard Reports panel and the report email asked for by hand.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/report"
	"aam/internal/store"
)

func TestP281_ReportEmail(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	e.env.Config.Jobs.WeeklyReport = false // the schedule setting does not matter
	post := func(kind string) *httptest.ResponseRecorder {
		return hdDo(t, e, hdViewerStale, http.MethodPost, "/report-email/"+kind, hdFormHdr, "")
	}
	page := func() string {
		return hdDo(t, e, hdViewer, http.MethodGet, "/report-email/weekly", nil, "").Body.String()
	}
	hstWantContains(t, page(), "There is no request for this report yet. Press Email Weekly Report on the Dashboard.", "<h1>Weekly Report Email</h1>")

	rec := post("weekly")
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/report-email/weekly?run=") {
		t.Fatalf("POST: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	job := "weekly_report"
	runs, err := e.env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job})
	if err != nil || len(runs) != 1 || runs[0].Trigger != "manual" || runActor(runs[0].DetailJSON) != "web:User" {
		t.Fatalf("runs = %+v %v", runs, err)
	}
	if got := rec.Header().Get("Location"); got != "/report-email/weekly?run="+hdID(runs[0].ID) {
		t.Errorf("POST goes to %q, not to the run that was asked for", got)
	}
	hstWantContains(t, page(), "Weekly Report Email", ">Waiting<", "User asked for it at", `http-equiv="refresh"`, `content="10"`, "This page updates every 10 seconds.")
	rec = post("weekly")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already waiting or being sent") {
		t.Errorf("second POST: %d", rec.Code)
	}
	if got := p281Audit(t, e.env.DB, auditReportEm); len(got) != 1 || got[0].ActorName != "User" || got[0].Target != "weekly" {
		t.Errorf("audit = %+v", got)
	}

	e.env.Config.Notifications.Alerts, e.env.Config.Notifications.Reports = nil, nil
	rec = post("monthly")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "There is no email address for reports.") {
		t.Errorf("no recipients: %d", rec.Code)
	}
	if rec = post("daily"); rec.Code != http.StatusNotFound {
		t.Errorf("daily report: %d, want 404 (there is no daily report)", rec.Code)
	}
}

// A report kind asked for less than 10 minutes ago is refused, also when it has ended.
func TestP281_ReportEmailCooldown(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	for _, tc := range []struct {
		age  int // minutes
		code int
	}{{9, http.StatusConflict}, {10, http.StatusSeeOther}} {
		e := hdEnv(t, cfg, srvNow)
		p281EndedReport(t, e, tc.age)
		rec := hdDo(t, e, hdViewer, http.MethodPost, "/report-email/weekly", hdFormHdr, "")
		if rec.Code != tc.code {
			t.Errorf("%d minutes after: %d, want %d", tc.age, rec.Code, tc.code)
		}
	}
}

func TestP281_ReportMailState(t *testing.T) {
	fault, note := faults.CodeMAIL02, report.NoteNotInstalled
	for _, tc := range []struct {
		run         store.Run
		state, line string
	}{
		{store.Run{Status: "QUEUED"}, "Waiting", "soon"},
		{store.Run{Status: "QUEUED", Trigger: "retry"}, "Waiting", "tries again"},
		{store.Run{Status: "RUNNING"}, "Sending", "now"},
		{store.Run{Status: "SUCCESS", DetailJSON: `{"report_recipients":1}`}, "Sent", "Sent to 1 address."},
		{store.Run{Status: "SUCCESS"}, "Sent", "AAM Backup sent the report."},
		{store.Run{Status: "SUCCESS", StatusReason: &note}, "Not Sent", "not installed"},
		{store.Run{Status: "FAILED", FaultCode: &fault}, "Not Sent", fault},
		{store.Run{Status: "ABANDONED"}, "Not Sent", "stopped"},
	} {
		state, line := reportMailState(tc.run)
		if state != tc.state || !strings.Contains(line, tc.line) {
			t.Errorf("%s: %q %q, want %q with %q", tc.run.Status, state, line, tc.state, tc.line)
		}
	}
}

// The dashboard has exactly four report buttons for every role, and no daily report.
func TestP281_DashboardReportButtons(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	for _, s := range []hdSess{hdViewer, hdAdmin} {
		body := hdDo(t, e, s, http.MethodGet, "/status", nil, "").Body.String()
		i := strings.Index(body, `class="card dash-reports"`)
		if i < 0 {
			t.Fatal("no Reports panel")
		}
		panel := body[i : i+strings.Index(body[i:], "</section>")]
		// Four report buttons and the Google Cloud console link (P298, a bucket is set).
		if n := strings.Count(panel, `class="btn-link"`); n != 5 {
			t.Errorf("buttons = %d, want 5", n)
		}
		hstWantContains(t, panel, "Email Weekly Report", "Email Monthly Report", "Download Weekly Report", "Download Monthly Report", ".pdf")
		hstWantAbsent(t, panel, "Daily", ".csv", ".html")
	}
}

// p281EndedReport adds a weekly report row asked for age minutes before srvNow, finished.
func p281EndedReport(t *testing.T, e *hdE, age int) {
	t.Helper()
	e.env.Clock.Set(srvNow.Add(-time.Duration(age) * time.Minute))
	defer e.env.Clock.Set(srvNow)
	attAddRun(t, e.env, attRun{vwRun: vwRun{Job: "weekly_report", Status: "SUCCESS", Started: srvNow, Sched: srvNow}})
}

// The status page tells about the run that was asked for, also when a newer scheduled report ran after it.
func TestP281_ReportStatusShowsTheRequestedRun(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	rec := hdDo(t, e, hdViewer, http.MethodPost, "/report-email/weekly", hdFormHdr, "")
	asked := rec.Header().Get("Location")
	p281EndedReport(t, e, 1)
	body := hdDo(t, e, hdViewer, http.MethodGet, asked, nil, "").Body.String()
	hstWantContains(t, body, "Waiting")
}
