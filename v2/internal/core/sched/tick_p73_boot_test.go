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

// P73, P215, P223: the server was shut down on Friday 17:00 and the service starts at 09:00 on Saturday. Last
// night's 23:00 backups were due and missed. Through the real scheduler tick and the real runner workers: no
// backup starts in the daytime, last night's occurrences end MISSED/budget with no start, and the next night's
// occurrence is not queued before it is due.
func TestP73BootAt0900AfterOffNightRunsNothingInTheDaytime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ist := buildinfo.IST()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, ist) // Saturday 09:00
	installed := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	lastGood := time.Date(2026, 12, 3, 23, 0, 0, 0, ist) // Thursday night, the last night that ran
	missedDue := time.Date(2026, 12, 4, 23, 0, 0, 0, ist)
	nextDue := time.Date(2026, 12, 5, 23, 0, 0, 0, ist)

	env := tempenv.New(t, tempenv.Options{Now: now})
	cfg := config.Default()
	cfg.Cloud.Schedule = "daily 23:00"
	cfg.Cloud.MaxHours = 7
	cfg.NAS = &config.NAS{Schedule: "daily 23:00", MaxHours: 3}

	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyInstalledAt, installed); err != nil {
			return err
		}
		for _, tg := range []string{"cloud", "nas"} {
			if err := tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", tg), installed); err != nil {
				return err
			}
			ids, err := tx.InsertOccurrence(ctx, []store.NewRun{{Job: "backup", Target: tg, Trigger: "scheduled",
				ScheduledFor: lastGood, Status: "QUEUED", DetailJSON: "{}"}})
			if err != nil {
				return err
			}
			if err = tx.MarkRunning(ctx, ids[0], store.RunStart{StartedAt: lastGood, BootID: "b0", PID: 9, RunDir: "x"}); err != nil {
				return err
			}
			if err = tx.Finish(ctx, ids[0], store.Terminal{Status: "SUCCESS", EndedAt: lastGood.Add(time.Hour)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	r, err := runner.New(runner.Deps{DiskFree: diskfree.Fake, Store: env.DB, Paths: env.Paths, Now: env.Clock.Now,
		Log: applog.Discard(), Config: func() *config.Config { return &cfg }})
	if err != nil {
		t.Fatal(err)
	}
	s := sched.New(sched.Deps{Store: env.DB, Runner: r, Paths: env.Paths, Config: func() *config.Config { return &cfg },
		Now: env.Clock.Now, Uptime: func() time.Duration { return 10 * time.Minute }, PID: 4321,
		BootID: "2026-12-05T09:00:00+05:30", Log: applog.Discard()})

	if rep := s.Tick(ctx); len(rep.Errors) != 0 {
		t.Fatalf("tick errors: %v", rep.Errors)
	}
	done := make(chan struct{})
	go func() { _ = r.Run(ctx); close(done) }()

	deadline := time.Now().Add(20 * time.Second)
	for {
		pending := 0
		for _, tg := range []string{"cloud", "nas"} {
			for _, row := range listTickRuns(t, env, "backup", tg) {
				if row.Status == string(status.Running) {
					t.Fatalf("backup/%s row %d is RUNNING at 09:00 (P73: nothing runs in the daytime)", tg, row.ID)
				}
				if row.Status == string(status.Queued) {
					pending++
				}
			}
		}
		if pending == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d backup rows still QUEUED after 20 s", pending)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done

	for _, tg := range []string{"cloud", "nas"} {
		seen := false
		for _, row := range listTickRuns(t, env, "backup", tg) {
			if row.ScheduledFor.Equal(nextDue) {
				t.Fatalf("backup/%s: tonight's occurrence %v was queued before it was due", tg, nextDue)
			}
			if !row.ScheduledFor.Equal(missedDue) {
				continue
			}
			seen = true
			if row.Status != string(status.Missed) || row.StatusReason == nil || *row.StatusReason != "budget" {
				t.Fatalf("backup/%s last night: status %s reason %v, want MISSED/budget", tg, row.Status, row.StatusReason)
			}
			if row.StartedAt != nil {
				t.Fatalf("backup/%s last night started at %v, want no start", tg, row.StartedAt)
			}
		}
		if !seen {
			t.Fatalf("backup/%s: no row for the missed night %v", tg, missedDue)
		}
	}
}
