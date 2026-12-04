package sched_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/clockwatch"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
)

// R2-1 with R2-2, real caller path: an offline clock watcher (no internet time) sees the jump, does not pause
// (unconfirmed), the scheduler queues the jumped night; after the correction the watcher is not behind the
// real last good time (never replaced by the jumped one) and the real night is queued, not "clock_paused".
func TestR2_1_RealWatcherJumpAndCorrection(t *testing.T) {
	ist := buildinfo.IST()
	real := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	installed := time.Date(2026, 11, 1, 10, 0, 0, 0, ist)
	_, env := clockAheadSched(t, real, installed, installed)
	ctx := context.Background()
	cfg := config.Default()
	cfg.Cloud.Schedule = "daily 23:00"
	cfg.Cloud.MaxHours = 6
	r, err := runner.New(runner.Deps{DiskFree: diskfree.Fake, Store: env.DB, Paths: env.Paths, Now: env.Clock.Now,
		Log: applog.Discard(), Config: func() *config.Config { return &cfg }})
	if err != nil {
		t.Fatal(err)
	}
	var mono time.Duration
	w := clockwatch.New(clockwatch.Deps{Store: env.DB, Now: env.Clock.Now, Mono: func() time.Duration { return mono }})
	s := sched.New(sched.Deps{Store: env.DB, Runner: r, Paths: env.Paths, Config: func() *config.Config { return &cfg },
		Now: env.Clock.Now, Uptime: func() time.Duration { return time.Hour }, Log: applog.Discard(), Clock: w})
	pass := func(d time.Duration) { mono += d; env.Clock.Advance(d) }

	s.Tick(ctx)
	pass(time.Minute)
	s.Tick(ctx) // last good = real time

	env.Clock.Set(env.Clock.Now().Add(72 * time.Hour)) // jump forward, offline
	pass(time.Minute)
	rep := s.Tick(ctx)
	if rep.Skipped != "" || len(rep.Enqueued) == 0 {
		t.Fatalf("unconfirmed jump: %+v", rep)
	}
	for i := 0; i < 3; i++ { // the drift is re-based; last good must still not follow the jumped clock
		pass(time.Minute)
		s.Tick(ctx)
	}

	env.Clock.Set(time.Date(2026, 11, 20, 10, 10, 0, 0, ist)) // corrected, still before the real night
	mono += time.Minute
	rep = s.Tick(ctx)
	if rep.Skipped != "" {
		t.Fatalf("paused after the correction: %+v", rep)
	}
	pass(13 * time.Hour) // real time reaches 23:05
	rep = s.Tick(ctx)
	if rep.Skipped != "" {
		t.Fatalf("paused at the real night: %+v", rep)
	}
	if !cloudQueued(rep, time.Date(2026, 11, 20, 23, 0, 0, 0, ist)) {
		runs, _ := env.DB.ListRuns(ctx, store.RunFilter{Limit: 100})
		for _, x := range runs {
			t.Logf("row %d %s %s %s %s", x.ID, x.Job, x.Status, x.ScheduledFor, x.DetailJSON)
		}
		t.Fatalf("real night not queued after the correction: %+v", rep)
	}
}
