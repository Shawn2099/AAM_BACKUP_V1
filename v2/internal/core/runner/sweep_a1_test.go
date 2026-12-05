package runner_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// a1Rig is a runner with the real notifier and store; Send records the subjects.
type a1Rig struct {
	r     *runner.Runner
	n     *notify.Notifier
	env   *tempenv.Env
	mails *[]string
}

func newA1Rig(t *testing.T, env *tempenv.Env, mails *[]string) a1Rig {
	t.Helper()
	return newA1RigBoot(t, env, mails, "boot")
}

// newA1RigBoot is newA1Rig with the runner's current boot_id (the P219 tests need a readable one).
func newA1RigBoot(t *testing.T, env *tempenv.Env, mails *[]string, bootID string) a1Rig {
	t.Helper()
	cfg := config.Default()
	cfg.Source.Path = env.SourceDir
	cfg.Source.Mode = "whole_drive"
	cfg.Cloud.Bucket = "bucket"
	cfg.Notifications.Alerts = []string{"alerts@example.test"}
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
			*mails = append(*mails, m.Subject)
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		EventLog: nopEventLog{},
		Protect:  func(b []byte) ([]byte, error) { return b, nil },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Tool:     withLog(fakeTool{}),
		Targets:  map[string]target.Target{"cloud": realStubTarget{name: "cloud"}},
		Notify:   n,
		Config:   func() *config.Config { return &cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      applog.Discard(),
		BootID:   bootID,
		PID:      1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a1Rig{r: r, n: n, env: env, mails: mails}
}

func a1Running(t *testing.T, env *tempenv.Env, schedFor time.Time, deadline *time.Time) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", Trigger: "scheduled", ScheduledFor: schedFor, DeadlineAt: deadline,
			Status: string(status.Queued), AppVersion: "2.0.0",
		})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: schedFor, BootID: "old", PID: 9, RunDir: env.Paths.RunLogsDir()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// a1GoodNight writes a later SUCCESS row of the destination and ends it through notify, which closes the
// open run_failed and crash_loop incidents with one RESOLVED mail each.
func a1GoodNight(t *testing.T, rig a1Rig, schedFor time.Time) {
	t.Helper()
	ctx := context.Background()
	now := rig.env.Clock.Now()
	var id int64
	err := rig.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", Trigger: "scheduled", ScheduledFor: schedFor,
			Status: string(status.Queued), AppVersion: "2.0.0",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: now, BootID: "boot", PID: 1, RunDir: rig.env.Paths.RunLogsDir()}); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: string(status.Success), EndedAt: now, DetailPatch: "{}"})
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := rig.env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.n.OnRunEnd(ctx, row, notify.RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
}

// A1 (STATUS.md): an old abandoned run is swept again at every start while no later row of its occurrence
// exists. After its alert was mailed and a good night closed the incident (RESOLVED mail), a restart must not
// open and mail it again. Covered for a row whose time budget was gone (AAM-RUN-04) and for a crash loop
// (AAM-RUN-05, critical).
func TestA1_RestartDoesNotMailOldAbandonedRunAgain(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, rig a1Rig, schedFor time.Time)
		code  string
	}{
		{
			name: "budget gone",
			code: faults.CodeRUN04,
			setup: func(t *testing.T, rig a1Rig, schedFor time.Time) {
				past := schedFor.Add(time.Hour)
				a1Running(t, rig.env, schedFor, &past)
				rig.env.Clock.Advance(2 * time.Hour)
				rep, err := rig.r.Sweep(context.Background(), "")
				if err != nil || len(rep.BudgetGone) != 1 {
					t.Fatalf("sweep: rep=%+v err=%v", rep, err)
				}
			},
		},
		{
			name: "crash loop",
			code: faults.CodeRUN05,
			setup: func(t *testing.T, rig a1Rig, schedFor time.Time) {
				ctx := context.Background()
				a1Running(t, rig.env, schedFor, nil)
				rep, err := rig.r.Sweep(ctx, "")
				if err != nil || len(rep.RetryRows) != 1 {
					t.Fatalf("sweep 1: rep=%+v err=%v", rep, err)
				}
				rig.env.Clock.Advance(runner.RetryAfter + time.Minute)
				if err := rig.env.DB.Write(ctx, func(tx *store.Tx) error {
					return tx.MarkRunning(ctx, rep.RetryRows[0], store.RunStart{StartedAt: rig.env.Clock.Now(), BootID: "old2", PID: 10, RunDir: rig.env.Paths.RunLogsDir()})
				}); err != nil {
					t.Fatal(err)
				}
				rep2, err := rig.r.Sweep(ctx, "")
				if err != nil || len(rep2.CrashLoops) != 1 {
					t.Fatalf("sweep 2: rep=%+v err=%v", rep2, err)
				}
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := tempenv.New(t, tempenv.Options{})
			rig := newA1Rig(t, env, &[]string{})
			schedFor := env.Clock.Now()
			c.setup(t, rig, schedFor)

			alerts := 0
			for _, s := range *rig.mails {
				if !strings.Contains(s, "RESOLVED") {
					alerts++
				}
			}
			if alerts == 0 {
				t.Fatalf("the abandoned run was not mailed at all: %v", *rig.mails)
			}

			// The next night is good: the incident closes.
			env.Clock.Advance(24 * time.Hour)
			a1GoodNight(t, rig, schedFor.Add(24*time.Hour))
			before := len(*rig.mails)

			// Restart: a fresh process sweeps again (twice, as after two restarts).
			for i := 0; i < 2; i++ {
				env.Clock.Advance(time.Hour)
				again := newA1Rig(t, env, rig.mails)
				if _, err := again.r.Sweep(context.Background(), ""); err != nil {
					t.Fatal(err)
				}
				if err := again.n.Flush(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if got := (*rig.mails)[before:]; len(got) != 0 {
				t.Fatalf("restart mailed the old abandoned run again: %v (all: %v)", got, *rig.mails)
			}
			open, err := env.DB.OpenIncidents(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, inc := range open {
				if inc.FaultCode == c.code {
					t.Fatalf("restart reopened %s: %+v", c.code, inc)
				}
			}
		})
	}
}

// A1, other side (P155: a duplicate is preferred over no mail): when the process stopped after the row was
// abandoned but before notify handled it, the next start still raises and mails it.
func TestA1_RestartMailsAbandonedRunNotYetAlerted(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	schedFor := env.Clock.Now()
	past := schedFor.Add(time.Hour)
	a1Running(t, env, schedFor, &past)
	env.Clock.Advance(2 * time.Hour)

	// The row was abandoned, but the process stopped before notify handled it.
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.AbandonRunning(ctx, "crash", env.Clock.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	rig := newA1Rig(t, env, &[]string{})
	if _, err := rig.r.Sweep(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(*rig.mails) != 1 || !strings.Contains((*rig.mails)[0], "The backup stopped before the end") {
		t.Fatalf("restart mails = %v, want the one interrupted-backup alert", *rig.mails)
	}
	// A second restart does not mail it again.
	again := newA1Rig(t, env, rig.mails)
	if _, err := again.r.Sweep(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(*rig.mails) != 1 {
		t.Fatalf("second restart mails = %v", *rig.mails)
	}
}
