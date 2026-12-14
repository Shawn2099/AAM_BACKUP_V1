package sched_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/sched"
	"aam/internal/store"
)

// P165: a destination whose schedule is "manual" or "off" is never queued and never MISSED; the tick records
// the mode and since when, and when the destination is scheduled again the nights in between are not MISSED.
func TestTickManualAndOffDestinations(t *testing.T) {
	s, env, cfg := setupSched(t, 10*time.Minute)
	ctx := context.Background()
	ist := buildinfo.IST()

	cfg.Cloud.Schedule = "manual"
	rep := s.Tick(ctx)
	if len(rep.Enqueued) != 0 || len(rep.GapRows) != 0 || len(rep.Errors) != 0 {
		t.Fatalf("manual: want nothing queued, got %+v", rep)
	}
	ms, ok, err := env.DB.GetDestModeSince(ctx, "cloud")
	if err != nil || !ok || ms.Mode != "manual" || !ms.Since.Equal(env.Clock.Now()) {
		t.Fatalf("manual: dest_mode_since = %+v %v %v", ms, ok, err)
	}

	// Later the same mode does not move "since".
	env.Clock.Advance(time.Hour)
	s.Tick(ctx)
	if ms2, _, _ := env.DB.GetDestModeSince(ctx, "cloud"); !ms2.Since.Equal(ms.Since) {
		t.Fatalf("same mode moved since: %v -> %v", ms.Since, ms2.Since)
	}

	cfg.Cloud.Schedule = "off"
	offAt := env.Clock.Now()
	rep = s.Tick(ctx)
	if len(rep.Enqueued) != 0 || len(rep.GapRows) != 0 {
		t.Fatalf("off: want nothing queued, got %+v", rep)
	}
	if ms, ok, _ := env.DB.GetDestModeSince(ctx, "cloud"); !ok || ms.Mode != "off" || !ms.Since.Equal(offAt) {
		t.Fatalf("off: dest_mode_since = %+v %v", ms, ok)
	}

	// Three nights off, then scheduled again (hand edit, no dashboard change record): no MISSED nights.
	env.Clock.Set(time.Date(2026, 12, 1, 22, 0, 0, 0, ist))
	s.Tick(ctx)
	cfg.Cloud.Schedule = "daily 18:00"
	rep = s.Tick(ctx)
	if len(rep.Enqueued) != 0 || len(rep.GapRows) != 0 {
		t.Fatalf("re-enabled after today's due time: want nothing queued, got %+v", rep)
	}
	if _, ok, _ := env.DB.GetDestModeSince(ctx, "cloud"); ok {
		t.Fatal("dest_mode_since must be removed once scheduled again")
	}
	floor, err := env.DB.GetTime(ctx, store.KeyScheduleChangedAt("backup", "cloud"))
	if err != nil || floor == nil || !floor.Equal(env.Clock.Now()) {
		t.Fatalf("schedule floor = %v %v, want now", floor, err)
	}

	env.Clock.Set(time.Date(2026, 12, 2, 18, 30, 0, 0, ist))
	rep = s.Tick(ctx)
	backups := 0
	for _, o := range rep.Enqueued {
		if o.Job == "backup" {
			backups++
		}
	}
	if backups != 1 || len(rep.GapRows) != 0 {
		t.Fatalf("next night: want one backup occurrence and no MISSED gap, got %+v", rep)
	}
}

// P165: the job table follows the destination mode: off disables backup and Verify Now; manual keeps both
// enabled but does not schedule the backup.
func TestJobTableDestModes(t *testing.T) {
	_, _, cfg := setupSched(t, 10*time.Minute)
	find := func(job, target string) sched.JobRow {
		for _, jr := range sched.Jobs() {
			if jr.Job == job && jr.Target == target {
				return jr
			}
		}
		t.Fatalf("no row %s %s", job, target)
		return sched.JobRow{}
	}
	backup, audit := find("backup", "cloud"), find("weekly_audit", "cloud")
	cases := []struct {
		spec                         string
		backupOn, scheduled, auditOn bool
	}{
		{"daily 18:00", true, true, true},
		{"manual", true, false, true},
		{"off", false, false, false},
	}
	for _, c := range cases {
		cfg.Cloud.Schedule = c.spec
		if backup.Enabled(cfg) != c.backupOn || backup.Scheduled(cfg) != c.scheduled || audit.Enabled(cfg) != c.auditOn {
			t.Errorf("%q: backup enabled %v scheduled %v, audit enabled %v", c.spec, backup.Enabled(cfg), backup.Scheduled(cfg), audit.Enabled(cfg))
		}
	}
	if nas := find("backup", "nas"); nas.Enabled(cfg) {
		t.Error("an unconfigured NAS must stay disabled")
	}
}
