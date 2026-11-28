package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/runlog"
	"aam/internal/store"
)

// Notifier abstracts *notify.Notifier for runner.
type Notifier interface {
	OnRunEnd(ctx context.Context, run store.Run, info notify.RunEndInfo) error
	Raise(ctx context.Context, ev notify.Event) error
	CloseKey(ctx context.Context, key, note string) error
	CloseFor(ctx context.Context, target, fy string, classes []string, note string) ([]string, error)
	Flush(ctx context.Context) error
	Ping(ctx context.Context, kind notify.PingKind)
}

// Deps holds dependencies for Runner.
type Deps struct {
	Store       *store.DB
	Tool        RcloneRunner
	Targets     map[string]target.Target
	Notify      Notifier
	Config      func() *config.Config
	Paths       paths.Paths
	Now         func() time.Time
	Log         *slog.Logger
	BootID      string
	PID         int
	FlagPurpose func() string
}

// Runner manages the DB run queue and heavy/light workers.
type Runner struct {
	d         Deps
	heavyWake chan struct{}
	lightWake chan struct{}
}

// New validates Deps and constructs a Runner.
func New(d Deps) (*Runner, error) {
	if d.Store == nil {
		return nil, errors.New("runner: Store is required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = applog.Discard()
	}
	return &Runner{
		d:         d,
		heavyWake: make(chan struct{}, 1),
		lightWake: make(chan struct{}, 1),
	}, nil
}

func (r *Runner) now() time.Time {
	return r.d.Now()
}

// Wake signals both heavy and light workers non-blockingly.
func (r *Runner) Wake() {
	select {
	case r.heavyWake <- struct{}{}:
	default:
	}
	select {
	case r.lightWake <- struct{}{}:
	default:
	}
}

// Run starts the heavy and light workers and blocks until ctx is cancelled and both stop cleanly.
func (r *Runner) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r.workerLoop(ctx, heavyJobs, r.heavyWake, false)
	}()
	go func() {
		defer wg.Done()
		r.workerLoop(ctx, lightJobs, r.lightWake, true)
	}()
	wg.Wait()
	return nil
}

func (r *Runner) workerLoop(ctx context.Context, jobs []string, wake <-chan struct{}, isLight bool) {
	for {
		if ctx.Err() != nil {
			return
		}
		for {
			if ctx.Err() != nil {
				return
			}
			row, err := r.nextRunnable(ctx, jobs, r.now())
			if err != nil {
				r.d.Log.Error("next runnable failed", applog.KeyEvent, applog.EvRunEnd, "err", err.Error())
				break
			}
			if row == nil {
				break
			}
			r.executeRow(ctx, *row)
		}

		if isLight && r.d.Notify != nil && ctx.Err() == nil {
			_ = r.d.Notify.Flush(ctx)
		}

		var waitDur = TickInterval
		if nb, err := r.earliestNotBefore(ctx, jobs); err == nil && nb != nil {
			if d := nb.Sub(r.now()); d > 0 && d < waitDur {
				waitDur = d
			} else if d <= 0 {
				waitDur = time.Millisecond
			}
		}

		t := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// RunForeground executes a manual request synchronously while the service is stopped.
func (r *Runner) RunForeground(ctx context.Context, m ManualRequest) (ForegroundResult, error) {
	resList, err := r.Enqueue(ctx, m)
	if err != nil {
		return ForegroundResult{}, err
	}
	var allIDs []int64
	allGood := true
	for _, res := range resList {
		for _, id := range res.RowIDs {
			allIDs = append(allIDs, id)
			row, err := r.d.Store.GetRun(ctx, id)
			if err != nil {
				allGood = false
				continue
			}
			r.executeRow(ctx, row)
			after, err := r.d.Store.GetRun(ctx, id)
			if err != nil || !status.IsGood(after.Job, status.Status(after.Status)) {
				allGood = false
			}
		}
	}
	return ForegroundResult{RowIDs: allIDs, AllGood: allGood}, nil
}

func rcloneKind(k string) rclone.Kind {
	if k == "cloud" || k == string(rclone.KindGCS) {
		return rclone.KindGCS
	}
	return rclone.KindSMB
}

func ptrStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *Runner) executeRow(ctx context.Context, row store.Run) {
	now := r.now()
	// Check budget before starting.
	if row.DeadlineAt != nil && !now.Before(*row.DeadlineAt) {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Missed),
			StatusReason: "budget",
			FaultCode:    ptrStr(faults.CodeRUN03),
			EndedAt:      now,
		}, false)
		return
	}

	if row.Job != "backup" {
		// M1 light jobs / audit stub: mark running then complete SUCCESS.
		rdir, err := runlog.Create(r.d.Paths.RunLogsDir(), now, row.Job, row.Target, row.FY, row.ID)
		if err != nil {
			_ = r.finishTerminal(ctx, row, store.Terminal{
				Status:       string(status.Failed),
				StatusReason: "fault",
				FaultCode:    ptrStr(faults.CodeSYS13),
				EndedAt:      r.now(),
			}, false)
			return
		}
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
			return tx.MarkRunning(ctx, row.ID, store.RunStart{
				StartedAt: now,
				BootID:    r.d.BootID,
				PID:       int64(r.d.PID),
				RunDir:    rdir.Path,
			})
		})
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:  string(status.Success),
			EndedAt: r.now(),
		}, false)
		return
	}

	r.executeBackupRow(ctx, row)
}

func (r *Runner) executeBackupRow(ctx context.Context, row store.Run) {
	now := r.now()
	tgt, ok := r.d.Targets[row.Target]
	if !ok {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(faults.CodeSYS13),
			EndedAt:      now,
		}, false)
		return
	}

	rdir, err := runlog.Create(r.d.Paths.RunLogsDir(), now, row.Job, row.Target, row.FY, row.ID)
	if err != nil {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(faults.CodeSYS13),
			EndedAt:      r.now(),
		}, false)
		return
	}

	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, row.ID, store.RunStart{
			StartedAt: now,
			BootID:    r.d.BootID,
			PID:       int64(r.d.PID),
			RunDir:    rdir.Path,
		})
	}); err != nil {
		r.d.Log.Error("mark running failed", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, row.ID, "err", err.Error())
		return
	}

	if r.d.Notify != nil && row.PassOrder == 0 {
		r.d.Notify.Ping(ctx, notify.PingStart)
	}

	runLogPath, _ := rdir.File("run.jsonl")
	runLogger, runCloser, lerr := applog.WithRunFile(r.d.Log, runLogPath)
	log := r.d.Log
	if lerr == nil {
		defer func() { _ = runCloser.Close() }()
		log = runLogger
	}

	cfg := r.d.Config()
	if err := tgt.Prepare(ctx, log, target.PrepareOptions{}); err != nil {
		code := faults.CodeSYS13
		var fe *target.FaultError
		if errors.As(err, &fe) && fe.Code != "" {
			code = fe.Code
		}
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(code),
			EndedAt:      r.now(),
		}, true)
		return
	}

	ver, verFault := r.d.Tool.CheckVersion(ctx, rdir.Path)
	if verFault != "" {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(verFault),
			EndedAt:      r.now(),
		}, false)
		return
	}
	if ver != "" {
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
			return tx.SetRcloneVersion(ctx, row.ID, ver)
		})
	}

	_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.StartTransfer(ctx, row.ID, r.now())
	})
	_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.SetMode(ctx, row.ID, "SYNC", nil)
	})

	pass := target.Pass{FY: row.FY}
	src := cfg.Source.Path
	remote := tgt.Remote(pass)
	maxDelete := int64(cfg.Guards.MaxDeleteFiles)
	bwLimit := cfg.Cloud.SeedBWLimit
	noOutMins := cfg.Rclone.NoOutputMinutes

	limit := time.Duration(cfg.Cloud.MaxHours) * time.Hour
	if limit <= 0 {
		limit = 6 * time.Hour
	}
	if row.DeadlineAt != nil {
		if rem := row.DeadlineAt.Sub(r.now()); rem > 0 && rem < limit {
			limit = rem
		}
	}

	args, buildErr := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rcloneKind(tgt.Kind()),
		Mode:        "SYNC",
		Src:         src,
		Remote:      remote,
		RunDir:      rdir.Path,
		Tree:        rclone.TreeOpts{WholeDrive: cfg.Source.Mode == "whole_drive"},
		MaxDelete:   maxDelete,
		MaxDuration: limit,
		BwLimit:     bwLimit,
	})
	if buildErr != nil {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(faults.CodeSYS13),
			EndedAt:      r.now(),
		}, false)
		return
	}

	res, runErr := r.d.Tool.Run(ctx, rclone.Request{
		Step:          "transfer",
		Args:          args,
		Env:           tgt.Env(),
		RunDir:        rdir.Path,
		StallWatch:    true,
		NoOutputLimit: time.Duration(noOutMins) * time.Minute,
		Redact:        tgt.RedactValues(),
	})
	if runErr != nil {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(faults.CodeSYS13),
			EndedAt:      r.now(),
		}, false)
		return
	}

	if ctx.Err() != nil {
		reason := "stop"
		if r.d.FlagPurpose != nil {
			if fp := r.d.FlagPurpose(); fp == "upgrade" || fp == "rollback" {
				reason = "upgrade"
			}
		}
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Abandoned),
			StatusReason: reason,
			EndedAt:      r.now(),
		}, false)
		return
	}

	firstUpload, _ := FirstUploadState(ctx, r.d.Store, row.Target)
	var tp rclone.Fault
	if res.Exit != 0 {
		tp = rclone.TransportFault(rcloneKind(tgt.Kind()), res.Summary.FinalAttemptErrors, res.StderrLines)
	}
	out := rclone.Classify(rclone.ClassifyInput{
		R:           res,
		Transport:   tp,
		FirstUpload: firstUpload,
	})

	var ft, bt, fd, errs *int64
	if res.Stats != nil {
		ft = &res.Stats.Transfers
		bt = &res.Stats.Bytes
		fd = &res.Stats.Deletes
		errs = &res.Stats.Errors
	}
	patch := fmt.Sprintf(`{"exit_code":%d}`, res.Exit)
	_ = r.finishTerminal(ctx, row, store.Terminal{
		Status:           out.Status,
		StatusReason:     out.Reason,
		FaultCode:        ptrStr(out.Fault),
		EndedAt:          r.now(),
		FilesTransferred: ft,
		BytesTransferred: bt,
		FilesDeleted:     fd,
		Errors:           errs,
		DetailPatch:      patch,
	}, true)
}
