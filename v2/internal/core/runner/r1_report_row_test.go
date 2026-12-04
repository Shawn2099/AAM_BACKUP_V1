package runner_test

// 2.1 wave 1, coordinator lines for R1 through the real runReportRow: #78 (a report whose period ended before the
// install ends SUCCESS with status reason not_installed) and #56 (a report whose mail failed is tried again).

import (
	"context"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// #78: the real report.RunNoted over a store whose install is after the report's period: the row ends SUCCESS with
// status reason not_installed (the label the run page and `aam run` print), and no mail is sent.
func TestR1_78_ReportRowStoresNotInstalled(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyInstalledAt, env.Clock.Now().Add(-time.Minute))
	}); err != nil {
		t.Fatal(err)
	}
	cfg := auDispConfig(env)
	sender := &d234Sender{}
	d := auDispDeps(env, &cfg, nil, &fakeNotifier{})
	d.Report = func(ctx context.Context, kind report.Kind, sched time.Time) (string, string, string) {
		return report.RunNoted(ctx, report.Deps{
			Store: env.DB, Config: func() *config.Config { return &cfg }, Sender: sender,
			Env: notify.URLEnv{}, Now: env.Clock.Now, AppVersion: "test",
		}, kind, sched)
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil || len(fg.RowIDs) != 1 || !fg.AllGood {
		t.Fatalf("RunForeground = %+v, %v", fg, err)
	}
	row, err := env.DB.GetRun(ctx, fg.RowIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != string(status.Success) || row.StatusReason == nil || *row.StatusReason != status.ReasonNotInstalled {
		t.Fatalf("row = %s %v, want SUCCESS not_installed", row.Status, row.StatusReason)
	}
	if got := status.Label(status.Status(row.Status), *row.StatusReason, 0); got != "No report: this period ended before AAM was installed" {
		t.Errorf("label = %q", got)
	}
	if len(sender.mails) != 0 {
		t.Errorf("mails = %d, want none before the install", len(sender.mails))
	}
}
