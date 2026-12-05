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
	"time"

	"aam/internal/buildinfo"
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

func TestU1_CalendarValue(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, buildinfo.IST())
	cases := []struct{ in, want string }{
		{"12-31", "2026-12-31"},
		{"12-05", "2026-12-05"}, // today is inside the range
		{"01-01", "2027-01-01"}, // already past this year: next year
		{"04-30", "2027-04-30"},
		{"2027-02-03", "2027-02-03"}, // a posted calendar value stays as it is
		{"junk", ""},
	}
	for _, tc := range cases {
		if got := calendarValue(tc.in, now); got != tc.want {
			t.Errorf("calendarValue(%q) = %q, want %q", tc.in, got, tc.want)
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
	mustMatch("number with a range", `<input[^>]*type="number"[^>]*name="cloud.max_hours"[^>]*min="1"[^>]*max="23"`)
	mustMatch("retention range", `<input[^>]*type="number"[^>]*name="nas.versions_retention_days"[^>]*min="7"[^>]*max="3650"`)
	mustMatch("time limit nights", `<input[^>]*type="number"[^>]*name="notifications.time_limit_nights"[^>]*value="3"[^>]*min="1"[^>]*max="14"`)
	mustMatch("window start", `<input[^>]*type="time"[^>]*name="window.start"[^>]*value="23:00"[^>]*min="18:00"[^>]*max="23:30"`)
	mustMatch("window end", `<input[^>]*type="time"[^>]*name="window.end"[^>]*value="06:00"[^>]*min="03:00"[^>]*max="07:00"`)
	mustMatch("calendar", `<input[^>]*type="date"[^>]*name="fy.overlap_activate_on"[^>]*value="`+calendarValue("01-01", srvNow.In(buildinfo.IST()))+`" min="2027-01-15" max="2028-01-14"`)
	mustMatch("calendar", `<input[^>]*type="date"[^>]*name="fy.old_year_deadline"`)
	mustMatch("port pick list", `<select[^>]*name="notifications.smtp_port">.*<option value="465">`)
	mustMatch("schedule kind pick list", `<select[^>]*name="cloud.schedule.kind">.*<option value="daily" selected>`)
	mustMatch("schedule day pick list", `<select[^>]*name="cloud.schedule.day">`)
	mustMatch("schedule time", `<input[^>]*type="time"[^>]*name="cloud.schedule.time"[^>]*value="18:00"`)
	mustMatch("nas schedule time", `<input[^>]*type="time"[^>]*name="nas.schedule.time"[^>]*value="20:00"`)
	mustMatch("proxy", `<input[^>]*type="text"[^>]*name="network.proxy"`)
	for _, gone := range []string{"guards.max_delete_files", "guards.max_delete_percent", "guards.min_delete_floor_files", "jobs.weekly_audit", `name="cloud.schedule"`, `name="nas.schedule"`} {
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
	// The proxy needs a restart: its hint says so.
	if !regexp.MustCompile(`(?s)name="network.proxy".*?<p class="hint">[^<]*restart`).MatchString(body) {
		t.Errorf("the proxy field does not say a restart is needed")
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
		"fy.overlap_activate_on", "2027-11-15", // calendar: the year is dropped
		"notifications.time_limit_nights", "5",
		"network.proxy", "http://proxy.example.test:3128",
	)
	shSchedule(f, "cloud.schedule", "weekly sun 22:45") // schedule as three controls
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
		{"number not a number", []string{"cloud.max_hours", "abc"}, "Time limit (hours): must be a whole number"},
		{"number out of range", []string{"cloud.max_hours", "99"}, "Time limit (hours) must be between 1 and 23"},
		{"nights too many", []string{"notifications.time_limit_nights", "15"}, "must be between 1 and 14"},
		{"retention too small", []string{"nas.versions_retention_days", "3"}, "must be between 7 and 3650"},
		{"port not in the list", []string{"notifications.smtp_port", "0"}, "Email server port (SMTP port): choose one from the list"},
		{"window start too early", []string{"window.start", "10:00"}, "must be a time HH:MM from 18:00 to 23:30"},
		{"window end too late", []string{"window.end", "09:00"}, "must be a time HH:MM from 03:00 to 07:00"},
		{"window not a time", []string{"window.start", "late"}, "must be a time. Choose one with the time control"},
		{"calendar not a date", []string{"fy.overlap_activate_on", "soon"}, "must be a date. Choose one in the calendar"},
		{"calendar outside the allowed days", []string{"fy.old_year_deadline", "2027-08-15"}, "must be in 04-02..06-30"},
		{"schedule no kind", []string{"cloud.schedule.kind", ""}, "Backup schedule: choose how often from the list"},
		{"schedule weekly without a day", []string{"nas.schedule.kind", "weekly", "nas.schedule.day", ""}, "Backup schedule: choose a day of the week"},
		{"schedule no time", []string{"cloud.schedule.time", ""}, "Backup schedule: choose a time"},
		{"proxy with a login", []string{"network.proxy", "http://user:pw@proxy.example.test:3128"}, "must be empty or http://host:port"},
		{"proxy not http", []string{"network.proxy", "socks5://proxy.example.test:1080"}, "must be empty or http://host:port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := c14Env(t)
			before := shFile(t, e)
			f := shWith(shForm(e.cur), append([]string{"firm_name", "Renamed Firm"}, tc.kv...)...)
			rec := shSave(t, e, f)
			shWantCode(t, rec, http.StatusUnprocessableEntity)
			// The message sits inside the field's own block, not only at the top.
			blocks := strings.Split(rec.Body.String(), `<div class="field">`)
			if strings.Contains(blocks[0], tc.wantMsg) {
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
	f := shWith(shForm(e.cur), "cloud.schedule.kind", "weekly", "cloud.schedule.day", "", "cloud.schedule.time", "21:15")
	rec := shSave(t, e, f)
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	for _, re := range []string{
		`<select[^>]*name="cloud.schedule.kind">.*?<option value="weekly" selected>`,
		`<input[^>]*name="cloud.schedule.time"[^>]*value="21:15"`,
	} {
		if !regexp.MustCompile(`(?s)` + re).MatchString(body) {
			t.Errorf("the refused page lost the choice: no match for %s", re)
		}
	}
}

// guards.* and jobs.weekly_audit have no control. A posted value is ignored and the file keeps its value; a
// form that changes only those is a no-change save.
func TestU1_DeadKeysIgnored(t *testing.T) {
	e := c14Env(t)
	before := shFile(t, e)
	f := shWith(shForm(e.cur),
		"guards.max_delete_files", "999", "guards.max_delete_percent", "55", "guards.min_delete_floor_files", "77",
		"jobs.weekly_audit", "daily 03:00")
	rec := shSave(t, e, f)
	shWantLoc(t, rec, "/settings?done=nochange")
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed by posted dead keys")
	}

	// Together with a real change the real change is saved and the dead values stay as they were.
	rec = shSave(t, e, shWith(f, "firm_name", "Renamed Firm"))
	shWantLoc(t, rec, "/settings?done=saved")
	c := shLoad(t, e)
	if c.FirmName != "Renamed Firm" {
		t.Errorf("firm name = %q, want Renamed Firm", c.FirmName)
	}
	if c.Guards.MaxDeleteFiles != 500 || c.Guards.MaxDeletePercent.String() != "10" || c.Guards.MinDeleteFloorFiles != 20 || c.Jobs.WeeklyAudit != "" {
		t.Errorf("dead keys changed: guards %+v weekly_audit %q", c.Guards, c.Jobs.WeeklyAudit)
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
	re := regexp.MustCompile(`(?s)name="cloud.schedule.time".*?<p class="note">[^<]*starts outside the night window`)
	if !re.MatchString(body) {
		t.Errorf("no outside-window warning next to the cloud schedule")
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
