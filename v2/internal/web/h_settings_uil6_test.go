package web

// UI-L6 (UI flow findings 2026-12-04): the settings 422 page listed the bad source folder twice (the warning
// "source.path does not exist now" at the top and the field's own error), and schedule errors with the raw config
// key ("cloud.schedule must match ..."). Each problem is now listed once, in the page's words.

import (
	"html"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"aam/internal/config"
)

// uil6Lines returns the text of every error and note paragraph of a settings page.
func uil6Lines(body string) []string {
	re := regexp.MustCompile(`<p class="(?:error|note)"[^>]*>([^<]*)</p>`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		out = append(out, html.UnescapeString(m[1]))
	}
	return out
}

func uil6Check(t *testing.T, body string, want string) {
	t.Helper()
	lines := uil6Lines(body)
	seen := map[string]bool{}
	found := false
	for _, l := range lines {
		if seen[l] {
			t.Errorf("problem listed twice: %q", l)
		}
		seen[l] = true
		for _, k := range []string{"source.path", "cloud.schedule", "nas.schedule"} {
			if strings.Contains(l, k) {
				t.Errorf("problem shows the raw key %q: %q", k, l)
			}
		}
		if strings.Contains(l, want) {
			found = true
		}
	}
	if !found {
		t.Errorf("no problem line contains %q; lines %q", want, lines)
	}
}

func TestUIL6_SettingsProblemsOnceWithLabels(t *testing.T) {
	t.Run("missing_source_folder", func(t *testing.T) {
		e := c14Env(t)
		rec := shSave(t, e, shWith(shForm(e.cur), "source.path", filepath.Join(t.TempDir(), "no-such-folder")))
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		body := rec.Body.String()
		uil6Check(t, body, "Source folder: this folder does not exist")
		for _, l := range uil6Lines(body) {
			if strings.Contains(l, "does not exist now") {
				t.Errorf("the load warning is repeated above the field error: %q", l)
			}
		}
	})
	t.Run("bad_schedule", func(t *testing.T) {
		e := c14Env(t)
		rec := shSave(t, e, shWith(shForm(e.cur), "cloud.schedule.kind", "bogus"))
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		uil6Check(t, rec.Body.String(), "Backup Schedule: choose how often from the list")
	})
}

// TestUIL6_CollectProblemsWords: the page-level names carry the section, warnings about a field with an error
// are dropped, and identical texts are listed once.
func TestUIL6_CollectProblemsWords(t *testing.T) {
	ps := collectProblems([]config.Problem{
		{Key: "nas.schedule", Code: "schedule_overlap", Severity: config.SevWarning, Msg: "cloud.schedule window overlaps with nas.schedule"},
		{Key: "nas.schedule", Code: "schedule_overlap", Severity: config.SevWarning, Msg: "cloud.schedule window overlaps with nas.schedule"},
		{Key: "source.path", Severity: config.SevWarning, Msg: "source.path does not exist now"},
		{Key: "source.path", Severity: config.SevError, Msg: "Source folder: this folder does not exist."},
		{Key: "cloud.max_hours", Severity: config.SevError, Msg: "cloud.max_hours must be 1..24"},
		{Key: "notifications.alerts", Severity: config.SevError, Msg: "notifications.alerts and notifications.reports cannot both be empty"},
	})
	if len(ps.warnings) != 1 || ps.warnings[0].Text != "NAS > Backup Schedule: The cloud backup and the NAS backup can run at the same time. Change the start time of one of them." || ps.warnings[0].Href != "#field-nas.schedule" {
		t.Errorf("warnings = %v", ps.warnings)
	}
	if got := ps.byKey["cloud.max_hours"]; len(got) != 1 || got[0] != "Time Limit must be 1..24." {
		t.Errorf("cloud.max_hours = %q", got)
	}
	if got := ps.byKey["source.path"]; len(got) != 1 {
		t.Errorf("source.path = %q", got)
	}
	if ps.errorCount != 3 || len(ps.page) != 0 || len(ps.byKey["notifications.alerts"]) != 1 {
		t.Errorf("errorCount %d, page %q", ps.errorCount, ps.page)
	}
}
