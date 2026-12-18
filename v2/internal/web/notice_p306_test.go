package web

import (
	"slices"
	"testing"
	"time"

	"aam/internal/core/faults"
)

// P306 (2.1.2): the notice faults of the catalog. A notice is raised about a backup that did copy the files;
// it asks the person to check something. A change to this list changes the dashboard and `aam status`
// answers, so it is a decision, not a side effect.
func TestP306NoticeFaults(t *testing.T) {
	var got []string
	for _, f := range faults.All() {
		if f.Notice {
			got = append(got, f.Code)
		}
	}
	want := []string{faults.CodeDEL01, faults.CodeCHK01}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("notice faults = %v, want %v", got, want)
	}
}

// P306: with a good backup, an open notice incident makes the row amber ("needs your attention"); a real
// action item (LCK-01, AUD-01) still makes it red. SRC-05 (source drive changed) stays red:
// its step "contact support before the next backup" is a real risk.
func TestP306NoticeIncidentIsAmber(t *testing.T) {
	const (
		amberOnly = "Yes, but something needs your attention. Read the rows below."
		anyRed    = "No. You must do something. Read the rows below."
	)
	cases := []struct {
		code, class, target, fy string
		want                    string
		colour                  Colour
	}{
		{faults.CodeDEL01, "deletion", "cloud", vwFY, amberOnly, ColourAmber},
		{faults.CodeCHK01, "run_failed", "cloud", vwFY, amberOnly, ColourAmber},
		{faults.CodeSRC05, "serial", "", "", anyRed, ColourRed}, // owner call: "contact support before the next backup" is a real risk, so red
		{faults.CodeLCK01, "locked", "cloud", vwFY, anyRed, ColourRed},
		{faults.CodeAUD01, "audit", "cloud", vwFY, anyRed, ColourRed},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			env := vwSetup(t, vwNow)
			attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
			attIncident(t, env, attInc(c.class, "ACTION", c.code, c.target, c.fy, ""))
			h := vwHero(t, env, vwNow, vwTargets())
			if h.Overall != c.want {
				t.Errorf("overall = %q, want %q", h.Overall, c.want)
			}
			worst := ColourGreen
			for _, r := range h.Rows {
				worst = worseColour(worst, r.Colour)
			}
			if worst != c.colour {
				t.Errorf("worst row colour = %s, want %s (rows %+v)", worst, c.colour, h.Rows)
			}
		})
	}
}
