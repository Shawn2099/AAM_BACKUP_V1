package runner_test

// 2.1 wave 1, coordinator lines for R1 through the real runReportRow: #78 (a report whose period ended before the
// install ends SUCCESS with status reason not_installed) and #56 (a report whose mail failed is tried again).

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/secrets"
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
	if got := status.Label(status.Status(row.Status), *row.StatusReason, 0); got != "No report. This period ended before AAM Backup was installed" {
		t.Errorf("label = %q", got)
	}
	if len(sender.mails) != 0 {
		t.Errorf("mails = %d, want none before the install", len(sender.mails))
	}
}

// r1Sender is a report.ReportSender whose sends fail (outcome FAILED, which report.Run maps to AAM-MAIL-02) until
// failFirst sends have failed; later sends are SENT.
type r1Sender struct {
	mu        sync.Mutex
	failFirst int
	calls     int
}

func (s *r1Sender) SendReport(context.Context, notify.ReportMail) (notify.ReportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.calls <= s.failFirst {
		return notify.ReportResult{Outcome: "FAILED", SMTPCode: 451}, nil
	}
	return notify.ReportResult{Outcome: "SENT"}, nil
}

func (s *r1Sender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// r1Rig is a runner whose Deps.Report is the real report.RunNoted with sender, and whose notifier is the real one.
func r1Rig(t *testing.T, sender report.ReportSender) (*runner.Runner, *tempenv.Env, *atomic.Int32) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	cfg.Notifications.Alerts = []string{"alerts@example.test"}
	var alerts atomic.Int32
	ntf := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			alerts.Add(1)
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		EventLog: nopEventLog{},
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	d := auDispDeps(env, &cfg, nil, ntf)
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
	return r, env, &alerts
}

// r1ReportRows returns the weekly_report rows in id order.
func r1ReportRows(t *testing.T, env *tempenv.Env, ids ...int64) []store.Run {
	t.Helper()
	var rows []store.Run
	for id := ids[0]; ; id++ {
		row, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			break
		}
		if row.Job == "weekly_report" {
			rows = append(rows, row)
		}
	}
	return rows
}

// r1DriveRetries runs the service's workers and moves the clock to each retry's not_before until want rows of the
// occurrence have ended, or 10 s pass.
func r1DriveRetries(t *testing.T, r *runner.Runner, env *tempenv.Env, first int64, want int) []store.Run {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Run(ctx)
	}()
	defer func() { cancel(); <-done }()
	var rows []store.Run
	for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
		rows = r1ReportRows(t, env, first)
		ended, handled := 0, true
		var next *store.Run
		for i := range rows {
			if status.IsTerminal(status.Status(rows[i].Status)) {
				ended++
				// A FAILED row is marked once notify handled its end (N1); stop the workers only after that.
				if rows[i].Status == string(status.Failed) && !strings.Contains(rows[i].DetailJSON, `"notified":true`) {
					handled = false
				}
			} else if rows[i].Status == string(status.Queued) {
				next = &rows[i]
			}
		}
		if ended >= want && next == nil && handled {
			return rows
		}
		if next != nil && next.NotBefore != nil && env.Clock.Now().Before(*next.NotBefore) {
			env.Clock.Set(*next.NotBefore)
			r.Wake()
		}
	}
	return rows
}

// #56 through the real runReportRow and report.RunNoted: a sender that keeps failing gets six tries, 30 minutes
// apart, each a retry row of the same occurrence; only the last failed try raises the dashboard mail incident.
func TestR1_56_ReportMailRetriedThenIncident(t *testing.T) {
	sender := &r1Sender{failFirst: 100}
	r, env, alerts := r1Rig(t, sender)
	ctx := context.Background()
	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil || len(fg.RowIDs) != 1 || fg.AllGood {
		t.Fatalf("RunForeground = %+v, %v", fg, err)
	}
	if inc, _ := env.DB.OpenIncidents(ctx, nil); len(inc) != 0 {
		t.Fatalf("incident after try 1 of %d: %+v", report.MailRetryMax, inc)
	}
	rows := r1DriveRetries(t, r, env, fg.RowIDs[0], report.MailRetryMax)
	if len(rows) != report.MailRetryMax || sender.count() != report.MailRetryMax {
		t.Fatalf("rows = %d, sends = %d, want %d each", len(rows), sender.count(), report.MailRetryMax)
	}
	for i, rw := range rows {
		if rw.Status != string(status.Failed) || rw.FaultCode == nil || *rw.FaultCode != faults.CodeMAIL02 ||
			!rw.ScheduledFor.Equal(rows[0].ScheduledFor) {
			t.Fatalf("try %d = %s %v sched %s", i+1, rw.Status, rw.FaultCode, rw.ScheduledFor)
		}
		if i == 0 {
			continue
		}
		if rw.Trigger != "retry" || rw.Reason == nil || *rw.Reason != "mail" || rw.NotBefore == nil ||
			!rw.NotBefore.Equal(rows[i-1].EndedAt.Add(report.MailRetryDelay)) {
			t.Fatalf("try %d: trigger %s reason %v not_before %v, previous end %v", i+1, rw.Trigger, rw.Reason, rw.NotBefore, rows[i-1].EndedAt)
		}
		if rw.StartedAt == nil || rw.StartedAt.Before(*rw.NotBefore) {
			t.Fatalf("try %d started %v, before its not_before %v", i+1, rw.StartedAt, rw.NotBefore)
		}
	}
	inc, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	last := rows[len(rows)-1]
	if len(inc) != 1 || inc[0].Class != "mail" || inc[0].FaultCode != faults.CodeMAIL02 || inc[0].LastRunID == nil || *inc[0].LastRunID != last.ID {
		t.Fatalf("incidents = %+v, want one mail incident of the last try %d", inc, last.ID)
	}
	if alerts.Load() != 0 {
		t.Errorf("alert mails = %d, want 0 (dashboard incident)", alerts.Load())
	}
}

// #56: the sender recovers on try 2: the retry row ends SUCCESS, no further row, no incident.
func TestR1_56_ReportMailRecoversOnRetry(t *testing.T) {
	sender := &r1Sender{failFirst: 1}
	r, env, _ := r1Rig(t, sender)
	ctx := context.Background()
	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil || len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground = %+v, %v", fg, err)
	}
	rows := r1DriveRetries(t, r, env, fg.RowIDs[0], 2)
	if len(rows) != 2 || rows[0].Status != string(status.Failed) || rows[1].Status != string(status.Success) || sender.count() != 2 {
		t.Fatalf("rows = %+v, sends = %d, want FAILED then SUCCESS", rows, sender.count())
	}
	if inc, _ := env.DB.OpenIncidents(ctx, nil); len(inc) != 0 {
		t.Fatalf("incidents = %+v, want none", inc)
	}
}

// #56: a fault that is not a send failure (AAM-SYS-13: the report could not be built) is not tried again.
func TestR1_56_NonMailFaultNotRetried(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	d := auDispDeps(env, &cfg, nil, &fakeNotifier{})
	d.Report = func(context.Context, report.Kind, time.Time) (string, string, string) {
		return string(status.Failed), faults.CodeSYS13, ""
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil || len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground = %+v, %v", fg, err)
	}
	if rows := r1ReportRows(t, env, fg.RowIDs[0]); len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (no retry for AAM-SYS-13)", len(rows))
	}
}
