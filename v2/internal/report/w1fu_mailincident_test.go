package report

import (
	"context"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// #99 through the real notifier and the real Run: a weekly report that could not be mailed after its last try
// opens a dashboard incident (#56, class mail, kind NONE). The next report lists it as a reason and is ATTENTION
// NEEDED, not PROTECTED.
func TestW1FU_99_ReportMailIncidentInBadge(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	cfg := runConfig()
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		Paths: env.Paths,
		Now:   env.Clock.Now,
	})
	sched := ist(2026, 11, 16, 8, 0)
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		code, reason := faults.CodeMAIL01, "fault"
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{Job: "weekly_report", Trigger: "scheduled", ScheduledFor: sched,
			Status: "FAILED", StatusReason: &reason, FaultCode: &code, AppVersion: runVersion, DetailJSON: "{}", EndedAt: &sched})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	row, err := env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.OnRunEnd(ctx, row, notify.RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	open, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil || len(open) != 1 || open[0].Class != "mail" {
		t.Fatalf("open incidents = %+v (%v), want the report-mail incident", open, err)
	}
	// A good backup night in the period, so the mail incident is the only reason.
	runRow(t, env, "cloud", ist(2026, 11, 18, 23, 0), "SUCCESS")

	s := runSentSender()
	if st, fault := Run(ctx, runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q)", st, fault)
	}
	m := runOneMail(t, s)
	f, _ := faults.Lookup(faults.CodeMAIL01)
	if !strings.Contains(m.HTML, "ATTENTION NEEDED") || !strings.Contains(m.HTML, "A decision or a warning is open: "+f.Title) {
		t.Errorf("subject %q: an open report-mail incident must make the report ATTENTION NEEDED with its title", m.Subject)
	}
}
