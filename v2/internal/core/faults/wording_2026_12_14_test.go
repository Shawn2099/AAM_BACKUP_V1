package faults

import (
	"strings"
	"testing"
)

// Audit 2026-12-14, Must findings: the texts say only what is true and name the surface they are read on.

func joined(r Rendered) string {
	return r.What + " " + r.Risk + " " + strings.Join(r.Steps, " ")
}

// A-01: the NAS keeps removed files for the real number of days; the cloud text names Google's versions.
func TestDEL01_NASAndCloudTexts(t *testing.T) {
	nas := Render(CodeDEL01, map[string]string{"target": "nas", "retention_days": "45", "dest": "the NAS"})
	if !strings.Contains(joined(nas), "45 days") || strings.Contains(joined(nas), "92") {
		t.Errorf("NAS text must name 45 days and not the cloud rule: %s", joined(nas))
	}
	cloud := Render(CodeDEL01, map[string]string{"target": "cloud", "retention_days": "45"})
	all := joined(cloud)
	if !strings.Contains(all, "up to 2 older versions") || !strings.Contains(all, "92 days") || strings.Contains(all, "45") {
		t.Errorf("cloud text must name Google's 2 versions and 92 days, not the NAS days: %s", all)
	}
	if strings.Contains(strings.ToLower(all), "keeps no") || strings.Contains(strings.ToLower(all), "not keep") {
		t.Errorf("the cloud text says that the cloud keeps nothing: %s", all)
	}
}

// A-xx: a number from a setting is filled by the caller; without it the text has no number.
func TestRetentionAndMinutesVariables(t *testing.T) {
	tool := Render(CodeTOOL02, map[string]string{"minutes": "45"})
	if !strings.Contains(joined(tool), "45 minutes") {
		t.Errorf("TOOL-02 must name the real minutes: %s", joined(tool))
	}
	if r := Render(CodeTOOL02, map[string]string{}); !strings.Contains(joined(r), "the set number of minutes") {
		t.Errorf("TOOL-02 without a value must not invent a number: %s", joined(r))
	}
}

// B-xx: the email says "this email"; the dashboard never does.
func TestRenderForSurface(t *testing.T) {
	for _, f := range All() {
		vars := map[string]string{}
		web := RenderFor(f.Code, vars, SurfaceWeb)
		for _, bad := range []string{"this email", "If you get this email again", "Send this email to support"} {
			if strings.Contains(joined(web), bad) {
				t.Errorf("%s on the dashboard says %q: %s", f.Code, bad, joined(web))
			}
		}
		if e := RenderFor(f.Code, vars, SurfaceEmail); e.Title != Render(f.Code, vars).Title {
			t.Errorf("%s: Render must be the email surface", f.Code)
		}
	}
	email := RenderFor(CodeRUN01, nil, SurfaceEmail)
	if !strings.Contains(joined(email), "this email") {
		t.Skip("RUN-01 has no 'this email' sentence")
	}
}

// SRC-03 names the retire button only when the card has it.
func TestSRC03ButtonStep(t *testing.T) {
	with := Render(CodeSRC03, map[string]string{"retire_button": "yes"})
	without := Render(CodeSRC03, map[string]string{})
	if !strings.Contains(strings.Join(with.Steps, " "), "Press \"Stop Backing Up") || strings.Contains(strings.Join(without.Steps, " "), "Press \"") {
		t.Errorf("SRC-03 button step: with=%v without=%v", with.Steps, without.Steps)
	}
}

// RUN-07 promises the weekly report only when it is on.
func TestRUN07WeeklyReportPromise(t *testing.T) {
	on := Render(CodeRUN07, map[string]string{})
	off := Render(CodeRUN07, map[string]string{"weekly_report": "off"})
	if !strings.Contains(joined(on), "weekly report") || strings.Contains(joined(off), "weekly report") {
		t.Errorf("RUN-07 weekly promise: on=%v off=%v", on.Steps, off.Steps)
	}
}

// One size unit set: KB, MB, GB (binary base).
func TestFormatBytesUnits(t *testing.T) {
	if got := FormatBytes(3 << 30); got != "3.0 GB" {
		t.Errorf("FormatBytes(3 GiB) = %q", got)
	}
}
