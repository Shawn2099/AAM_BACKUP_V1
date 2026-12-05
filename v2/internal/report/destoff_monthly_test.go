package report

import (
	"context"
	stdhtml "html"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// P183: a row ended because the destination was switched off (MISSED dest_off) is no night and no exception in
// the report, also once the destination is back on; a plain MISSED row still is (control).
func TestBuildLeavesOutDestOffRows(t *testing.T) {
	skipped := modelRun(2, "manual", "FY26-27", "MISSED", ist(2026, 11, 19, 10, 0))
	reason := "dest_off"
	skipped.StatusReason = &reason
	in := modelHealthy()
	in.Targets[0].BackupRows = append(in.Targets[0].BackupRows, skipped)
	m := Build(in)
	if got := m.Targets[0]; got.NightsTotal != 1 || got.NightsGood != 1 || len(m.Exceptions) != 0 {
		t.Fatalf("with a dest_off row: nights %d/%d, exceptions %+v", got.NightsGood, got.NightsTotal, m.Exceptions)
	}

	gap := skipped
	gap.StatusReason = nil
	in = modelHealthy()
	in.Targets[0].BackupRows = append(in.Targets[0].BackupRows, gap)
	if m := Build(in); len(m.Exceptions) == 0 {
		t.Fatal("control: a plain MISSED row must be an exception")
	}
}

// P183: the monthly report carries the same destination lines as the weekly one: "turned off since" for an off
// destination and the warning for a destination with no finished full check for 14 days (P165). Both reports
// are built through Run from the same store.
func TestMonthlyReportHasDestModeLines(t *testing.T) {
	cases := []struct {
		kind  Kind
		sched string
	}{
		{KindWeekly, "2026-11-23"},
		{KindMonthly, "2026-12-01"},
	}
	want := []string{
		"is turned off since 2026-11-10 09:30 IST. AAM Backup does not make backups or checks.",
		"AAM Backup did not make a full check for 14 days or more: ",
	}
	for _, c := range cases {
		t.Run(string(c.kind), func(t *testing.T) {
			env := tempenv.New(t, tempenv.Options{})
			ctx := context.Background()
			cfg := runConfig()
			cfg.NAS = &config.NAS{Schedule: "off"}
			if err := env.DB.Write(ctx, func(tx *store.Tx) error {
				if err := tx.SetTime(ctx, store.KeyInstalledAt, ist(2026, 10, 1, 9, 0)); err != nil {
					return err
				}
				return tx.SetJSON(ctx, store.KeyDestModeSince("nas"), store.DestModeSince{Mode: "off", Since: ist(2026, 11, 10, 9, 30)})
			}); err != nil {
				t.Fatal(err)
			}
			runRow(t, env, "cloud", ist(2026, 11, 18, 18, 0), "SUCCESS") // backed up, never fully checked
			s := runSentSender()
			sched := ist(2026, 11, 23, 8, 0)
			if c.kind == KindMonthly {
				sched = ist(2026, 12, 1, 8, 30)
			}
			if st, fault := Run(ctx, runDeps(env, cfg, s), c.kind, sched); st != "SUCCESS" {
				t.Fatalf("Run = (%q, %q)", st, fault)
			}
			body := stdhtml.UnescapeString(runOneMail(t, s).HTML)
			for _, w := range want {
				if !strings.Contains(body, w) {
					t.Errorf("%s report lacks %q", c.kind, w)
				}
			}
		})
	}
}
