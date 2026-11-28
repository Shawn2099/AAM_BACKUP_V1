// Package runner executes backup passes, manages the DB run queue, and coordinates workers.
package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"aam/internal/applog"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/runlog"
	"aam/internal/store"
)

// RcloneRunner abstracts *rclone.Tool for runner.
type RcloneRunner interface {
	Run(ctx context.Context, req rclone.Request) (rclone.Result, error)
	CheckVersion(ctx context.Context, runDir string) (version string, fault string)
}

// PassConfig holds the M0 parameters for running a single manual pass.
type PassConfig struct {
	SourcePath   string
	WholeDrive   bool
	MaxHours     int
	MaxDelete    int64
	BWLimit      string
	RunLogsDir   string
	AppVersion   string
	BootID       string
	PID          int
	Now          func() time.Time
	NoOutputMins int
}

// PassResult summarizes the outcome of RunM0Pass.
type PassResult struct {
	RunID  int64
	RunDir string
	Status string
	Reason string
	Fault  string
}

// RunM0Pass executes one M0 manual backup pass: insert QUEUED -> mark RUNNING -> prepare -> sync -> classify -> finish.
func RunM0Pass(
	ctx context.Context,
	db *store.DB,
	tool RcloneRunner,
	tgt target.Target,
	cfg PassConfig,
	log *slog.Logger,
) (PassResult, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if log == nil {
		log = applog.Discard()
	}

	now := cfg.Now()
	var runID int64
	if err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		runID, err = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       tgt.Name(),
			FY:           "",
			PassOrder:    0,
			Trigger:      "manual",
			ScheduledFor: now,
			Status:       string(status.Queued),
			AppVersion:   cfg.AppVersion,
		})
		return err
	}); err != nil {
		return PassResult{}, fmt.Errorf("runner: insert run: %w", err)
	}

	rdir, err := runlog.Create(cfg.RunLogsDir, now, "backup", tgt.Name(), "", runID)
	if err != nil {
		return PassResult{}, fmt.Errorf("runner: create rundir: %w", err)
	}

	if err := db.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, runID, store.RunStart{
			StartedAt: now,
			BootID:    cfg.BootID,
			PID:       int64(cfg.PID),
			RunDir:    rdir.Path,
		})
	}); err != nil {
		return PassResult{}, fmt.Errorf("runner: mark running: %w", err)
	}

	runLogPath, _ := rdir.File("run.jsonl")
	runLogger, runCloser, err := applog.WithRunFile(log, runLogPath)
	if err == nil {
		defer runCloser.Close()
		log = runLogger
	}
	log.Info("run started", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, runID, applog.KeyTarget, tgt.Name())

	finishWith := func(st, reason, fault string, res *rclone.Result) (PassResult, error) {
		var ft, bt, fd, errs *int64
		var patch string
		if res != nil {
			patch = fmt.Sprintf(`{"exit_code":%d}`, res.Exit)
			if res.Stats != nil {
				ft = &res.Stats.Transfers
				bt = &res.Stats.Bytes
				fd = &res.Stats.Deletes
				errs = &res.Stats.Errors
			}
		}
		var faultPtr *string
		if fault != "" {
			faultPtr = &fault
		}
		wErr := db.Write(ctx, func(tx *store.Tx) error {
			return tx.Finish(ctx, runID, store.Terminal{
				Status:           st,
				StatusReason:     reason,
				FaultCode:        faultPtr,
				EndedAt:          cfg.Now(),
				FilesTransferred: ft,
				BytesTransferred: bt,
				FilesDeleted:     fd,
				Errors:           errs,
				DetailPatch:      patch,
			})
		})
		if wErr != nil {
			return PassResult{}, wErr
		}
		log.Info("run finished", applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, runID, "status", st, "reason", reason)
		return PassResult{RunID: runID, RunDir: rdir.Path, Status: st, Reason: reason, Fault: fault}, nil
	}

	// Phase: prepare
	_ = db.Write(ctx, func(tx *store.Tx) error { return tx.SetPhase(ctx, runID, "prepare") })
	if err := tgt.Prepare(ctx, log, target.PrepareOptions{}); err != nil {
		fault := "AAM-SYS-13"
		var fe *target.FaultError
		if errors.As(err, &fe) {
			fault = fe.Code
		}
		return finishWith(string(status.Failed), "fault", fault, nil)
	}

	// Phase: transfer
	_ = db.Write(ctx, func(tx *store.Tx) error { return tx.StartTransfer(ctx, runID, cfg.Now()) })
	_ = db.Write(ctx, func(tx *store.Tx) error { return tx.SetMode(ctx, runID, "SYNC", nil) })

	maxDur := time.Duration(cfg.MaxHours) * time.Hour
	if maxDur <= 0 {
		maxDur = 6 * time.Hour
	}
	args, err := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rclone.Kind(tgt.Kind()),
		Mode:        "SYNC",
		Src:         cfg.SourcePath,
		Remote:      tgt.Remote(target.Pass{}),
		RunDir:      rdir.Path,
		Tree:        rclone.TreeOpts{WholeDrive: cfg.WholeDrive},
		MaxDelete:   cfg.MaxDelete,
		MaxDuration: maxDur,
		BwLimit:     cfg.BWLimit,
	})
	if err != nil {
		return finishWith(string(status.Failed), "fault", "AAM-SYS-13", nil)
	}

	noOut := time.Duration(cfg.NoOutputMins) * time.Minute
	res, runErr := tool.Run(ctx, rclone.Request{
		Step:          "transfer",
		Args:          args,
		Env:           tgt.Env(),
		RunDir:        rdir.Path,
		StallWatch:    true,
		NoOutputLimit: noOut,
		Redact:        tgt.RedactValues(),
	})
	if runErr != nil {
		return finishWith(string(status.Failed), "fault", "AAM-SYS-13", nil)
	}

	tf := rclone.TransportFault(rclone.Kind(tgt.Kind()), res.Summary.FinalAttemptErrors, res.StderrLines)
	out := rclone.Classify(rclone.ClassifyInput{
		R:         res,
		Transport: tf,
	})
	return finishWith(out.Status, out.Reason, out.Fault, &res)
}
