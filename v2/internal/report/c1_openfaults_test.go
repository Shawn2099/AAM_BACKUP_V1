package report

import (
	"context"
	"testing"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/testsupport/tempenv"
)

// C1: a dashboard-only fault is not mailed, but it stays visible: every such incident raised through the real
// notifier is listed in the report's open faults (P164: open faults are listed in the weekly report).
func TestC1_DashboardOnlyIncidentsListedInReport(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	sends := 0
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			sends++
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		Paths: env.Paths,
		Now:   env.Clock.Now,
	})
	events := []notify.Event{
		{Code: faults.CodeNAS06, Target: "nas"},
		{Code: faults.CodeCLK02},
		{Code: faults.CodeFY03},
		{Code: faults.CodeAUD02, Target: "cloud", FY: "FY26-27"},
		{Code: faults.CodeRUN02, Target: "cloud", FY: "FY26-27"},
		{Code: faults.CodeRUN03, Target: "cloud", FY: "FY26-27"},
		{Code: faults.CodeRUN06, Target: "nas", FY: "FY26-27"},
	}
	ctx := context.Background()
	for _, ev := range events {
		if faults.Mailed(ev.Code) {
			t.Fatalf("%s is expected to be dashboard-only", ev.Code)
		}
		if err := n.Raise(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	if sends != 0 {
		t.Fatalf("dashboard-only faults sent %d mails", sends)
	}
	open, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, of := range openFaults(open) {
		listed[of.Code] = true
	}
	for _, ev := range events {
		if !listed[ev.Code] {
			t.Errorf("%s is not listed in the report's open faults", ev.Code)
		}
	}
}
