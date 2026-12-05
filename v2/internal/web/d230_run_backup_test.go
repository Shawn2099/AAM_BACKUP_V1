package web

// D-230 tests: the "Run backup now" buttons of the status page "Run now" section (17 s6.10). One button per
// target that has an enabled backup job row and no QUEUED or RUNNING backup row; the form posts to
// /trigger/backup with the target as a hidden field; the section is hidden when it has no buttons; a
// non-admin session gets the admin-password note. The audit button of the same section is the model
// (m6_deferred_test.go, TestWEB605_TriggerWeeklyAudit). Helpers come from h_status_test.go, h_trigger_test.go
// and h_decisions_test.go; the status page is served by routeTable(d) with the real job table.

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/core/status"
)

// d230Section returns the "Run now" section of the status page body, or "" when the section is absent.
func d230Section(body string) string {
	start := strings.Index(body, `<h2 id="run-title">`)
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</section>")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end]
}

// d230Forms returns the target values of the "Run backup now" forms in body, in page order. It fails the test
// when a /trigger/backup form has no hidden target field or does not carry the button text.
func d230Forms(t *testing.T, body string) []string {
	t.Helper()
	form := regexp.MustCompile(`(?s)<form method="post" action="/trigger/backup"[^>]*>(.*?)</form>`)
	target := regexp.MustCompile(`<input type="hidden" name="target" value="([^"]+)">`)
	var out []string
	for _, m := range form.FindAllStringSubmatch(body, -1) {
		tm := target.FindStringSubmatch(m[1])
		if tm == nil {
			t.Errorf("backup form has no hidden target field: %q", m[1])
			continue
		}
		if !strings.Contains(m[1], "Run backup now") {
			t.Errorf("backup form lacks the Run backup now button: %q", m[1])
		}
		out = append(out, tm[1])
	}
	return out
}

// d230Status fetches /status as the given session and returns the body after a 200.
func d230Status(t *testing.T, e *htE, s hdSess) string {
	t.Helper()
	rec := hdDo(t, e.hdE, s, http.MethodGet, "/status", nil, "")
	shWantCode(t, rec, http.StatusOK)
	return rec.Body.String()
}

// d230Without returns list with drop removed.
func d230Without(list []string, drop string) []string {
	var out []string
	for _, s := range list {
		if s != drop {
			out = append(out, s)
		}
	}
	return out
}

// TestD230_RunBackupNowPerTarget: with cloud and NAS enabled, the admin status page has one "Run backup now"
// form per target, each posting to /trigger/backup with its target, listed before the audit buttons.
func TestD230_RunBackupNowPerTarget(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := htEnv(t, cfg, srvNow)
	body := d230Status(t, e, hdAdmin)

	got := d230Forms(t, body)
	if want := []string{"nas", "cloud"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("backup button targets = %v, want %v", got, want)
	}
	sec := d230Section(body)
	if sec == "" {
		t.Fatal("Run now section missing")
	}
	if !strings.Contains(sec, "Verify now") {
		t.Errorf("Run now section lacks the audit buttons next to the backup buttons")
	}
	if strings.Index(sec, "Run backup now") > strings.Index(sec, "Verify now") {
		t.Errorf("backup buttons are not listed before the audit buttons")
	}
}

// TestD230_BackupNowPostReachesRunner: the button's form values, posted as the page sends them, reach the
// runner as one manual backup request for the target (actor web:admin).
func TestD230_BackupNowPostReachesRunner(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := htEnv(t, cfg, srvNow)
	rec := htPost(t, e, hdAdmin, "/trigger/backup", url.Values{"target": {"nas"}})
	hdWantDone(t, rec, "run_now")
	htWantCall(t, e, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "web:admin"})
}

// TestD230_NoNASNoButtonForNAS: without a [nas] section the backup job row for nas is not enabled, so only
// the cloud button is shown.
func TestD230_NoNASNoButtonForNAS(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := htEnv(t, cfg, srvNow)
	got := d230Forms(t, d230Status(t, e, hdAdmin))
	if len(got) != 1 || got[0] != "cloud" {
		t.Fatalf("backup button targets without NAS = %v, want [cloud]", got)
	}
}

// TestD230_HiddenWhileBackupBusy: a QUEUED or RUNNING backup row hides that target's button only; the other
// target keeps its button. A finished backup row does not hide it, and a busy weekly_audit row does not hide
// the backup button of the same target.
func TestD230_HiddenWhileBackupBusy(t *testing.T) {
	cases := []struct {
		name   string
		row    hstRun
		hidden string // target whose backup button must be gone; "" when none
	}{
		{"QUEUED cloud", hstRun{Job: "backup", Target: "cloud", Status: string(status.Queued)}, "cloud"},
		{"RUNNING nas", hstRun{Job: "backup", Target: "nas", Status: string(status.Running), Phase: "copy"}, "nas"},
		{"SUCCESS cloud is finished", hstRun{Job: "backup", Target: "cloud", Status: string(status.Success), Started: srvNow.Add(-time.Hour)}, ""},
		{"QUEUED weekly_audit cloud", hstRun{Job: "weekly_audit", Target: "cloud", Status: string(status.Queued)}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := hstConfig(t, "fy", true)
			e := htEnv(t, cfg, srvNow)
			hstAddRun(t, e.env, tc.row)
			got := d230Forms(t, d230Status(t, e, hdAdmin))
			want := d230Without([]string{"nas", "cloud"}, tc.hidden)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("backup button targets = %v, want %v", got, want)
			}
		})
	}
}

// TestD230_AdminNoteOnlyForNonAdmin: the "(Log in with the admin password to press these buttons.)" note sits in the Run now section for a
// viewer session and is absent from that section for an admin session.
func TestD230_AdminNoteOnlyForNonAdmin(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := htEnv(t, cfg, srvNow)

	viewer := d230Status(t, e, hdViewer)
	sec := d230Section(viewer)
	if sec == "" {
		t.Fatal("viewer: Run now section missing")
	}
	if !strings.Contains(sec, "(Log in with the admin password to press these buttons.)") {
		t.Errorf("viewer: Run now section lacks the admin-password note")
	}
	if !strings.Contains(sec, "Run backup now") {
		t.Errorf("viewer: Run now section lacks the backup buttons")
	}

	admin := d230Status(t, e, hdAdmin)
	if strings.Contains(d230Section(admin), "(Log in with the admin password to press these buttons.)") {
		t.Errorf("admin: Run now section shows the admin-password note")
	}
}

// TestD230_SectionHiddenWithoutButtons: with no NAS and the only backup target busy, no backup button is
// shown, and the Run now section is not rendered when no audit button is shown either.
func TestD230_SectionHiddenWithoutButtons(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := htEnv(t, cfg, srvNow)
	hstAddRun(t, e.env, hstRun{Job: "backup", Target: "cloud", Status: string(status.Queued)})
	body := d230Status(t, e, hdAdmin)
	if got := d230Forms(t, body); len(got) != 0 {
		t.Errorf("backup buttons = %v, want none", got)
	}
	if strings.Contains(body, "Run backup now") {
		t.Errorf("status page shows Run backup now with no button allowed")
	}
	// The audit button depends on jobs.weekly_audit, which this test does not set. The backup rule is what is
	// checked: the section may hold audit buttons only, and it is absent when there are none.
	sec := d230Section(body)
	if strings.Contains(sec, "Run backup now") {
		t.Errorf("Run now section shows a backup button with no backup button allowed: %q", sec)
	}
	if !strings.Contains(body, "Verify now") && sec != "" {
		t.Errorf("Run now section rendered without any button: %q", sec)
	}
}
