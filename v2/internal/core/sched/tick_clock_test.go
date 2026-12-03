package sched_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/clockwatch"
	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// fixedOffset is an internet time source: the clock is off by *off.
type fixedOffset struct{ off *time.Duration }

func (f fixedOffset) Measure(context.Context, time.Time) clockcheck.Measurement {
	return clockcheck.Measurement{State: schedule.InternetMeasured, Offset: *f.off}
}

// countRows counts all runs rows.
func countRows(t *testing.T, env *tempenv.Env) int {
	t.Helper()
	runs, err := env.DB.ListRuns(context.Background(), store.RunFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	return len(runs)
}

// P160, P166: while the clock verdict pauses backups the scheduler queues nothing, MISSED rows included; the
// first tick after the clock is right queues the due occurrence and records what was missed.
func TestTickQueuesNothingWhileClockPaused(t *testing.T) {
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 22, 0, 0, 0, ist)
	env := tempenv.New(t, tempenv.Options{Now: now})
	cfg := config.Default()
	cfg.Cloud.Schedule = "daily 18:00"
	cfg.Cloud.MaxHours = 6
	installed := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	_ = env.DB.Write(context.Background(), func(tx *store.Tx) error {
		_ = tx.SetTime(context.Background(), store.KeyInstalledAt, installed)
		return tx.SetTime(context.Background(), store.KeyScheduleChangedAt("backup", "cloud"), installed)
	})
	r, err := runner.New(runner.Deps{DiskFree: diskfree.Fake, Store: env.DB, Paths: env.Paths, Now: env.Clock.Now,
		Log: applog.Discard(), Config: func() *config.Config { return &cfg }})
	if err != nil {
		t.Fatal(err)
	}
	off := 2 * time.Hour // a domain controller (no role reader) 2 hours off: pause (P171)
	w := clockwatch.New(clockwatch.Deps{Store: env.DB, Measure: fixedOffset{&off}, Now: env.Clock.Now})
	// A run start found the clock wrong: the episode is open and paused.
	if res := w.Check(context.Background(), env.Clock.Now(), time.Time{}, clockcheck.ForBackup); res.Kind != clockcheck.KindSkewed {
		t.Fatalf("setup: %+v", res)
	}
	s := sched.New(sched.Deps{Store: env.DB, Runner: r, Paths: env.Paths, Config: func() *config.Config { return &cfg },
		Now: env.Clock.Now, Uptime: func() time.Duration { return time.Hour }, Log: applog.Discard(), Clock: w})

	for i := 0; i < 3; i++ {
		rep := s.Tick(context.Background())
		if rep.Skipped != "clock_paused" || len(rep.Enqueued) != 0 || len(rep.GapRows) != 0 {
			t.Fatalf("tick %d while paused: %+v", i, rep)
		}
		env.Clock.Advance(guard.ClockRecheck)
	}
	if n := countRows(t, env); n != 0 {
		t.Fatalf("%d rows written under a wrong clock, want none", n)
	}

	// The clock is put right: the next tick checks again, the pause ends, and the due run is queued with its gap.
	off = 0
	env.Clock.Advance(guard.ClockRecheck)
	rep := s.Tick(context.Background())
	if rep.Skipped != "" || len(rep.Enqueued) == 0 {
		t.Fatalf("tick after the clock is right: %+v", rep)
	}
	if len(rep.GapRows) == 0 {
		t.Fatalf("missed nights not recorded after the pause: %+v", rep)
	}
}
