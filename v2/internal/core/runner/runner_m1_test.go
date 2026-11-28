package runner_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

type realStubTarget struct{ name string }

func (s realStubTarget) Name() string                                              { return s.name }
func (s realStubTarget) Kind() string                                              { return "cloud" }
func (s realStubTarget) Root() string                                              { return "aam_gcs:bucket" }
func (s realStubTarget) Remote(target.Pass) string                                 { return "aam_gcs:bucket" }
func (s realStubTarget) Env() []string                                             { return nil }
func (s realStubTarget) Prepare(context.Context, *slog.Logger, target.PrepareOptions) error {
	return nil
}
func (s realStubTarget) FreeBytes(context.Context) (int64, error)                  { return -1, nil }
func (s realStubTarget) DestIsLocal(context.Context, string) (bool, error)         { return false, nil }
func (s realStubTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{}, nil
}
func (s realStubTarget) RedactValues() []string { return nil }

type fakeTool struct {
	exit int
}

func (f fakeTool) Run(_ context.Context, _ rclone.Request) (rclone.Result, error) {
	if f.exit == 0 {
		return rclone.Result{Exit: 0, Stats: &rclone.Stats{}}, nil
	}
	return rclone.Result{Exit: f.exit}, nil
}
func (f fakeTool) CheckVersion(_ context.Context, _ string) (string, string) {
	return "v1.76.0", ""
}

type fakeNotifier struct {
	ended []store.Run
	pings []notify.PingKind
}

func (f *fakeNotifier) OnRunEnd(_ context.Context, r store.Run, _ notify.RunEndInfo) error {
	f.ended = append(f.ended, r)
	return nil
}
func (f *fakeNotifier) Raise(context.Context, notify.Event) error                  { return nil }
func (f *fakeNotifier) CloseKey(context.Context, string, string) error             { return nil }
func (f *fakeNotifier) CloseFor(context.Context, string, string, []string, string) ([]string, error) {
	return nil, nil
}
func (f *fakeNotifier) Flush(context.Context) error          { return nil }
func (f *fakeNotifier) Ping(_ context.Context, k notify.PingKind) { f.pings = append(f.pings, k) }

func newTestRunner(t *testing.T, exit int) (*runner.Runner, *tempenv.Env, *fakeNotifier) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Path = env.SourceDir
	cfg.Source.Mode = "whole_drive"
	cfg.Cloud.Bucket = "bucket"

	ntf := &fakeNotifier{}
	r, err := runner.New(runner.Deps{
		Store: env.DB,
		Tool:  fakeTool{exit: exit},
		Targets: map[string]target.Target{
			"cloud": realStubTarget{name: "cloud"},
		},
		Notify: ntf,
		Config: func() *config.Config { return &cfg },
		Paths:  env.Paths,
		Now:    env.Clock.Now,
		Log:    applog.Discard(),
		BootID: "2026-11-28T00:00:00+05:30",
		PID:    1234,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, env, ntf
}

func TestRUN020_LockAndBusy(t *testing.T) {
	r, _, _ := newTestRunner(t, 0)
	lk, err := r.AcquireLock()
	if err != nil {
		t.Fatalf("AcquireLock: %v", err)
	}
	defer func() { _ = lk.Release() }()

	if _, err := r.AcquireLock(); !errors.Is(err, runner.ErrLockHeld) {
		t.Fatalf("second AcquireLock = %v, want ErrLockHeld", err)
	}
	_ = lk.Release()
	lk2, err := r.AcquireLock()
	if err != nil {
		t.Fatalf("re-acquire after release: %v", err)
	}
	_ = lk2.Release()

	// Busy check
	ctx := context.Background()
	if _, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli"}); !errors.Is(err, runner.ErrBusy) {
		t.Fatalf("second Enqueue = %v, want ErrBusy", err)
	}
}

func TestRUN040_045_SweepAndCrashLoop(t *testing.T) {
	r, env, ntf := newTestRunner(t, 0)
	ctx := context.Background()
	schedFor := env.Clock.Now()

	var id1 int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id1, err = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       "cloud",
			FY:           "",
			PassOrder:    0,
			Trigger:      "scheduled",
			ScheduledFor: schedFor,
			Status:       string(status.Queued),
			AppVersion:   "2.0.0",
		})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id1, store.RunStart{StartedAt: schedFor, BootID: "b1", PID: 1, RunDir: env.Paths.RunLogsDir()})
	})
	if err != nil {
		t.Fatal(err)
	}

	rep, err := r.Sweep(ctx, "")
	if err != nil {
		t.Fatalf("Sweep 1: %v", err)
	}
	if len(rep.Abandoned) != 1 || rep.Abandoned[0] != id1 || len(rep.RetryRows) != 1 {
		t.Fatalf("Sweep 1 rep = %+v", rep)
	}

	// Simulate second crash on the retry row -> crash loop
	retryID := rep.RetryRows[0]
	err = env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, retryID, store.RunStart{StartedAt: schedFor.Add(20 * time.Minute), BootID: "b2", PID: 2, RunDir: env.Paths.RunLogsDir()})
	})
	if err != nil {
		t.Fatal(err)
	}
	rep2, err := r.Sweep(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.CrashLoops) != 1 || rep2.CrashLoops[0] != retryID || len(rep2.RetryRows) != 0 {
		t.Fatalf("Sweep 2 rep = %+v", rep2)
	}
	if len(ntf.ended) < 2 {
		t.Fatalf("expected OnRunEnd notifications, got %d", len(ntf.ended))
	}
}

func TestRUN240_300_MissedBudgetAndForeground(t *testing.T) {
	r, env, ntf := newTestRunner(t, 0)
	ctx := context.Background()

	// Foreground run succeeds
	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
	if err != nil || !fg.AllGood || len(fg.RowIDs) != 1 {
		rw, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
		t.Fatalf("RunForeground: fg=%+v err=%v row=%+v", fg, err, rw)
	}

	// Enqueue an already-expired occurrence -> MISSED/budget when worker runs
	past := env.Clock.Now().Add(-2 * time.Hour)
	_, err = r.EnqueueOccurrence(ctx, runner.OccurrenceWrite{
		Spec: runner.OccurrenceSpec{
			Job:          "backup",
			Target:       "cloud",
			ScheduledFor: past.Add(-8 * time.Hour),
			Trigger:      "scheduled",
			DeadlineAt:   &past,
			EnqueuedAt:   env.Clock.Now(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	wctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- r.Run(wctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := env.DB.ListRuns(ctx, store.RunFilter{Limit: 10})
		if len(rows) >= 2 && rows[0].Status == string(status.Missed) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	rows, _ := env.DB.ListRuns(ctx, store.RunFilter{Limit: 10})
	if rows[0].Status != string(status.Missed) || rows[0].FaultCode == nil || *rows[0].FaultCode != faults.CodeRUN03 {
		t.Fatalf("expected MISSED/AAM-RUN-03, got %+v", rows[0])
	}
	if len(ntf.pings) == 0 {
		t.Fatalf("expected healthcheck pings")
	}
}
