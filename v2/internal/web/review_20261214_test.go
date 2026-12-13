package web

// The fixes of the user-POV review of 2026-12-14 (docs/ui/USER_REVIEW_2026-12-14.md).

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/status"
	"aam/internal/store"
)

func rvCSS(t *testing.T) string {
	t.Helper()
	css, err := os.ReadFile(filepath.Join("static", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	return string(css)
}

// F1, F2, F5, F13: the style rules that the review asked for.
func TestRV_CSSRules(t *testing.T) {
	css := rvCSS(t)
	for _, want := range []string{
		`body.ui2 .settings-page .look-list::before { content: none; }`,
		`table.audit td:nth-child(3)::before { content: "Action: "`,
		`.look-list li.look-err a`,
		`.settings-page .save-bar p { display: none; }`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
	if strings.Contains(css, `table.audit td:nth-child(3)::before { content: "Role: "`) || strings.Contains(css, `, table.audit td:nth-child(3)::before { content: "Role: "`) {
		t.Error("the Audit Trail phone label is still Role")
	}
}

// F5, F6: a bad email address is a marked error line with a plain sentence; the field line has a full stop.
func TestRV_SettingsEmailError(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	form := shForm(e.cur)
	form.Set("notifications.alerts", "not-an-email")
	rec := shSave(t, e, form)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	hstWantContains(t, body, `<li class="look-err"><a href="#field-notifications.alerts">`, "This is not an email address: not-an-email.")
	if strings.Contains(body, "contains invalid email address") {
		t.Error("the page shows the text of the settings file")
	}
}

// F5: only an error line is marked.
func TestRV_LookWarningsAreNotMarked(t *testing.T) {
	ps := collectProblems([]config.Problem{
		{Key: "notifications.alerts", Severity: config.SevError, Code: "format", Msg: "notifications.alerts contains invalid email address x"},
		{Key: "nas.schedule", Severity: config.SevWarning, Code: "schedule_overlap", Msg: "overlap"},
	})
	if len(ps.warnings) != 1 || ps.warnings[0].Err {
		t.Errorf("warnings = %v", ps.warnings)
	}
}

// F7: the Audit Trail names a changed setting as the Settings page does.
func TestRV_AuditNamesSettings(t *testing.T) {
	e := store.AuditEvent{Action: "settings.save", Detail: `{"keys":["nas.schedule","notifications.alerts"]}`}
	got := auditActionText(e)
	if strings.Contains(got, "nas.schedule") || strings.Contains(got, "notifications.alerts") || !strings.Contains(got, "NAS > Backup Schedule") {
		t.Errorf("text = %q", got)
	}
	if got := auditActionText(store.AuditEvent{Action: "login"}); got != "Logged in" {
		t.Errorf("login text = %q", got)
	}
}

// F8: a weekly check has a Title Case heading, no kind in the sub-line, and the word Passed.
func TestRV_WeeklyCheckWords(t *testing.T) {
	at := srvNow.Add(-2 * time.Hour)
	r := store.Run{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: string(status.Success), ScheduledFor: at, StartedAt: &at}
	if h := runHeading(r); !strings.HasPrefix(h, "Weekly Check on ") {
		t.Errorf("heading = %q", h)
	}
	if s := runSubtitle(r); strings.Contains(strings.ToLower(s), "weekly check") {
		t.Errorf("subtitle = %q", s)
	}
	if c := resultOf(r, "Success"); c.Word != "Passed" || c.Class != "ok" {
		t.Errorf("chip = %+v", c)
	}
	r.Job = "backup"
	if c := resultOf(r, "Success"); c.Word != "Safe" {
		t.Errorf("backup chip = %+v", c)
	}
}

// F9: the list of skipped files comes before the help, and its heading has the count.
func TestRV_SkippedFilesBeforeHelp(t *testing.T) {
	e := w3RunEnv(t)
	id := hstAddRun(t, e.env, hstRun{Status: string(status.SkippedFiles), Started: srvNow.Add(-6 * time.Hour),
		Detail: `{"locked_count":2,"locked_paths":["Ledger.xlsx","Cash.xls"]}`})
	b := hstGet(t, e, fmt.Sprintf("/runs/%d", id)).Body.String()
	hstWantContains(t, b, "Files That Were Skipped (2)", "Ledger.xlsx")
	if strings.Contains(b, "Number Of Files") {
		t.Error("the count shows twice")
	}
	if l, h := strings.Index(b, "Files That Were Skipped"), strings.Index(b, "Some Files Were Skipped"); l < 0 || h < 0 || l > h {
		t.Errorf("list at %d, help at %d: the list must come first", l, h)
	}
}

// F12: a User is told how to get a file back; the Admin is not.
func TestRV_HistoryTellsUserHowToGetFileBack(t *testing.T) {
	e := w3RunEnv(t)
	hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})
	if b := hstGet(t, e, "/runs").Body.String(); !strings.Contains(b, "To get a file back, ask the Admin.") {
		t.Error("a User does not read how to get a file back")
	}
	if b := hstGetAdmin(t, e, "/runs").Body.String(); strings.Contains(b, "ask the Admin.") {
		t.Error("the Admin reads the line for a User")
	}
}

// F11: the done line of Users names the person.
func TestRV_UsersDoneNamesPerson(t *testing.T) {
	for done, want := range map[string]string{
		"added":   "AAM Backup added Ravi. Ravi must change the password at the first login.",
		"renamed": "AAM Backup changed the name to Ravi.",
		"reset":   "AAM Backup set the new password for Ravi. Ravi must change it at the next login.",
		"removed": "AAM Backup removed Ravi.",
	} {
		if got := userNotice(done, "Ravi"); got != want {
			t.Errorf("%s: %q, want %q", done, got, want)
		}
		if userNotice(done, "") == "" {
			t.Errorf("%s: no line without a name", done)
		}
	}
}

// F14: the done line of Save Appearance sits in the Appearance card.
func TestRV_ThemeNoticeInAppearanceCard(t *testing.T) {
	e := w3RunEnv(t)
	b := hstGet(t, e, "/account?done=theme").Body.String()
	n, a := strings.Index(b, "Saved. AAM Backup shows the pages"), strings.Index(b, `id="appearance-title"`)
	if n < 0 || a < 0 || n < a {
		t.Errorf("notice at %d, Appearance card at %d", n, a)
	}
}

// F19, F20, F22, F23.
func TestRV_SmallTexts(t *testing.T) {
	e := w3RunEnv(t)
	if b := hstGet(t, e, "/nothing-here").Body.String(); strings.Contains(b, "Back To Dashboard") != true {
		t.Error("a logged-in visitor must get the Dashboard link on Page Not Found")
	}
	rec := e.do(t, srvReq{method: http.MethodGet, path: "/nothing-here", sess: srvSessNone})
	if b := rec.Body.String(); !strings.Contains(b, "Go To Log In") {
		t.Errorf("a visitor with no session must get Go To Log In: %s", b)
	}
}

// D1: when every item is closed, the headline does not point at steps that are not shown.
func TestRV_StepsClosedHeadline(t *testing.T) {
	if subStepsClosed == subDoSteps || !strings.HasSuffix(subStepsClosed, ".") {
		t.Errorf("subStepsClosed = %q", subStepsClosed)
	}
}
