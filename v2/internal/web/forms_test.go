package web

// Forms: a wrong value saves nothing, shows a summary and a sentence at the field, keeps what was typed, and never
// shows the text of an internal error. A good value lands in the settings file and in the live settings.

import (
	"html"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/password"
)

var formsRaw = regexp.MustCompile(`strconv\.|invalid syntax|password: |secrets: |config: |toml: |parsing "`)

func TestSettingsBoundaryValues(t *testing.T) {
	cases := []struct{ key, bad, good string }{
		{"cloud.max_hours", "0", "1"},
		{"cloud.max_hours", "abc", "5"},
		{"cloud.max_hours", "-1", "9"},
		{"jobs.audit_max_hours", "99999999999999999999", "7"},
		{"notifications.smtp_port", "70000", "465"},
		{"notifications.time_limit_nights", "x", "4"},
		{"notifications.alerts", "not-an-address", "a@example.com"},
		{"window.start", "25:00", "21:00"},
		{"dashboard.listen", "nonsense", "127.0.0.1:9443"},
		{"network.proxy", "ftp://x", "http://10.0.0.1:8080"},
		{"source.path", `Z:\no\such\folder`, ""},
		{"firm_name", "", "New Firm Name"},
	}
	for _, c := range cases {
		t.Run(c.key+"="+c.bad, func(t *testing.T) {
			cfg, _ := hstConfig(t, "fy", false)
			e := shEnv(t, cfg, srvNow, nil)
			before, err := os.ReadFile(e.env.Paths.Config())
			if err != nil {
				t.Fatal(err)
			}
			form := shForm(e.cur)
			form.Set(c.key, c.bad)
			rec := shSave(t, e, form)
			body := rec.Body.String()
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status %d, want 422", rec.Code)
			}
			if after, _ := os.ReadFile(e.env.Paths.Config()); string(after) != string(before) || e.sets != 0 {
				t.Error("a refused form changed the settings")
			}
			if !strings.Contains(body, "AAM Backup saved nothing. Correct the settings in the list below.") {
				t.Error("no summary at the top")
			}
			if !strings.Contains(body, "Look At These Settings") || !strings.Contains(body, `<a href="#field-`+c.key+`">`) {
				t.Errorf("no link to the field %s in the list of problems", c.key)
			}
			if m := formsRaw.FindString(html.UnescapeString(body)); m != "" {
				t.Errorf("the page shows internal error text %q", m)
			}
			if c.bad != "" && !strings.Contains(body, html.EscapeString(c.bad)) && !strings.Contains(c.key, "window") {
				t.Errorf("the typed value %q is gone", c.bad)
			}
			// An error inside a closed fold-out would be out of sight: its fold-out is open.
			if c.key == "cloud.max_hours" {
				i := strings.Index(body, `name="cloud.max_hours"`)
				if d := strings.LastIndex(body[:i], "<details"); d < 0 || !strings.HasPrefix(body[d:], "<details open>") {
					t.Error("the Advanced Settings with the error are closed")
				}
			}
			if c.good == "" {
				return
			}
			form.Set(c.key, c.good)
			ok := shSave(t, e, form)
			if ok.Code != http.StatusSeeOther {
				t.Fatalf("good value %q: status %d: %s", c.good, ok.Code, ok.Body.String())
			}
			saved, _ := os.ReadFile(e.env.Paths.Config())
			if !strings.Contains(string(saved), c.good) || e.sets != 1 {
				t.Errorf("%q is not in the settings file, or the live settings did not change", c.good)
			}
		})
	}
}

func TestPasswordWordsAreSentences(t *testing.T) {
	for _, err := range []error{password.ErrTooShort, password.ErrTooLong, password.ErrControlChar,
		password.ErrNameLength, password.ErrNameChars, password.ErrPasswordIsName, os.ErrClosed} {
		got := passwordWords(err)
		if formsRaw.MatchString(got) || !strings.HasSuffix(got, ".") && !strings.HasSuffix(got, "'") {
			t.Errorf("%v: %q", err, got)
		}
	}
}

// A Settings warning shows no error text of Windows and no semicolon.
func TestSettingsWarningsArePlain(t *testing.T) {
	ps := collectProblems([]config.Problem{
		{Key: "source.path", Code: "path_missing", Severity: config.SevWarning,
			Msg: "source.path check failed: CreateFile D:\\Accounts: The device is not ready."},
		{Key: "cloud.schedule", Code: "outside_window", Severity: config.SevWarning,
			Msg: "cloud.schedule starts outside the night window (23:00 to 06:00); the backup gets time only until the window ends"},
	})
	all := ""
	for _, w := range ps.warnings {
		all += " " + w.Text
	}
	if !strings.Contains(all, "cannot open the source folder now") || !strings.Contains(all, "It can run only until the night window ends.") ||
		!strings.Contains(all, "(23:00 to 06:00)") || strings.Contains(all, "CreateFile") || strings.Contains(all, ";") {
		t.Errorf("warnings = %q", all)
	}
}
