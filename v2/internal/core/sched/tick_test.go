package sched_test

import (
	"context"
	"encoding/json"
	"os"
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

func setupSched(t *testing.T, uptime time.Duration) (*sched.Scheduler, *tempenv.Env, *config.Config) {
	t.Helper()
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
		Uptime: func() time.Duration { return uptime },
		PID:    4321,
		BootID: "2026-11-28T00:00:00+05:30",
		Log:    applog.Discard(),
	})
	return s, env, &cfg
}

func TestTCK001_006_HeartbeatGraceAndMaintenanceFlag(t *testing.T) {
	// TCK-002: startup_grace
	sGrace, envGrace, _ := setupSched(t, 30*time.Second)
	rep := sGrace.Tick(context.Background())
	if rep.Skipped != "startup_grace" {
		t.Fatalf("expected startup_grace, got %+v", rep)
	}
	if _, err := os.Stat(envGrace.Paths.Heartbeat()); err != nil {
		t.Fatalf("heartbeat should still be written during grace: %v", err)
	}

	// TCK-004: fresh maintenance.flag
	s, env, _ := setupSched(t, 5*time.Minute)
	flagBytes, _ := json.Marshal(map[string]string{
		"purpose":    "upgrade",
		"created_at": buildinfo.TS(env.Clock.Now().Add(-10 * time.Minute)),
	})
	if err := os.WriteFile(env.Paths.MaintenanceFlag(), flagBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	rep2 := s.Tick(context.Background())
	if rep2.Skipped != "maintenance_flag" {
		t.Fatalf("expected maintenance_flag, got %+v", rep2)
	}

	// Stale maintenance.flag -> ignored, tick proceeds
	staleBytes, _ := json.Marshal(map[string]string{
		"purpose":    "upgrade",
		"created_at": buildinfo.TS(env.Clock.Now().Add(-3 * time.Hour)),
	})
	if err := os.WriteFile(env.Paths.MaintenanceFlag(), staleBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	rep3 := s.Tick(context.Background())
	if rep3.Skipped != "" || len(rep3.Enqueued) == 0 {
		t.Fatalf("expected stale flag ignored and enqueue to happen, got %+v", rep3)
	}
}

func TestTCK010_020_GapSupersedeAndBackwardJump(t *testing.T) {
	s, env, _ := setupSched(t, 10*time.Minute)
	ctx := context.Background()

	// Seed an older scheduled run 3 days ago so Between finds 2 missed nights (Nov 26, Nov 27) before Nov 28 18:00.
	ist := buildinfo.IST()
	oldSched := time.Date(2026, 11, 25, 18, 0, 0, 0, ist)
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       "cloud",
			FY:           "",
			PassOrder:    0,
			Trigger:      "scheduled",
			ScheduledFor: oldSched,
			Status:       string(status.Queued),
			AppVersion:   "2.0.0",
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	rep := s.Tick(ctx)
	if len(rep.Enqueued) == 0 || len(rep.GapRows) == 0 {
		t.Fatalf("expected enqueued + gap row, got %+v", rep)
	}

	// Old queued row must be superseded to MISSED/superseded.
	j, tg := "backup", "cloud"
	rows, _ := env.DB.ListRuns(ctx, store.RunFilter{Job: &j, Target: &tg, Limit: 10})
	var sawSuperseded, sawGap, sawQueued bool
	for _, rw := range rows {
		if rw.Status == string(status.Missed) && rw.StatusReason != nil && *rw.StatusReason == "superseded" {
			sawSuperseded = true
		}
		if rw.Status == string(status.Missed) && rw.StatusReason != nil && *rw.StatusReason == "gap" {
			sawGap = true
		}
		if rw.Status == string(status.Queued) {
			sawQueued = true
		}
	}
	if !sawSuperseded || !sawGap || !sawQueued {
		t.Fatalf("expected superseded+gap+queued, got rows=%+v", rows)
	}

	// Idempotent second tick at same time: enqueues nothing new.
	rep2 := s.Tick(ctx)
	if len(rep2.Enqueued) != 0 {
		t.Fatalf("second tick should be idempotent, got %+v", rep2.Enqueued)
	}

	// Backward clock jump: fires nothing.
	env.Clock.Set(env.Clock.Now().Add(-48 * time.Hour))
	rep3 := s.Tick(ctx)
	// R2-1 (TIME-5, P160): the first-sight floors (schedule_changed_at) of the light jobs were written at the
	// earlier, later-dated clock; they are now in the future, so schedule.EffectiveFloor replaces them and a
	// report or maintenance occurrence may repeat after a backward correction (the owner accepts that, P160).
	// The backup does not fire: its newest scheduled row (the gap row) is not in the future.
	for _, o := range rep3.Enqueued {
		if o.Job == "backup" {
			t.Fatalf("backward clock jump should fire no backup, got %+v", rep3.Enqueued)
		}
	}
}

// A run paused by the clock (ARCHITECTURE s11, P29, P55) keeps its rows QUEUED with not_before set to the next
// clock check. The scheduler must neither queue that due again nor write MISSED for it: the latest due already has
// rows, whatever their not_before. MISSED at the deadline is the runner's (guard.PauseRecheckAt).
func TestTickLeavesClockPausedOccurrence(t *testing.T) {
	s, env, _ := setupSched(t, 10*time.Minute)
	ctx := context.Background()
	ist := buildinfo.IST()
	due := time.Date(2026, 11, 28, 18, 0, 0, 0, ist)
	deadline := due.Add(6 * time.Hour)
	recheck := env.Clock.Now().Add(5 * time.Minute)
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", PassOrder: 0, Trigger: "scheduled",
			ScheduledFor: due, DeadlineAt: &deadline, NotBefore: &recheck,
			Status: string(status.Queued), AppVersion: "2.0.0",
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		rep := s.Tick(ctx)
		if len(rep.Enqueued) != 0 || len(rep.GapRows) != 0 || len(rep.Errors) != 0 {
			t.Fatalf("tick %d on a paused occurrence: %+v", i, rep)
		}
		env.Clock.Set(env.Clock.Now().Add(time.Minute))
	}
	j, tg := "backup", "cloud"
	rows, err := env.DB.ListRuns(ctx, store.RunFilter{Job: &j, Target: &tg, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Status != string(status.Queued) || rows[0].NotBefore == nil || !rows[0].NotBefore.Equal(recheck) {
		t.Fatalf("rows = %+v, want the one paused row, QUEUED, not_before unchanged", rows)
	}
}
