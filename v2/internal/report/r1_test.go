package report

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// Tests of 2.1 package R1: #42 (a MISSED year is not a good night), #45 (report badge classes), #56 (mail retry
// rules), #78 (report note before the install), #80 L1 (an installed_at in the future).

// TestR1_42_MissedYearIsNotAGoodNight: one year of an occurrence ended MISSED (no time left), the other is good.
func TestR1_42_MissedYearIsNotAGoodNight(t *testing.T) {
	sched := ist(2026, 11, 18, 23, 0)
	cases := []struct {
		name        string
		rows        []store.Run
		total, good int
	}{
		{"older year good, newer year MISSED", []store.Run{
			modelRun(1, "scheduled", "FY25-26", "SUCCESS", sched),
			modelRun(2, "scheduled", "FY26-27", "MISSED", sched),
		}, 1, 0},
		{"older year MISSED, newer year good", []store.Run{
			modelRun(1, "scheduled", "FY25-26", "MISSED", sched),
			modelRun(2, "scheduled", "FY26-27", "SUCCESS", sched),
		}, 1, 0},
		{"both years good stays good", []store.Run{
			modelRun(1, "scheduled", "FY25-26", "SUCCESS", sched),
			modelRun(2, "scheduled", "FY26-27", "SUCCESS", sched),
		}, 1, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checkNights(t, modelNightsOf(t, c.rows...), c.total, c.good)
		})
	}
	t.Run("the night reads as missed in the timeline label", func(t *testing.T) {
		g := buildNights([]store.Run{
			modelRun(1, "scheduled", "FY25-26", "SUCCESS", sched),
			modelRun(2, "scheduled", "FY26-27", "MISSED", sched),
		})
		if len(g) != 1 || !strings.HasPrefix(g[0].label, "Did not run") {
			t.Fatalf("groups = %+v, want one night labelled Did not run", g)
		}
	})
}

// TestR1_42_RunWithMissedYearIsNotProtected goes through the real Run: store rows, LoadInput, Build, mail.
func TestR1_42_RunWithMissedYearIsNotProtected(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	sched := ist(2026, 11, 18, 23, 0)
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		for i, c := range []struct{ fy, st, reason string }{{"FY25-26", "SUCCESS", ""}, {"FY26-27", "MISSED", "budget"}} {
			nr := store.NewRun{Job: "backup", Target: "cloud", FY: c.fy, PassOrder: i + 1, Trigger: "scheduled",
				ScheduledFor: sched, Status: c.st, AppVersion: runVersion, DetailJSON: "{}", EndedAt: &sched}
			if c.reason != "" {
				r := c.reason
				nr.StatusReason = &r
			}
			if _, err := tx.InsertRun(ctx, nr); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s := runSentSender()
	if st, fault := Run(ctx, runDeps(env, runConfig(), s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q)", st, fault)
	}
	m := runOneMail(t, s)
	if !strings.Contains(m.HTML, "At Risk") || !strings.Contains(m.HTML, "Cloud: 1 of 1 night was not good") {
		t.Errorf("subject %q: a night with a MISSED year must be AT RISK, not good", m.Subject)
	}
}

// TestR1_43_MondayNightIsInTheNextReport: through Run, a Monday 23:00 night appears in the report of the
// following Monday and not in the report made on that Monday.
func TestR1_43_MondayNightIsInTheNextReport(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	night := runRow(t, env, "cloud", ist(2026, 11, 23, 23, 0), "SUCCESS")
	for _, c := range []struct {
		report time.Time
		want   bool
	}{{ist(2026, 11, 23, 8, 0), false}, {ist(2026, 11, 30, 8, 0), true}} {
		s := runSentSender()
		d := runDeps(env, runConfig(), s)
		d.Now = func() time.Time { return c.report.Add(time.Hour) }
		if st, _ := Run(context.Background(), d, KindWeekly, c.report); st != "SUCCESS" {
			t.Fatalf("Run %s = %s", c.report, st)
		}
		ids := runCSVRunIDs(runCSVRecords(t, runCSVBody(t, runOneMail(t, s))))
		got := len(ids) == 1 && ids[0] == runIDStr(night)[0]
		if got != c.want {
			t.Errorf("report of %s lists the Monday 23:00 night = %v, want %v (ids %v)", c.report.Format("2006-01-02"), got, c.want, ids)
		}
	}
}

// TestR1_45_CriticalReportOnlyClassesMoveTheBadge: serial, snapshot and deletion ACTION incidents are AT RISK.
func TestR1_45_CriticalReportOnlyClassesMoveTheBadge(t *testing.T) {
	for _, class := range []string{"serial", "snapshot", "deletion"} {
		t.Run(class, func(t *testing.T) {
			in := modelHealthy()
			in.OpenIncidents = []store.Incident{modelIncident("ACTION", class, "AAM-X-01", ist(2026, 11, 20, 9, 0))}
			if m := Build(in); m.Badge != BadgeAtRisk {
				t.Errorf("badge = %s, want %s", m.Badge, BadgeAtRisk)
			}
		})
	}
	t.Run("healthy stays protected", func(t *testing.T) {
		if m := Build(modelHealthy()); m.Badge != BadgeProtected {
			t.Errorf("badge = %s", m.Badge)
		}
	})
}

// TestR1_56_MailRetryRules is the table of the retry decision.
func TestR1_56_MailRetryRules(t *testing.T) {
	now := ist(2026, 12, 7, 8, 0)
	cases := []struct {
		name  string
		code  string
		tries int
		want  bool
	}{
		{"MAIL-02 first failure", faults.CodeMAIL02, 1, true},
		{"MAIL-01 first failure", faults.CodeMAIL01, 1, true},
		{"MAIL-02 fifth failure", faults.CodeMAIL02, 5, true},
		{"MAIL-02 sixth failure ends", faults.CodeMAIL02, 6, false},
		{"SYS-13 is not retried", faults.CodeSYS13, 1, false},
		{"empty code is not retried", "", 1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			at, ok := NextMailTry(c.code, c.tries, now)
			if ok != c.want {
				t.Fatalf("ok = %v, want %v", ok, c.want)
			}
			if ok && !at.Equal(now.Add(30*time.Minute)) {
				t.Errorf("next try %s, want 30 minutes later", at)
			}
		})
	}
}

// TestR1_78_NoteBeforeTheInstall: Run says why no mail was sent. RunNoted returns the note; Run is unchanged.
func TestR1_78_NoteBeforeTheInstall(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	uim1SetInstalled(t, env, ist(2026, 11, 24, 7, 40))
	s := runSentSender()
	d := runDeps(env, runConfig(), s)
	st, fault, note := RunNoted(context.Background(), d, KindWeekly, runNow)
	if st != "SUCCESS" || fault != "" || note != "not_installed" {
		t.Fatalf("RunNoted = (%q, %q, %q), want SUCCESS, no fault, not_installed", st, fault, note)
	}
	if len(s.mails) != 0 {
		t.Fatalf("a mail was sent before the install")
	}
	// A period after the install sends a mail and has no note.
	env2 := tempenv.New(t, tempenv.Options{})
	uim1SetInstalled(t, env2, ist(2026, 11, 20, 9, 0))
	s2 := runSentSender()
	if _, _, note := RunNoted(context.Background(), runDeps(env2, runConfig(), s2), KindWeekly, runNow); note != "" {
		t.Errorf("note after the install = %q, want none", note)
	}
	runOneMail(t, s2)
}

// TestR1_80_FutureInstalledAtIsIgnored: an installed_at after now must not turn the period into "not installed".
func TestR1_80_FutureInstalledAtIsIgnored(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	uim1SetInstalled(t, env, runNow.Add(48*time.Hour))
	s := runSentSender()
	st, fault, note := RunNoted(context.Background(), runDeps(env, runConfig(), s), KindWeekly, runNow)
	if st != "SUCCESS" || fault != "" || note != "" {
		t.Fatalf("RunNoted = (%q, %q, %q)", st, fault, note)
	}
	runOneMail(t, s) // the report was built and sent
	in, _, err := LoadInput(context.Background(), env.DB, runConfig(), weeklyPeriodFor(runNow), "", runNow, runVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !in.InstalledAt.IsZero() {
		t.Errorf("InstalledAt = %s, want zero (future value ignored)", in.InstalledAt)
	}
}

// #36, report line: the newest finished current-year night that found its folder empty (SUCCESS nothing_to_do) adds
// the status page's amber text for that destination as an ATTENTION reason. A later night with files clears it; an
// older year that is empty, or an empty night followed by a good one, does not count.
func TestR1_36_EmptyCurrentYearReportLine(t *testing.T) {
	empty := func(id int64, fy string, sched time.Time) store.Run {
		r := modelRun(id, "scheduled", fy, "SUCCESS", sched)
		reason := "nothing_to_do"
		r.StatusReason = &reason
		return r
	}
	n1, n2 := ist(2026, 11, 18, 23, 0), ist(2026, 11, 19, 23, 0)
	text := modelTargetLabel() + ": " + status.EmptyYearText("FY26-27")
	cases := []struct {
		name string
		rows []store.Run
		want bool
	}{
		{"newest current-year night empty", []store.Run{modelRun(1, "scheduled", "FY26-27", "SUCCESS", n1), empty(2, "FY26-27", n2)}, true},
		{"empty, then a night with files", []store.Run{empty(1, "FY26-27", n1), modelRun(2, "scheduled", "FY26-27", "SUCCESS", n2)}, false},
		{"only an older year empty", []store.Run{empty(1, "FY25-26", n1), modelRun(2, "scheduled", "FY26-27", "SUCCESS", n1)}, false},
		{"whole-drive row (no year) empty", []store.Run{empty(1, "", n1)}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			in.Targets[0].BackupRows = c.rows
			m := Build(in)
			got := false
			for _, r := range m.BadgeReasons {
				if r == text {
					got = true
				}
			}
			if got != c.want {
				t.Fatalf("reason %q present = %v, want %v (reasons %q)", text, got, c.want, m.BadgeReasons)
			}
			if c.want && m.Badge != BadgeAttentionNeeded {
				t.Errorf("badge = %s, want %s", m.Badge, BadgeAttentionNeeded)
			}
		})
	}
}

func modelTargetLabel() string { return faults.TargetPhrase(modelTarget) }

// TestR1_36_RunShowsEmptyCurrentYear goes through the real Run: a stored SUCCESS nothing_to_do row of the current
// year makes the report ATTENTION NEEDED with the status page's text in the mail.
func TestR1_36_RunShowsEmptyCurrentYear(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	sched := ist(2026, 11, 18, 23, 0)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		reason := "nothing_to_do"
		_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: sched, Status: "SUCCESS", StatusReason: &reason, AppVersion: runVersion, DetailJSON: "{}", EndedAt: &sched})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := runSentSender()
	if st, fault := Run(ctx, runDeps(env, runConfig(), s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q)", st, fault)
	}
	m := runOneMail(t, s)
	if !strings.Contains(m.HTML, "Needs Attention") || !strings.Contains(m.HTML, "Nothing to back up yet. The folder FY26-27 is empty.") {
		t.Errorf("subject %q: an empty current-year folder must show ATTENTION NEEDED with the empty-year text", m.Subject)
	}
}

// #98, report line in whole-folder mode: the newest finished whole-folder night (no year) that found the source and
// the destination empty adds the status page's amber text, which names no year. In fy mode a row with no year is
// not the current year and adds nothing (the case above).
func TestR1_98_WholeFolderEmptySourceReportLine(t *testing.T) {
	empty := func(id int64, fy string, sched time.Time) store.Run {
		r := modelRun(id, "scheduled", fy, "SUCCESS", sched)
		reason := "nothing_to_do"
		r.StatusReason = &reason
		return r
	}
	n1, n2 := ist(2026, 11, 18, 23, 0), ist(2026, 11, 19, 23, 0)
	text := modelTargetLabel() + ": " + status.EmptyYearText("")
	cases := []struct {
		name string
		rows []store.Run
		want bool
	}{
		{"newest whole-folder night empty", []store.Run{modelRun(1, "scheduled", "", "SUCCESS", n1), empty(2, "", n2)}, true},
		{"empty, then a night with files", []store.Run{empty(1, "", n1), modelRun(2, "scheduled", "", "SUCCESS", n2)}, false},
		{"a leftover year row empty is not the whole folder", []store.Run{modelRun(1, "scheduled", "", "SUCCESS", n1), empty(2, "FY26-27", n2)}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			in.WholeFolder = true
			in.Targets[0].BackupRows = c.rows
			m := Build(in)
			got := false
			for _, r := range m.BadgeReasons {
				if r == text {
					got = true
				}
			}
			if got != c.want {
				t.Fatalf("reason %q present = %v, want %v (reasons %q)", text, got, c.want, m.BadgeReasons)
			}
		})
	}
}

// #98 through the real Run: in whole-folder mode a stored SUCCESS nothing_to_do row with no year makes the report
// ATTENTION NEEDED with the source-folder text (LoadInput passes the mode from the settings).
func TestR1_98_RunShowsWholeFolderEmptySource(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	sched := ist(2026, 11, 18, 23, 0)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		reason := "nothing_to_do"
		_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "", PassOrder: 0, Trigger: "scheduled",
			ScheduledFor: sched, Status: "SUCCESS", StatusReason: &reason, AppVersion: runVersion, DetailJSON: "{}", EndedAt: &sched})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cfg := runConfig()
	cfg.Source.Mode = "whole_drive"
	s := runSentSender()
	if st, fault := Run(ctx, runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q)", st, fault)
	}
	m := runOneMail(t, s)
	if !strings.Contains(m.HTML, "Needs Attention") || !strings.Contains(m.HTML, "Nothing to back up yet. The source folder is empty.") {
		t.Errorf("subject %q: an empty whole-folder source must show ATTENTION NEEDED with the source-folder text", m.Subject)
	}
}
