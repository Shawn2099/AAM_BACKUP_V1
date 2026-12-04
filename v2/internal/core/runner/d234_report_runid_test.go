package runner_test

// D-234 (M6-C20d, spec 07 s6.14): executeReportRow passes its row's Run id on the context with
// report.WithRunID, so the report mail carries that id (stored as notifications.run_id). The Report
// function here is the real report.Run over the real store and a fake ReportSender.

import (
	"context"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/testsupport/tempenv"
)

// d234Sender is a report.ReportSender that records every mail and reports SENT.
type d234Sender struct {
	mails []notify.ReportMail
}

func (s *d234Sender) SendReport(_ context.Context, m notify.ReportMail) (notify.ReportResult, error) {
	s.mails = append(s.mails, m)
	return notify.ReportResult{Outcome: "SENT"}, nil
}

// d234RunReport runs one weekly_report row in the foreground with report.Run wired as Deps.Report.
func d234RunReport(t *testing.T) (*d234Sender, runner.ForegroundResult, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	sender := &d234Sender{}
	d := auDispDeps(env, &cfg, nil, &fakeNotifier{})
	d.Report = func(ctx context.Context, kind report.Kind, sched time.Time) (string, string, string) {
		return report.RunNoted(ctx, report.Deps{
			Store:      env.DB,
			Config:     func() *config.Config { return &cfg },
			Sender:     sender,
			Env:        notify.URLEnv{},
			Now:        env.Clock.Now,
			AppVersion: "test",
		}, kind, sched)
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	return sender, fg, env
}

// D-234: the report mail of a weekly_report row carries that row's Run id, not 0.
func TestD234_ReportMailCarriesReportRowRunID(t *testing.T) {
	sender, fg, env := d234RunReport(t)

	if len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground rows = %v, want one weekly_report row", fg.RowIDs)
	}
	row, err := env.DB.GetRun(context.Background(), fg.RowIDs[0])
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if len(sender.mails) != 1 {
		t.Fatalf("SendReport calls = %d, want 1", len(sender.mails))
	}
	if got := sender.mails[0].RunID; got != row.ID || got == 0 {
		t.Fatalf("mail RunID = %d, want the report row id %d", got, row.ID)
	}
	if row.Status != string(status.Success) {
		t.Fatalf("row status = %q, want SUCCESS", row.Status)
	}
}
