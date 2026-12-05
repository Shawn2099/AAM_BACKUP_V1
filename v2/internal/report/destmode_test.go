package report

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

func hasReason(m Model, prefix string) bool {
	for _, r := range m.BadgeReasons {
		if strings.HasPrefix(r, prefix) {
			return true
		}
	}
	return false
}

// P165: the report warns when a destination that is not off has had no finished full check for 14 days.
func TestBuildCheckOverdue(t *testing.T) {
	gen := ist(2026, 11, 23, 8, 0)
	check := func(id int64, ended time.Time, result string) store.Run {
		r := modelRun(id, "scheduled", "FY26-27", "SUCCESS", ended.Add(-time.Hour))
		r.EndedAt = &ended
		r.DetailJSON = `{"full_check":{"ran":true,"result":"` + result + `"}}`
		return r
	}
	cases := []struct {
		name        string
		checks      []store.Run
		installed   time.Time
		firstUpload bool
		want        bool
	}{
		{"checked 13 days ago", []store.Run{check(1, gen.Add(-13*24*time.Hour), "verified")}, gen.Add(-90 * 24 * time.Hour), false, false},
		{"checked 14 days ago", []store.Run{check(1, gen.Add(-14*24*time.Hour), "verified")}, gen.Add(-90 * 24 * time.Hour), false, true},
		{"newer check incomplete, finished one 20 days ago", []store.Run{
			check(2, gen.Add(-1*24*time.Hour), "incomplete"), check(1, gen.Add(-20*24*time.Hour), "differences")}, gen.Add(-90 * 24 * time.Hour), false, true},
		{"never checked, installed 3 days ago", nil, gen.Add(-3 * 24 * time.Hour), false, false},
		{"never checked, installed 30 days ago", nil, gen.Add(-30 * 24 * time.Hour), false, true},
		{"never checked, first upload", nil, gen.Add(-30 * 24 * time.Hour), true, false},
	}
	// A NAS added 5 days ago to a 90-day-old install, first upload done, no check yet: no warning; 15 days: warning.
	for _, days := range []int{5, 15} {
		in := modelHealthy()
		in.InstalledAt = gen.Add(-90 * 24 * time.Hour)
		in.Targets[0].CheckRows = nil
		in.Targets[0].BaselineSince = gen.Add(-time.Duration(days) * 24 * time.Hour)
		if got, want := Build(in).Targets[0].CheckOverdue, days >= 14; got != want {
			t.Fatalf("destination started %d days ago: overdue = %v, want %v", days, got, want)
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			in.InstalledAt = c.installed
			in.Targets[0].CheckRows = c.checks
			in.Targets[0].FirstUpload = c.firstUpload
			m := Build(in)
			if m.Targets[0].CheckOverdue != c.want || hasReason(m, "AAM Backup did not make a full check for 14 days") != c.want {
				t.Fatalf("overdue = %v, reasons %v, want %v", m.Targets[0].CheckOverdue, m.BadgeReasons, c.want)
			}
			if c.want && !c.firstUpload && m.Badge == BadgeProtected {
				t.Fatalf("badge %s with an overdue check", m.Badge)
			}
		})
	}
}

// P165 and P164: off destinations, the manual-only label and open faults reach the model and the mail body.
func TestBuildOffManualAndOpenFaults(t *testing.T) {
	in := modelHealthy()
	in.Targets[0].ManualOnly = true
	since := ist(2026, 11, 10, 9, 30)
	in.OffTargets = []OffTargetInput{{Target: "nas", Since: &since}}
	in.OpenIncidents = []store.Incident{
		modelIncident("WARNING", "locked", "AAM-RUN-05", ist(2026, 11, 19, 2, 0)), // a decision: listed there only
		modelIncident("ACTION", "run_failed", "AAM-CLD-03", ist(2026, 11, 20, 2, 0)),
	}
	m := Build(in)
	if !m.Targets[0].ManualOnly {
		t.Fatal("manual-only lost")
	}
	if len(m.OffTargets) != 1 || m.OffTargets[0].Target != "nas" || m.OffTargets[0].Since == nil {
		t.Fatalf("OffTargets = %+v", m.OffTargets)
	}
	if len(m.OpenFaults) != 1 || m.OpenFaults[0].Class != "run_failed" || len(m.OpenDecisions) != 1 {
		t.Fatalf("OpenFaults = %+v, OpenDecisions = %+v", m.OpenFaults, m.OpenDecisions)
	}
	html, err := RenderHTML(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(manual only)", "Turned off", "is turned off since 2026-11-10 09:30 IST", "Open problems", "AAM-CLD-03"} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML lacks %q", want)
		}
	}
	if _, err := RenderPDF(m); err != nil {
		t.Fatal(err)
	}
}

// P165: LoadInput leaves an off destination out of the targets and reports it with the time the scheduler
// recorded; a manual-only destination stays a target.
func TestLoadInputDestModes(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	cfg := runConfig()
	cfg.Cloud.Schedule = "manual"
	cfg.NAS = &config.NAS{Schedule: "off"}
	since := ist(2026, 11, 10, 9, 30)
	installed := ist(2026, 10, 1, 9, 0)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyInstalledAt, installed); err != nil {
			return err
		}
		return tx.SetJSON(ctx, store.KeyDestModeSince("nas"), store.DestModeSince{Mode: "off", Since: since})
	}); err != nil {
		t.Fatal(err)
	}
	runRow(t, env, "nas", ist(2026, 11, 18, 2, 0), "SUCCESS") // a row of the off destination is not reported

	in, rows, err := LoadInput(ctx, env.DB, cfg, modelPeriod(), "", ist(2026, 11, 23, 8, 0), "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Targets) != 1 || in.Targets[0].Target != "cloud" || !in.Targets[0].ManualOnly {
		t.Fatalf("Targets = %+v", in.Targets)
	}
	if len(in.OffTargets) != 1 || in.OffTargets[0].Target != "nas" || in.OffTargets[0].Since == nil || !in.OffTargets[0].Since.Equal(since) {
		t.Fatalf("OffTargets = %+v", in.OffTargets)
	}
	if !in.InstalledAt.Equal(installed) {
		t.Fatalf("InstalledAt = %v", in.InstalledAt)
	}
	for _, r := range rows {
		if r.Target == "nas" {
			t.Fatalf("CSV rows include the off destination: %+v", r)
		}
	}

	// Off with no recorded time (the service has not ticked since): reported without a date.
	cfg.Cloud.Schedule = "off"
	in, _, err = LoadInput(ctx, env.DB, cfg, modelPeriod(), "", ist(2026, 11, 23, 8, 0), "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Targets) != 0 || len(in.OffTargets) != 2 || in.OffTargets[0].Target != "cloud" || in.OffTargets[0].Since != nil {
		t.Fatalf("all off: Targets %+v OffTargets %+v", in.Targets, in.OffTargets)
	}
}
