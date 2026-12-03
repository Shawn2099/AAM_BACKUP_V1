package sched_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// newTickNASEnv builds a scheduler whose config has both legs ([cloud] and [nas]) and whose
// installed_at is installed. Nothing else is seeded; callers add schedule_changed_at or
// baseline_since as the scenario needs.
func newTickNASEnv(t *testing.T, now, installed time.Time) (*sched.Scheduler, *tempenv.Env, *config.Config) {
	t.Helper()
	ctx := context.Background()
	env := tempenv.New(t, tempenv.Options{Now: now})

	cfg := config.Default()
	cfg.Cloud.Schedule = "daily 18:00"
	cfg.Cloud.MaxHours = 6
	cfg.NAS = &config.NAS{Schedule: "daily 01:00", MaxHours: 4}

	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyInstalledAt, installed)
	}); err != nil {
		t.Fatal(err)
	}

	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      applog.Discard(),
		Config:   func() *config.Config { return &cfg },
	})
	if err != nil {
		t.Fatal(err)
	}
	s := sched.New(sched.Deps{
		Store:  env.DB,
		Runner: r,
		Paths:  env.Paths,
		Config: func() *config.Config { return &cfg },
		Now:    env.Clock.Now,
		Uptime: func() time.Duration { return 10 * time.Minute },
		PID:    4321,
		BootID: "2026-11-28T00:00:00+05:30",
		Log:    applog.Discard(),
	})
	return s, env, &cfg
}

func listTickRuns(t *testing.T, env *tempenv.Env, job, target string) []store.Run {
	t.Helper()
	j, tg := job, target
	rows, err := env.DB.ListRuns(context.Background(), store.RunFilter{Job: &j, Target: &tg, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// queuedScheduledAt returns the QUEUED scheduled row for scheduledFor, or nil.
func queuedScheduledAt(rows []store.Run, scheduledFor time.Time) *store.Run {
	for i := range rows {
		if rows[i].Status == string(status.Queued) && rows[i].Trigger == "scheduled" && rows[i].ScheduledFor.Equal(scheduledFor) {
			return &rows[i]
		}
	}
	return nil
}

// TCK-025: the enqueued deadline is due+budget, the leg's max_hours. A target in first-upload state
// (baseline_since set, no good backup since) gets the same budget: the 10-hour first-upload session is
// gone (P58, ARCHITECTURE s15).
func TestTCK025_BudgetNormalAndFirstUpload(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 22, 0, 0, 0, ist)
	installed := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	cloudDue := time.Date(2026, 11, 28, 18, 0, 0, 0, ist)
	nasDue := time.Date(2026, 11, 28, 1, 0, 0, 0, ist)

	cases := []struct {
		name        string
		firstUpload bool
		cloudBudget time.Duration
		nasBudget   time.Duration
	}{
		{name: "normal", firstUpload: false, cloudBudget: 6 * time.Hour, nasBudget: 4 * time.Hour},
		{name: "first_upload", firstUpload: true, cloudBudget: 6 * time.Hour, nasBudget: 4 * time.Hour},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, env, cfg := newTickNASEnv(t, now, installed)

			// Floors at install so both legs have due occurrences that must be enqueued now.
			if err := env.DB.Write(ctx, func(tx *store.Tx) error {
				for _, tg := range []string{"cloud", "nas"} {
					if err := tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", tg), installed); err != nil {
						return err
					}
					if tc.firstUpload {
						if err := tx.SetTime(ctx, store.KeyBaselineSince(tg), installed); err != nil {
							return err
						}
					}
					if !tc.firstUpload {
						// D-062: with no baseline a target is in first-upload state until a good run
						// exists (spec 07 s6.10.1), so the "normal" case needs one.
						ids, err := tx.InsertOccurrence(ctx, []store.NewRun{{Job: "backup", Target: tg, Trigger: "scheduled",
							ScheduledFor: installed, Status: "QUEUED", DetailJSON: "{}"}})
						if err != nil {
							return err
						}
						if err = tx.MarkRunning(ctx, ids[0], store.RunStart{StartedAt: installed, BootID: "b0", PID: 9, RunDir: "x"}); err != nil {
							return err
						}
						if err = tx.Finish(ctx, ids[0], store.Terminal{Status: "SUCCESS", EndedAt: installed.Add(time.Minute)}); err != nil {
							return err
						}
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			if !tc.firstUpload {
				// Job table: the budget function gives the normal max_hours for both legs.
				for _, row := range sched.Jobs() {
					if row.Job != "backup" {
						continue
					}
					want := tc.cloudBudget
					if row.Target == "nas" {
						want = tc.nasBudget
					}
					if got := row.Budget(cfg); got != want {
						t.Fatalf("job table budget backup/%s = %v, want %v", row.Target, got, want)
					}
				}
			}

			rep := s.Tick(ctx)
			if len(rep.Errors) != 0 {
				t.Fatalf("tick errors: %v", rep.Errors)
			}

			cloudRow := queuedScheduledAt(listTickRuns(t, env, "backup", "cloud"), cloudDue)
			if cloudRow == nil {
				t.Fatalf("no QUEUED backup/cloud row for due %v; report=%+v", cloudDue, rep)
			}
			if want := cloudDue.Add(tc.cloudBudget); cloudRow.DeadlineAt == nil || !cloudRow.DeadlineAt.Equal(want) {
				t.Fatalf("backup/cloud deadline = %v, want %v (due+%v)", cloudRow.DeadlineAt, want, tc.cloudBudget)
			}

			nasRow := queuedScheduledAt(listTickRuns(t, env, "backup", "nas"), nasDue)
			if nasRow == nil {
				t.Fatalf("no QUEUED backup/nas row for due %v; report=%+v", nasDue, rep)
			}
			if want := nasDue.Add(tc.nasBudget); nasRow.DeadlineAt == nil || !nasRow.DeadlineAt.Equal(want) {
				t.Fatalf("backup/nas deadline = %v, want %v (due+%v)", nasRow.DeadlineAt, want, tc.nasBudget)
			}
		})
	}
}

// TCK-031 (PROPOSED first-sight floor): a [nas] table added 100 days after install, with no nas rows.
// The first tick writes no MISSED row and no nas row, records schedule_changed_at:backup:nas = now,
// and the first nas occurrence fires at the next 01:00.
func TestTCK031_FirstSightFloorForNewNASTable(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 22, 0, 0, 0, ist)
	installed := now.AddDate(0, 0, -100)
	nasNext := time.Date(2026, 11, 29, 1, 0, 0, 0, ist)

	s, env, _ := newTickNASEnv(t, now, installed)

	rep := s.Tick(ctx)
	if len(rep.Errors) != 0 {
		t.Fatalf("first tick errors: %v", rep.Errors)
	}

	for _, job := range []string{"backup", "weekly_audit"} {
		rows := listTickRuns(t, env, job, "nas")
		if len(rows) != 0 {
			t.Fatalf("%s/nas has %d rows after first sight, want none (first row %+v)", job, len(rows), rows[0])
		}
	}
	for _, occ := range append(append([]sched.Occ{}, rep.Enqueued...), rep.GapRows...) {
		if occ.Target == "nas" {
			t.Fatalf("first tick enqueued or gapped a nas occurrence: %+v", occ)
		}
	}

	chg, err := env.DB.GetTime(ctx, store.KeyScheduleChangedAt("backup", "nas"))
	if err != nil {
		t.Fatal(err)
	}
	if chg == nil {
		t.Fatalf("schedule_changed_at:backup:nas not written on first sight")
	}
	if !chg.Equal(now) {
		t.Fatalf("schedule_changed_at:backup:nas = %v, want first-sight time %v", chg, now)
	}

	// Still nothing before the next 01:00.
	env.Clock.Set(time.Date(2026, 11, 29, 0, 59, 30, 0, ist))
	s.Tick(ctx)
	if rows := listTickRuns(t, env, "backup", "nas"); len(rows) != 0 {
		t.Fatalf("backup/nas fired before 01:00: %+v", rows[0])
	}

	// The first nas occurrence fires at the next 01:00, with no MISSED row.
	env.Clock.Set(time.Date(2026, 11, 29, 1, 0, 30, 0, ist))
	rep2 := s.Tick(ctx)
	if len(rep2.Errors) != 0 {
		t.Fatalf("second tick errors: %v", rep2.Errors)
	}
	rows := listTickRuns(t, env, "backup", "nas")
	if queuedScheduledAt(rows, nasNext) == nil {
		t.Fatalf("no QUEUED backup/nas row for next 01:00 %v; rows=%+v", nasNext, rows)
	}
	for _, r := range rows {
		if r.Status == string(status.Missed) {
			t.Fatalf("backup/nas has MISSED row after first sight: %+v", r)
		}
	}
	for _, occ := range rep2.GapRows {
		if occ.Target == "nas" {
			t.Fatalf("second tick wrote a gap row for nas: %+v", occ)
		}
	}
}
