package sched_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

func clockAheadSched(t *testing.T, now time.Time, installed, changed time.Time) (*sched.Scheduler, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: now})
	cfg := config.Default()
	cfg.Cloud.Schedule = "daily 23:00"
	cfg.Cloud.MaxHours = 6
	_ = env.DB.Write(context.Background(), func(tx *store.Tx) error {
		_ = tx.SetTime(context.Background(), store.KeyInstalledAt, installed)
		return tx.SetTime(context.Background(), store.KeyScheduleChangedAt("backup", "cloud"), changed)
	})
	r, err := runner.New(runner.Deps{DiskFree: diskfree.Fake, Store: env.DB, Paths: env.Paths, Now: env.Clock.Now,
		Log: applog.Discard(), Config: func() *config.Config { return &cfg }})
	if err != nil {
		t.Fatal(err)
	}
	// No clock watcher: the clock gate reports "not paused", as with an unconfirmed jump.
	s := sched.New(sched.Deps{Store: env.DB, Runner: r, Paths: env.Paths, Config: func() *config.Config { return &cfg },
		Now: env.Clock.Now, Uptime: func() time.Duration { return time.Hour }, Log: applog.Discard()})
	return s, env
}

func cloudQueued(rep sched.TickReport, at time.Time) bool {
	for _, o := range rep.Enqueued {
		if o.Job == "backup" && o.Target == "cloud" && o.ScheduledFor.Equal(at) {
			return true
		}
	}
	return false
}

// R2-1 (TIME-5, P160): a forward jump that is later corrected must not stop the nights that follow.
func TestR2_1_ClockAheadRowsDoNotStopLaterNights(t *testing.T) {
	ist := buildinfo.IST()
	real := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	installed := time.Date(2026, 11, 1, 10, 0, 0, 0, ist)
	s, env := clockAheadSched(t, real, installed, installed)
	ctx := context.Background()

	// The clock jumps 3 days forward; the tick queues the jumped night, dated in the real future.
	env.Clock.Set(real.Add(72 * time.Hour))
	rep := s.Tick(ctx)
	if len(rep.Enqueued) == 0 {
		t.Fatalf("setup: nothing queued under the jumped clock: %+v", rep)
	}
	jumpedDue := rep.Enqueued[0].ScheduledFor
	if !jumpedDue.After(real.Add(24 * time.Hour)) {
		t.Fatalf("setup: jumped occurrence %v is not in the real future", jumpedDue)
	}

	// The clock is corrected. The next real night (20 Nov 23:00) must be queued, not skipped.
	env.Clock.Set(time.Date(2026, 11, 20, 23, 5, 0, 0, ist))
	rep = s.Tick(ctx)
	if !cloudQueued(rep, time.Date(2026, 11, 20, 23, 0, 0, 0, ist)) {
		t.Fatalf("real night not queued after the correction: %+v", rep)
	}

	// The future-dated rows are marked and, when they were waiting, ended with reason clock_ahead.
	runs, err := env.DB.ListRuns(ctx, store.RunFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, r := range runs {
		if r.ScheduledFor.After(env.Clock.Now().Add(time.Hour)) {
			if !strings.Contains(r.DetailJSON, "clock_ahead") {
				t.Errorf("future row %d (%s) not marked: %s", r.ID, r.Status, r.DetailJSON)
			}
			if r.Status == "QUEUED" {
				t.Errorf("future row %d still QUEUED", r.ID)
			}
			marked++
		}
	}
	if marked == 0 {
		t.Fatal("no future-dated row found to check")
	}
}

// R2-1, floor variant: installed_at / schedule_changed_at written while the clock was ahead must not hold back
// the real nights, and must not cause a MISSED gap.
func TestR2_1_FutureFloorDoesNotHoldBackNights(t *testing.T) {
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 20, 23, 5, 0, 0, ist)
	future := now.Add(5 * 24 * time.Hour)
	s, _ := clockAheadSched(t, now, future, future)
	rep := s.Tick(context.Background())
	if !cloudQueued(rep, time.Date(2026, 11, 20, 23, 0, 0, 0, ist)) {
		t.Fatalf("tonight not queued with a future floor: %+v", rep)
	}
	if len(rep.GapRows) != 0 {
		t.Fatalf("a floor that was never real produced a gap: %+v", rep.GapRows)
	}
}
