package sched_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/store"
)

// P193: NAS and cloud both fall due at 23:00. The tick queues the NAS first (the one heavy worker takes
// queued rows by id), and neither run limit reaches past 06:00.
func TestTickP193_NASQueuedBeforeCloudAtTheSameMinute(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 23, 0, 30, 0, ist)
	installed := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	due := time.Date(2026, 11, 28, 23, 0, 0, 0, ist)

	s, env, cfg := newTickNASEnv(t, now, installed)
	d, dn := config.Default(), config.DefaultNAS()
	cfg.Cloud.Schedule, cfg.Cloud.MaxHours = d.Cloud.Schedule, d.Cloud.MaxHours
	cfg.NAS.Schedule, cfg.NAS.MaxHours = dn.Schedule, dn.MaxHours
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		for _, tg := range []string{"cloud", "nas"} {
			if err := tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", tg), installed); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	s.Tick(ctx)

	nas := queuedScheduledAt(listTickRuns(t, env, "backup", "nas"), due)
	cloud := queuedScheduledAt(listTickRuns(t, env, "backup", "cloud"), due)
	if nas == nil || cloud == nil {
		t.Fatalf("queued rows nas=%v cloud=%v, want both", nas, cloud)
	}
	if nas.ID >= cloud.ID {
		t.Fatalf("NAS row id %d is not before cloud row id %d", nas.ID, cloud.ID)
	}
	end := time.Date(2026, 11, 29, 6, 0, 0, 0, ist)
	for name, r := range map[string]*store.Run{"nas": nas, "cloud": cloud} {
		if r.DeadlineAt == nil || r.DeadlineAt.After(end) {
			t.Errorf("%s deadline %v, want at or before %v", name, r.DeadlineAt, end)
		}
	}
}

// R2-9: a manual run that overlaps 23:00 neither suppresses the scheduled NAS occurrence nor turns it MISSED:
// the tick queues it behind the manual run, and its deadline stays at or before the 06:00 stop.
func TestTickManualRunOverlapping2300DoesNotMissScheduledNAS(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 23, 0, 30, 0, ist)
	installed := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	due := time.Date(2026, 11, 28, 23, 0, 0, 0, ist)

	s, env, cfg := newTickNASEnv(t, now, installed)
	dn := config.DefaultNAS()
	cfg.NAS.Schedule, cfg.NAS.MaxHours = dn.Schedule, dn.MaxHours
	manualAt := time.Date(2026, 11, 28, 22, 50, 0, 0, ist)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", "nas"), installed); err != nil {
			return err
		}
		id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", PassOrder: 1,
			Trigger: "manual", ScheduledFor: manualAt, Status: "QUEUED"})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: manualAt, BootID: "b", PID: 1, RunDir: `C:\x`})
	}); err != nil {
		t.Fatal(err)
	}

	s.Tick(ctx)

	rows := listTickRuns(t, env, "backup", "nas")
	if queuedScheduledAt(rows, due) == nil {
		t.Fatalf("scheduled NAS occurrence not queued behind the manual run: %+v", rows)
	}
	for _, r := range rows {
		if r.Status == "MISSED" && r.ScheduledFor.Equal(due) {
			t.Errorf("tonight's occurrence recorded MISSED: %+v", r)
		}
	}
}
