package web

// ---------------------------------------------------------------------------
// M5-C14 web tests: the risky-key refusal of POST /settings and the change record of a save
// (17 s6.11 steps 4-5; 01 s6.8). The C12 file h_settings_test.go defers these (its header names them):
//   - WEB-705: a risky key while a backup is RUNNING answers 409 with the HH:MM of its deadline; nothing
//     is saved, not even the non-risky key of the same form (all-or-nothing).
//   - WEB-706: a risky key while only a QUEUED row exists is saved.
//   - WEB-708: each risky key that the web can change is detected (409 while RUNNING, nothing saved).
//   - SET-702 (C14 part): a save writes one config_changes row (actor web:admin, the diff) and a change
//     of cloud.schedule sets schedule_changed_at:backup:cloud to the save time.
// The helpers sh* and hst* of h_settings_test.go and h_status_test.go are reused. The fixtures here
// carry a [nas] table with a UNC path, because the risky NAS keys need one.
// ---------------------------------------------------------------------------

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/status"
	"aam/internal/store"
)

// c14TOML is a valid fy-mode config with the office NAS (UNC path) and cloud. The source folder is a
// fresh temp dir; it is not inside the NAS path, so the validator accepts it.
func c14TOML(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	return fmt.Sprintf(`schema_version = 1
firm_name = "Test Firm"

[source]
mode = "fy"
path = %q

[cloud]
bucket = "test-bucket"
schedule = "daily 18:00"
max_hours = 6

[nas]
path = '\\nas-test\backups\aam'
username = "aam"
schedule = "daily 20:00"
max_hours = 8

[guards]
max_delete_files = 500
max_delete_percent = 10
min_delete_floor_files = 20

[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "a@example.test"
sender = "a@example.test"
alerts = ["ops@example.test"]
`, src)
}

// c14Env is the settings server over c14TOML. The fixture must validate, or a 409 test would pass for
// the wrong reason.
func c14Env(t *testing.T) *shE {
	t.Helper()
	e := shEnv(t, c14TOML(t), srvNow, nil)
	for _, p := range config.Validate(e.cur, config.DefaultEnv()) {
		if p.Severity == config.SevError {
			t.Fatalf("fixture is not valid: %s: %s", p.Key, p.Msg)
		}
	}
	return e
}

// c14Running seeds one RUNNING row of job/target (started one hour ago) with deadline_at five hours
// after srvNow, and returns that deadline.
func c14Running(t *testing.T, e *shE, job, target string) time.Time {
	t.Helper()
	deadline := srvNow.Add(5 * time.Hour)
	id := hstAddRun(t, e.env, hstRun{Job: job, Target: target, Status: string(status.Running),
		Started: srvNow.Add(-time.Hour)})
	hstSQL(t, e.env, `UPDATE runs SET deadline_at = ? WHERE id = ?`, buildinfo.TS(deadline), id)
	return deadline
}

// c14Ist is the HH:MM text of t in IST, as the settings page prints a deadline.
func c14Ist(t time.Time) string {
	return t.In(buildinfo.IST()).Format("15:04")
}

// ---- WEB-705 / WEB-706: the risky key and the heavy job ------------------------------------------------

// WEB-705: a risky key (guards.max_delete_files) while a backup is RUNNING answers 409 with the HH:MM of
// the deadline and the key name. The non-risky firm_name in the same form is not saved either.
func TestWEB705_RiskyKeyWhileRunningIs409(t *testing.T) {
	e := c14Env(t)
	deadline := c14Running(t, e, "backup", "cloud")
	before := shFile(t, e)

	rec := shSave(t, e, shWith(shForm(e.cur), "guards.max_delete_files", "600", "firm_name", "Renamed Firm"))
	shWantCode(t, rec, http.StatusConflict)
	want := "about " + c14Ist(deadline)
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("409 page lacks %q (the HH:MM of deadline_at); body starts %.300q", want, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "guards.max_delete_files") {
		t.Errorf("409 page does not name the risky key guards.max_delete_files")
	}
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed by a refused save (all-or-nothing, 01 s6.8 step 4)")
	}
	if e.sets != 0 {
		t.Errorf("SetConfig called %d times for a refused save, want 0", e.sets)
	}
	if got, _ := shSetting(t, e, store.KeyDBRestoredFrom); got != "" {
		t.Errorf("db_restored_from changed by a refused save: %q", got)
	}
}

// WEB-706: a risky key while only a QUEUED backup row exists is saved (no occurrence has started).
func TestWEB706_RiskyKeyWhileOnlyQueuedIsSaved(t *testing.T) {
	e := c14Env(t)
	hstAddRun(t, e.env, hstRun{Status: string(status.Queued), Sched: srvNow.Add(time.Hour)})

	rec := shSave(t, e, shWith(shForm(e.cur), "guards.max_delete_files", "600"))
	shWantLoc(t, rec, "/settings?done=saved")
	if got := shLoad(t, e).Guards.MaxDeleteFiles; got != 600 {
		t.Errorf("saved guards.max_delete_files = %d, want 600", got)
	}
}

// ---- WEB-708: every risky key the web changes -----------------------------------------------------------

// WEB-708: each risky key is detected: with a RUNNING backup, the save answers 409, names the key, and
// saves nothing. The keys are the editable risky keys of 17 s6.11 (source.path, cloud.bucket,
// cloud.prefix, nas.path, nas.username, the three guards keys). source.mode is not editable on the web
// and the NAS presence cannot change there, so both are outside this list.
func TestWEB708_EachRiskyKeyDetectedWhileRunning(t *testing.T) {
	cases := []struct {
		key, value string
	}{
		{"source.path", t.TempDir()},
		{"cloud.bucket", "other-bucket"},
		{"cloud.prefix", "archive/2027"},
		{"nas.path", `\\nas-test\backups\other`},
		{"nas.username", "aam2"},
		{"guards.max_delete_files", "600"},
		{"guards.max_delete_percent", "12.5"},
		{"guards.min_delete_floor_files", "30"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			e := c14Env(t)
			c14Running(t, e, "backup", "cloud")
			before := shFile(t, e)

			rec := shSave(t, e, shWith(shForm(e.cur), tc.key, tc.value))
			shWantCode(t, rec, http.StatusConflict)
			if !strings.Contains(rec.Body.String(), tc.key) {
				t.Errorf("409 page does not name %s", tc.key)
			}
			if !bytes.Equal(before, shFile(t, e)) {
				t.Errorf("config file changed by a refused save of %s", tc.key)
			}
			if e.sets != 0 {
				t.Errorf("SetConfig called %d times for a refused save of %s, want 0", e.sets, tc.key)
			}
		})
	}
}

// ---- SET-702 (C14 part): the config_changes row and schedule_changed_at --------------------------------

// SET-702 (C14): a save that changes cloud.max_hours writes one config_changes row with actor web:admin
// and the changed key, at the save time; it moves no schedule floor (cloud.max_hours is not a schedule key).
func TestSET702_C14_ConfigChangeRow(t *testing.T) {
	e := c14Env(t)
	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.max_hours", "7"))
	shWantLoc(t, rec, "/settings?done=saved")

	rows, err := e.env.DB.ListConfigChanges(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListConfigChanges: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("config_changes rows = %d after one save, want 1", len(rows))
	}
	row := rows[0]
	if row.Actor != "web:admin" {
		t.Errorf("config_changes actor = %q, want web:admin", row.Actor)
	}
	if !row.At.Equal(srvNow) {
		t.Errorf("config_changes at = %v, want the save time %v", row.At, srvNow)
	}
	if !strings.Contains(row.DiffJSON, "cloud.max_hours") {
		t.Errorf("config_changes diff %q lacks cloud.max_hours", row.DiffJSON)
	}
	if got, err := e.env.DB.GetTime(context.Background(), store.KeyScheduleChangedAt("backup", "cloud")); err != nil || got != nil {
		t.Errorf("schedule_changed_at:backup:cloud = %v (err %v) after a max_hours change, want unset", got, err)
	}
}

// SET-702 (C14): a save that changes cloud.schedule sets schedule_changed_at:backup:cloud to the save
// time, and the config_changes row carries the schedule key.
func TestSET702_C14_ScheduleChangeSetsFloor(t *testing.T) {
	e := c14Env(t)
	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.schedule", "daily 19:00"))
	shWantLoc(t, rec, "/settings?done=saved")

	got, err := e.env.DB.GetTime(context.Background(), store.KeyScheduleChangedAt("backup", "cloud"))
	if err != nil || got == nil || !got.Equal(srvNow) {
		t.Errorf("schedule_changed_at:backup:cloud = %v (err %v), want the save time %v", got, err, srvNow)
	}
	rows, err := e.env.DB.ListConfigChanges(context.Background(), 10)
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].DiffJSON, "cloud.schedule") {
		t.Errorf("config_changes after a schedule change = %d rows (err %v), want one row naming cloud.schedule",
			len(rows), err)
	}
}
