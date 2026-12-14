package web

// 2.1 wave 2 U1 (B3, B5, B7, B10, B11, B12): the guided settings page. Every field is a control that cannot hold a
// wrong kind of value (number with a range, pick list, time, calendar, a schedule as three controls); the server
// checks every value again, shows a plain message next to the field and saves nothing when one field is bad. The
// dashboard allows no script, so all of this is plain form controls.

import (
	"bytes"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestU1_ComposeSchedule(t *testing.T) {
	cases := []struct {
		name, kind, day, tm, want, wantErr string
	}{
		{"daily", "daily", "", "23:00", "daily 23:00", ""},
		{"daily ignores a day", "daily", "mon", "07:05", "daily 07:05", ""},
		{"weekly", "weekly", "mon", "22:30", "weekly mon 22:30", ""},
		{"monthly", "monthly", "5", "23:00", "monthly 5 23:00", ""},
		{"monthly 28", "monthly", "28", "00:00", "monthly 28 00:00", ""},
		{"manual ignores day and time", "manual", "mon", "zz", "manual", ""},
		{"off", "off", "", "", "off", ""},
		{"no kind", "", "", "23:00", "", "choose how often"},
		{"unknown kind", "hourly", "", "23:00", "", "choose how often"},
		{"no time", "daily", "", "", "", "choose a time"},
		{"bad time", "daily", "", "25:00", "", "choose a time"},
		{"weekly without a day", "weekly", "", "23:00", "", "choose a day of the week"},
		{"weekly with a month day", "weekly", "5", "23:00", "", "choose a day of the week"},
		{"monthly with a weekday", "monthly", "mon", "23:00", "", "choose a day of the month"},
		{"monthly 29", "monthly", "29", "23:00", "", "choose a day of the month"},
		{"monthly 0", "monthly", "0", "23:00", "", "choose a day of the month"},
		{"monthly leading zero", "monthly", "05", "23:00", "", "choose a day of the month"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := composeSchedule(tc.kind, tc.day, tc.tm)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("composeSchedule(%q,%q,%q) error = %v, want one with %q", tc.kind, tc.day, tc.tm, err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("composeSchedule(%q,%q,%q) = %q, %v; want %q", tc.kind, tc.day, tc.tm, got, err, tc.want)
			}
		})
	}
}

// The three controls of a stored schedule compose back to the same text.
func TestU1_SplitScheduleRoundTrip(t *testing.T) {
	for _, s := range []string{"daily 23:00", "weekly sun 01:15", "monthly 28 06:00", "manual", "off"} {
		k, d, tm := splitSchedule(s)
		got, err := composeSchedule(k, d, tm)
		if err != nil || got != s {
			t.Errorf("split then compose of %q = %q, %v", s, got, err)
		}
	}
	if k, _, _ := splitSchedule("nonsense"); k != "" {
		t.Errorf("a text that is not a schedule gives kind %q, want empty (the page shows Choose)", k)
	}
}

// P286: a date is a pick list of every allowed month and day, with no year and no 29 February.
func TestU1_DateOptions(t *testing.T) {
	o := overlapDateOptions
	if len(o) != 182 || o[0].Value != "10-01" || o[len(o)-1].Value != "03-31" {
		t.Fatalf("overlap list has %d entries, first %v, last %v; want 182 from 10-01 to 03-31", len(o), o[0], o[len(o)-1])
	}
	for _, e := range o {
		if e.Value == "02-29" {
			t.Errorf("overlap list holds 02-29")
		}
	}
	d := deadlineDateOptions
	if d[0].Value != "04-02" || d[len(d)-1].Value != "06-30" || len(d) != 90 {
		t.Errorf("deadline list = %d entries from %v to %v, want 90 from 04-02 to 06-30", len(d), d[0], d[len(d)-1])
	}
	for _, tc := range []struct{ in, want string }{
		{"2027-11-15", "11-15"}, {"11-15", "11-15"}, {"junk", "junk"},
	} {
		if got := mmddOf(tc.in); got != tc.want {
			t.Errorf("mmddOf(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func u1Page(t *testing.T, e *shE) string {
	t.Helper()
	rec := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings", nil, "")
	shWantCode(t, rec, http.StatusOK)
	return rec.Body.String()
}

// Each field kind is the control the plan names, with its range, and the dead controls are gone.
func TestU1_PageControls(t *testing.T) {
	e := c14Env(t)
	body := u1Page(t, e)
	mustMatch := func(what, re string) {
		t.Helper()
		if !regexp.MustCompile(re).MatchString(body) {
			t.Errorf("%s: no match for %s", what, re)
		}
	}
	mustMatch("hours pick list", `<select[^>]*name="cloud.max_hours">.*?<option value="6" selected>6 Hours</option>`)
	mustMatch("retention pick list", `<select[^>]*name="nas.versions_retention_days">.*?<option value="3650">`)
	mustMatch("time limit nights", `<select[^>]*name="notifications.time_limit_nights">.*?<option value="3" selected>3 Nights</option>`)
	mustMatch("window start", `<select[^>]*name="window.start">.*?<option value="23:00" selected>`)
	mustMatch("window end", `<select[^>]*name="window.end">.*?<option value="06:00" selected>`)
	mustMatch("date pick list", `<select[^>]*name="fy.overlap_activate_on">.*?<option value="01-01" selected>1 January</option>`)
	mustMatch("date pick list", `<select[^>]*name="fy.old_year_deadline">`)
	mustMatch("port pick list", `<select[^>]*name="notifications.smtp_port">.*<option value="465">`)
	mustMatch("schedule kind pick list", `<select[^>]*name="cloud.schedule.kind">.*<option value="daily" selected>`)
	mustMatch("schedule weekday", `<select[^>]*name="cloud.schedule.weekday">`)
	mustMatch("schedule month day", `<select[^>]*name="cloud.schedule.monthday">`)
	mustMatch("schedule hour", `<select[^>]*name="cloud.schedule.hour">.*?<option value="18" selected>`)
	mustMatch("schedule minute", `<select[^>]*name="cloud.schedule.minute">.*?<option value="00" selected>`)
	mustMatch("nas schedule hour", `<select[^>]*name="nas.schedule.hour">.*?<option value="20" selected>`)
	mustMatch("proxy", `<input[^>]*type="text"[^>]*name="network.proxy"`)
	mustMatch("guards", `<select[^>]*name="guards.max_delete_percent">.*?<option value="10" selected>10%</option>`)
	mustMatch("guards files", `<select[^>]*name="guards.max_delete_files">.*?<option value="500" selected>`)
	mustMatch("guards floor", `<select[^>]*name="guards.min_delete_floor_files">.*?<option value="20" selected>`)
	mustMatch("no output minutes", `<select[^>]*name="rclone.no_output_minutes">`)
	mustMatch("support recipients", `<textarea[^>]*name="notifications.support"`)
	for _, gone := range []string{`name="jobs.weekly_audit"`, `name="source.mode"`, `name="schema_version"`, `name="cloud.schedule"`, `name="nas.schedule"`, `name="cloud.schedule.day"`, `name="cloud.schedule.time"`, `type="number"`, `type="date"`, `type="time"`} {
		if strings.Contains(body, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	for _, fieldKey := range []string{"cloud.max_hours", "window.start", "network.proxy", "notifications.time_limit_nights"} {
		re := regexp.MustCompile(`(?s)<label for="f-` + regexp.QuoteMeta(fieldKey) + `">.*?<p class="hint">`)
		if !re.MatchString(body) {
			t.Errorf("no plain hint under %s", fieldKey)
		}
	}
	// The proxy needs a restart: its label carries the small Restart mark, and the long sentence is not repeated
	// under the field (daily-use review W-19).
	if !regexp.MustCompile(`(?s)<label for="f-network.proxy">[^<]*</label> <span class="status-chip field-restart">Restart</span>`).MatchString(body) {
		t.Errorf("the proxy field does not say a restart is needed")
	}
	if strings.Contains(body, "a change works only after you restart AAM Backup") {
		t.Errorf("the restart sentence is still under the fields")
	}
	// No script anywhere (the dashboard CSP allows none).
	if strings.Contains(strings.ToLower(body), "<script") || strings.Contains(strings.ToLower(body), " on") && regexp.MustCompile(`(?i)\son[a-z]+=`).MatchString(body) {
		t.Errorf("the page holds script")
	}
}

// A port that is not 587 or 465 stays visible and selected (the file is never hidden by the page).
func TestU1_OddPortStaysVisible(t *testing.T) {
	opts := optionViews(smtpPortOptions, "2525", true)
	last := opts[len(opts)-1]
	if last.Value != "2525" || !last.Selected || len(opts) != 3 {
		t.Errorf("options = %+v, want 587, 465 and a selected 2525", opts)
	}
}

// Each field kind saves through the handler and the file holds the new value.
func TestU1_SaveEachKind(t *testing.T) {
	e := c14Env(t)
	f := shForm(e.cur)
	f = shWith(f,
		"cloud.max_hours", "7", // number
		"notifications.smtp_port", "465", // pick list
		"window.start", "22:30", "window.end", "05:30", // time
		"fy.overlap_activate_on", "11-15", // date pick list: month and day only
		"notifications.time_limit_nights", "5",
		"network.proxy", "http://proxy.example.test:3128",
	)
	shSchedule(f, "cloud.schedule", "weekly sun 22:45") // schedule as pick lists
	f.Set("nas.schedule.kind", "manual")
	rec := shSave(t, e, f)
	shWantLoc(t, rec, "/settings?done=restart_settings") // the proxy needs a restart
	c := shLoad(t, e)
	if c.Cloud.MaxHours != 7 || c.Notifications.SMTPPort != 465 || c.NightWindow.Start != "22:30" || c.NightWindow.End != "05:30" ||
		c.FY.OverlapActivateOn.String() != "11-15" || c.Notifications.TimeLimitNights != 5 ||
		c.Network.Proxy != "http://proxy.example.test:3128" || c.Cloud.Schedule != "weekly sun 22:45" || c.NAS.Schedule != "manual" {
		t.Errorf("saved config does not hold the new values: %+v / %+v / %+v / %q %q", c.Cloud, c.NightWindow, c.Network, c.Cloud.Schedule, c.NAS.Schedule)
	}
	if e.sets != 1 {
		t.Errorf("SetConfig called %d times, want 1", e.sets)
	}
}

// A bad value of each kind is refused with a plain message next to its field, 422, and nothing is saved, not
// even a good field in the same form.
func TestU1_BadFieldSavesNothing(t *testing.T) {
	cases := []struct {
		name    string
		kv      []string
		wantMsg string // text next to the field
	}{
		{"number not a number", []string{"cloud.max_hours", "abc"}, "Time Limit: must be a whole number"},
		{"number out of range", []string{"cloud.max_hours", "99"}, "Choose from 1 to 23 hours for Time Limit"},
		{"nights too many", []string{"notifications.time_limit_nights", "15"}, "Type a number of nights from 1 to 14"},
		{"retention too small", []string{"nas.versions_retention_days", "3"}, "Type a number of days from 7 to 3650"},
		{"port not in the list", []string{"notifications.smtp_port", "0"}, "Email Server Port (SMTP Port): choose one from the list"},
		{"window start too early", []string{"window.start", "10:00"}, "Choose a time from 18:00 to 23:30"},
		{"window end too late", []string{"window.end", "09:00"}, "Choose a time from 03:00 to 07:00"},
		{"window not a time", []string{"window.start", "late"}, "must be a time. Choose one from the list"},
		{"calendar not a date", []string{"fy.overlap_activate_on", "soon"}, "must be a date. Choose one from the list"},
		{"calendar outside the allowed days", []string{"fy.old_year_deadline", "2027-08-15"}, "Type a date from 2 Apr to 30 Jun"},
		{"schedule no kind", []string{"cloud.schedule.kind", ""}, "Backup Schedule: choose how often from the list"},
		{"schedule weekly without a day", []string{"nas.schedule.kind", "weekly", "nas.schedule.weekday", ""}, "Backup Schedule: choose a day of the week"},
		{"schedule no time", []string{"cloud.schedule.hour", "", "cloud.schedule.minute", ""}, "Backup Schedule: choose a time"},
		{"schedule monthly without a day", []string{"nas.schedule.kind", "monthly", "nas.schedule.monthday", "31"}, "Backup Schedule: choose a day of the month"},
		{"old schedule controls still read", []string{"cloud.schedule.kind", "weekly", "cloud.schedule.day", "", "cloud.schedule.time", "21:00"}, "Backup Schedule: choose a day of the week"},
		{"proxy with a login", []string{"network.proxy", "http://user:pw@proxy.example.test:3128"}, "Type the proxy as http://name:port"},
		{"proxy not http", []string{"network.proxy", "socks5://proxy.example.test:1080"}, "Type the proxy as http://name:port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := c14Env(t)
			before := shFile(t, e)
			f := shWith(shForm(e.cur), append([]string{"firm_name", "Renamed Firm"}, tc.kv...)...)
			rec := shSave(t, e, f)
			shWantCode(t, rec, http.StatusUnprocessableEntity)
			// The message sits inside the field's own block, not only at the top.
			blocks := strings.Split(rec.Body.String(), `<div class="field" id="field-`)
			top := regexp.MustCompile(`(?s)<div class="note look-list">.*?</div>`).ReplaceAllString(blocks[0], "")
			if strings.Contains(top, tc.wantMsg) {
				t.Errorf("message %q is at the top of the page, not next to a field", tc.wantMsg)
			}
			next := false
			for _, b := range blocks[1:] {
				if i := strings.Index(b, "</section>"); i >= 0 {
					b = b[:i]
				}
				next = next || (strings.Contains(b, tc.wantMsg) && strings.Contains(b, `<p class="error" role="alert">`))
			}
			if !next {
				t.Errorf("no message %q next to a field", tc.wantMsg)
			}
			if !bytes.Equal(before, shFile(t, e)) {
				t.Errorf("config file changed by a refused save")
			}
			if e.sets != 0 {
				t.Errorf("SetConfig called %d times for a refused save", e.sets)
			}
			if rows, err := e.env.DB.ListConfigChanges(t.Context(), 10); err != nil || len(rows) != 0 {
				t.Errorf("config_changes rows = %d (err %v), want none", len(rows), err)
			}
		})
	}
}

// After a refused save the page shows what the person chose (the three schedule controls too).
func TestU1_RefusedSaveKeepsChoices(t *testing.T) {
	e := c14Env(t)
	f := shWith(shForm(e.cur), "cloud.schedule.kind", "weekly", "cloud.schedule.weekday", "", "cloud.schedule.hour", "21", "cloud.schedule.minute", "15")
	rec := shSave(t, e, f)
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	for _, re := range []string{
		`<select[^>]*name="cloud.schedule.kind">.*?<option value="weekly" selected>`,
		`<select[^>]*name="cloud.schedule.hour">.*?<option value="21" selected>`,
		`<select[^>]*name="cloud.schedule.minute">.*?<option value="15" selected>`,
	} {
		if !regexp.MustCompile(`(?s)` + re).MatchString(body) {
			t.Errorf("the refused page lost the choice: no match for %s", re)
		}
	}
}

// P286: guards.* have controls and are saved. jobs.weekly_audit and source.mode have none: a posted value is
// ignored (and logged) and the file keeps its value.
func TestU1_DeadKeysIgnored(t *testing.T) {
	e := c14Env(t)
	before := shFile(t, e)
	f := shWith(shForm(e.cur), "jobs.weekly_audit", "daily 03:00", "source.mode", "whole_drive", "schema_version", "7")
	rec := shSave(t, e, f)
	shWantLoc(t, rec, "/settings?done=nochange")
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed by posted dead keys")
	}

	// Guard keys are saved when posted.
	rec = shSave(t, e, shWith(f, "guards.max_delete_files", "1000", "guards.max_delete_percent", "15", "guards.min_delete_floor_files", "50", "rclone.no_output_minutes", "45",
		"notifications.support", "help@example.test\n"))
	shWantLoc(t, rec, "/settings?done=saved")
	c := shLoad(t, e)
	if c.Guards.MaxDeleteFiles != 1000 || c.Guards.MaxDeletePercent.String() != "15" || c.Guards.MinDeleteFloorFiles != 50 || c.Rclone.NoOutputMinutes != 45 ||
		len(c.Notifications.Support) != 1 || c.Notifications.Support[0] != "help@example.test" {
		t.Errorf("guards or support not saved: guards %+v rclone %+v support %v", c.Guards, c.Rclone, c.Notifications.Support)
	}
	if c.Jobs.WeeklyAudit != "" || c.Source.Mode != "fy" || c.SchemaVersion != 1 {
		t.Errorf("dead keys changed: weekly_audit %q mode %q schema %d", c.Jobs.WeeklyAudit, c.Source.Mode, c.SchemaVersion)
	}
	if !strings.Contains(e.logs.String(), "config_field_ignored") {
		t.Errorf("no config_field_ignored log line for a posted dead key")
	}
}

// B7: a backup schedule that starts outside the night window shows its warning next to its own field, and the
// warning goes when the window is moved to cover it.
func TestU1_OutsideWindowWarningNextToField(t *testing.T) {
	e := c14Env(t) // cloud at 18:00 and nas at 20:00, default window 23:00 to 06:00
	body := u1Page(t, e)
	re := regexp.MustCompile(`(?s)name="cloud.schedule.minute".*?<p class="field-flag">`)
	if !re.MatchString(body) {
		t.Errorf("no warning marker next to the cloud schedule")
	}
	if !strings.Contains(body, `<a href="#field-cloud.schedule">Cloud &gt; Backup Schedule: The cloud backup starts outside the night window (23:00 to 06:00). It can run only until the night window ends.</a>`) {
		t.Errorf("no outside-window sentence in Look At These Settings")
	}
	if strings.Count(body, "starts outside the night window") != 2 {
		t.Errorf("the outside-window sentence must show only in the list (cloud and NAS once each)")
	}
	shWantLoc(t, shSave(t, e, shWith(shForm(e.cur), "window.start", "18:00")), "/settings?done=saved")
	if strings.Contains(u1Page(t, e), "starts outside the night window") {
		t.Errorf("the warning is still shown after the window was moved to 18:00")
	}
}

// B10: a key read only at start says so, and the notice after the save carries the Restart button.
func TestU1_RestartNote(t *testing.T) {
	e := c14Env(t)
	shWantLoc(t, shSave(t, e, shWith(shForm(e.cur), "network.proxy", "http://proxy.example.test:3128")), "/settings?done=restart_settings")
	rec := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings?done=restart_settings", nil, "")
	body := rec.Body.String()
	if !regexp.MustCompile(`(?s)class="done".*?<form method="post" action="/settings/restart"`).MatchString(body) {
		t.Errorf("the restart notice has no Restart button")
	}
	// A save that needs no restart carries no button in its notice.
	rec = hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings?done=saved", nil, "")
	if strings.Contains(rec.Body.String(), `class="inline-restart"`) {
		t.Errorf("a plain saved notice offers a restart")
	}
}

// The settings form posts no key of the dead controls and no url-encoded surprise: the same form built the way a
// browser posts it (all controls) round-trips the config unchanged.
func TestU1_FormRoundTripNoChange(t *testing.T) {
	e := c14Env(t)
	rec := shSave(t, e, shForm(e.cur))
	shWantLoc(t, rec, "/settings?done=nochange")
	_ = url.Values{}
}
