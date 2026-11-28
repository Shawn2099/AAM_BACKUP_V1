package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"aam/internal/app"
	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// liveRunOps is the production RunOps for `aam run` (22 s6.2, 07 s6.17).
//
// Every call opens what it needs and closes it again: the CLI is short-lived, and the service owns the store
// while it runs. The lock is taken before any store is opened (the foreground open may migrate or restore the
// database, which only the lock holder may do). Foreground runs use app.NewForeground, the same composition the
// service uses (guards enabled, review F1), without the scheduler and web parts.
type liveRunOps struct {
	paths paths.Paths
	now   func() time.Time
}

// newLiveRunOps builds the live RunOps used by Main.
func newLiveRunOps(p paths.Paths, now func() time.Time) liveRunOps {
	return liveRunOps{paths: p, now: now}
}

// runSession is one open foreground composition: store, notify, runner and the log.
type runSession struct {
	fg       *app.Foreground
	logClose io.Closer
}

func (s *runSession) close() {
	_ = s.fg.DB.Close()
	_ = s.logClose.Close()
}

// open loads the config, opens the log and the store in mode, and builds the foreground app. Store errors are
// returned unwrapped-or-%w so that errors.Is(err, store.ErrReaderVersion) works in cmd_run.go.
func (o liveRunOps) open(mode store.Mode) (*runSession, error) {
	cfg, _, err := config.LoadAndValidate(o.paths.Config(), config.DefaultEnv())
	if err != nil {
		return nil, fmt.Errorf("config error: %w", err)
	}
	log, logCloser, err := applog.Open(o.paths.LogsDir(), applog.Options{Prefix: "aam", Console: os.Stderr, Now: o.now})
	if err != nil {
		log = applog.Discard()
		logCloser = io.NopCloser(nil)
	}

	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: mode, Root: o.paths.Root, Now: o.now})
	if err != nil && mode == store.ModeService && errors.Is(err, store.ErrNoDatabase) {
		// First run with no backup to restore: create the database (the old M0 fallback, kept).
		db, _, err = store.Open(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: o.paths.Root, Now: o.now})
	}
	if err != nil {
		_ = logCloser.Close()
		return nil, err
	}

	fg, err := app.NewForeground(o.paths, cfg, secrets.Open(o.paths.Secrets(), winsys.DPAPI{}), log, db, o.now)
	if err != nil {
		_ = db.Close()
		_ = logCloser.Close()
		return nil, fmt.Errorf("run setup: %w", err)
	}
	return &runSession{fg: fg, logClose: logCloser}, nil
}

// Enqueue writes the manual QUEUED rows while the service runs (22 s6.2 step 3).
func (o liveRunOps) Enqueue(ctx context.Context, m runner.ManualRequest) ([]runner.OccurrenceResult, error) {
	s, err := o.open(store.ModeTool)
	if err != nil {
		return nil, err
	}
	defer s.close()
	return s.fg.Runner.Enqueue(ctx, m)
}

// AcquireLock takes backup.lock without opening the store (see the type comment).
func (o liveRunOps) AcquireLock() (RunLock, error) {
	lk, err := runner.AcquireLockAt(o.paths.Lock())
	if err != nil {
		return nil, err
	}
	return lk, nil
}

// RunForeground runs the request while the caller holds the lock. Ctrl+C cancels it (22 s6.2 step 5); a cut-short
// run reports context.Canceled so that cmd_run.go prints "Stopped.".
func (o liveRunOps) RunForeground(ctx context.Context, m runner.ManualRequest) (runner.ForegroundResult, error) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	s, err := o.open(store.ModeService)
	if err != nil {
		return runner.ForegroundResult{}, err
	}
	defer s.close()

	res, err := s.fg.Runner.RunForeground(ctx, m)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return res, err
}

// RowInfo reads one terminal pass row for the per-row output line.
func (o liveRunOps) RowInfo(ctx context.Context, rowID int64) (RunRowInfo, error) {
	s, err := o.open(store.ModeTool)
	if err != nil {
		return RunRowInfo{}, err
	}
	defer s.close()

	row, err := s.fg.DB.GetRun(ctx, rowID)
	if err != nil {
		return RunRowInfo{}, err
	}
	info := RunRowInfo{
		Scope:  row.FY,
		Status: row.Status,
		Files:  derefInt64(row.FilesTransferred),
		Bytes:  derefInt64(row.BytesTransferred),
	}
	if info.Scope == "" {
		if row.Job == "backup" || row.Job == "weekly_audit" {
			info.Scope = "whole drive"
		} else {
			info.Scope = row.Job
		}
	}
	if row.StatusReason != nil {
		info.Reason = *row.StatusReason
	}
	if row.FaultCode != nil {
		if f, ok := faults.Lookup(*row.FaultCode); ok {
			info.FaultTitle = f.Title
		}
	}
	return info, nil
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// Compile-time check that the live implementation satisfies the seam.
var _ RunOps = liveRunOps{}
