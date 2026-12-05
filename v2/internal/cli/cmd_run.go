package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/winsys"
)

// RunOps is the seam used by `run` (22 s6.2; 07 s3.1, s6.2, s6.17). The live implementation is in runops_live.go;
// tests fake it.
type RunOps interface {
	// Enqueue writes manual QUEUED rows (07 s6.2). runner.ErrBusy when the (job, target) is already queued or running.
	Enqueue(ctx context.Context, m runner.ManualRequest) ([]runner.OccurrenceResult, error)
	// AcquireLock takes backup.lock once (07 s6.17). runner.ErrLockHeld when another process holds it.
	AcquireLock() (RunLock, error)
	// RunForeground runs the request now while the caller holds the lock (07 s6.17; it sweeps and enqueues itself).
	RunForeground(ctx context.Context, m runner.ManualRequest) (runner.ForegroundResult, error)
	// RowInfo reads one terminal pass row for the per-row output line (22 s6.2 step 6). PROPOSED seam, see A4-T report.
	RowInfo(ctx context.Context, rowID int64) (RunRowInfo, error)
}

// RunLock is the held backup.lock (07 s3.1 `(*Lock).Release()`).
type RunLock interface {
	Release() error
}

// RunRowInfo is what the CLI prints for one terminal pass row (22 s6.2 step 6). PROPOSED, see A4-T report.
type RunRowInfo struct {
	Scope      string // "FY26-27" or "whole drive"
	Status     string // raw status of 03 s4 (e.g. "SUCCESS")
	Reason     string
	Files      int64
	Bytes      int64
	FaultTitle string
}

// runUsage is the usage text of `aam run` (22 s6.2).
const runUsage = "Usage: aam run <backup|weekly_audit|maintenance|weekly_report|monthly_report> [--target <cloud|nas>]"

// runJobs are the jobs of 03 s1 that `run` accepts.
var runJobs = map[string]bool{
	"backup": true, "weekly_audit": true, "maintenance": true, "weekly_report": true, "monthly_report": true,
}

// runTargetJobs need --target; the other jobs forbid it (22 s6.2 step 1).
var runTargetJobs = map[string]bool{"backup": true, "weekly_audit": true}

// cmdRun implements `aam run <job> [--target t]` (22 s6.1 steps 1-8, s6.2, s5 mode table).
// Elevation (step 5) is checked by Run before this function is called.
func cmdRun(env Env, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, runUsage)
		return ExitUsage
	}
	if args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(env.Stdout, runUsage)
		return ExitOK
	}
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // messages are printed below so that they go to the right stream
	targetName := fs.String("target", "", "destination (cloud or nas)")
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(env.Stdout, runUsage)
			return ExitOK
		}
		fmt.Fprintf(env.Stderr, "%v\n%s\n", err, runUsage)
		return ExitUsage
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(env.Stderr, runUsage)
		return ExitUsage
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(env.Stderr, "unexpected argument %q\n%s\n", fs.Arg(1), runUsage)
		return ExitUsage
	}
	job := fs.Arg(0)
	if !runJobs[job] {
		fmt.Fprintf(env.Stderr, "AAM Backup does not know the job %q.\n%s\n", job, runUsage)
		return ExitUsage
	}
	tgt := *targetName
	if runTargetJobs[job] {
		if tgt == "" {
			fmt.Fprintf(env.Stderr, "%s needs --target <cloud|nas>.\n", job)
			return ExitUsage
		}
		if tgt != "cloud" && tgt != "nas" {
			fmt.Fprintf(env.Stderr, "AAM Backup does not know the destination %q. Use cloud or nas.\n", tgt)
			return ExitUsage
		}
	} else if tgt != "" {
		fmt.Fprintf(env.Stderr, "%s does not take --target.\n", job)
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		// Error-level problems come back inside *config.Invalid (D-214); LoadAndValidate's warnings are not errors.
		msg := printConfigProblems(env.Stderr, err)
		fmt.Fprintf(env.Stderr, "AAM Backup cannot use the settings: %v\n", err)
		_ = env.Win.EventLog(190, "Error", msg)
		return ExitConfig
	}
	if tgt == "nas" && cfg.NAS == nil {
		fmt.Fprintln(env.Stderr, "The NAS is turned off in the settings.")
		return ExitUsage
	}
	if env.Run == nil {
		fmt.Fprintln(env.Stderr, "This version of AAM Backup cannot run jobs from the command line.")
		return ExitFail
	}

	state, err := env.Win.ServiceState(winsys.ServiceName)
	if err != nil {
		fmt.Fprintf(env.Stderr, "AAM Backup could not read the state of the service: %v\n", err)
		return ExitFail
	}
	req := runner.ManualRequest{Job: job, Target: tgt, Actor: "cli:" + env.Win.CurrentUser()}
	ctx := context.Background()
	if state == "running" {
		return runQueue(ctx, env, req)
	}
	return runForeground(ctx, env, req, runTargetJobs[job])
}

// runName is "backup cloud" or "maintenance" (no stray space when there is no target).
func runName(req runner.ManualRequest) string {
	if req.Target == "" {
		return req.Job
	}
	return req.Job + " " + req.Target
}

// queuedLine is printed after a request was queued for the running service.
const queuedLine = "The job is in the queue. AAM Backup starts it in about 1 minute. To see the progress, use the dashboard or `aam status`."

// runQueue hands the request to the running service (22 s6.2 step 3).
func runQueue(ctx context.Context, env Env, req runner.ManualRequest) int {
	res, err := env.Run.Enqueue(ctx, req)
	switch {
	case errors.Is(err, runner.ErrBusy):
		subject := req.Job
		if req.Target != "" {
			subject += " of " + req.Target
		}
		fmt.Fprintf(env.Stderr, "A %s is already waiting or running. AAM Backup did not queue a second one.\n", subject)
		return ExitFail
	case errors.Is(err, store.ErrReaderVersion):
		return dbNewer(env, err)
	case err != nil:
		fmt.Fprintf(env.Stderr, "AAM Backup could not queue %s: %v\n", runName(req), err)
		return ExitFail
	}
	passes := 0
	var first int64
	for _, r := range res {
		passes += len(r.Passes)
		if first == 0 && len(r.RowIDs) > 0 {
			first = r.RowIDs[0]
		}
	}
	if first == 0 {
		fmt.Fprintf(env.Stdout, "AAM Backup did not queue %s. There is nothing to run.\n", runName(req))
		return ExitOK
	}
	fmt.Fprintf(env.Stdout, "Queued %s (%d passes, first row %d)\n", runName(req), passes, first)
	// M2 (CLI flow findings 2026-12-04): the CLI only queues; say so, and where to follow the run.
	fmt.Fprintln(env.Stdout, queuedLine)
	return ExitOK
}

// runForeground runs the request in this process (22 s6.2 step 4). Heavy jobs hold backup.lock for the whole
// run and release it last; light jobs take no lock and no sweep (decided, 22 s5).
func runForeground(ctx context.Context, env Env, req runner.ManualRequest, heavy bool) int {
	if heavy {
		lk, err := env.Run.AcquireLock()
		if errors.Is(err, runner.ErrLockHeld) {
			fmt.Fprintln(env.Stderr, "Another AAM Backup process holds the backup lock. AAM Backup can be at start or at stop. Try again later.")
			return ExitLockHeld
		}
		if err != nil {
			fmt.Fprintf(env.Stderr, "AAM Backup could not get the backup lock: %v\n", err)
			return ExitFail
		}
		defer func() {
			if rerr := lk.Release(); rerr != nil {
				fmt.Fprintf(env.Stderr, "Warning: AAM Backup could not release the backup lock: %v\n", rerr)
			}
		}()
	}

	res, err := env.Run.RunForeground(ctx, req)
	switch {
	case errors.Is(err, context.Canceled):
		fmt.Fprintln(env.Stdout, "Stopped.")
		return ExitFail
	case errors.Is(err, runner.ErrBusy):
		// F-6 (07 s6.17): a QUEUED row of this (job, target), such as the transport retry a failed run leaves
		// for the service, is waiting. It is not doubled; the service runs it (or ends it at its deadline).
		subject := req.Job
		if req.Target != "" {
			subject += " of " + req.Target
		}
		fmt.Fprintf(env.Stderr, "A %s is already waiting or running. AAM Backup did not run a second one.\n", subject)
		fmt.Fprintf(env.Stderr, "To run the waiting job, start AAM Backup (sc start %s). Or look at the runs on the dashboard.\n", winsys.ServiceName)
		return ExitFail
	case errors.Is(err, store.ErrReaderVersion):
		return dbNewer(env, err)
	case err != nil:
		fmt.Fprintf(env.Stderr, "The job failed: %v\n", err)
		return ExitFail
	}
	for _, id := range res.RowIDs {
		info, err := env.Run.RowInfo(ctx, id)
		if err != nil {
			fmt.Fprintf(env.Stderr, "AAM Backup could not read row %d: %v\n", id, err)
			continue
		}
		fmt.Fprintln(env.Stdout, formatRunRow(info))
	}
	if res.AllGood {
		return ExitOK
	}
	fmt.Fprintln(env.Stdout, "The job did not end well. Read the rows above.")
	return ExitFail
}

// formatRunRow is the per-row output line (22 s6.2 step 6).
func formatRunRow(info RunRowInfo) string {
	label := status.Label(status.Status(info.Status), info.Reason, 0)
	line := fmt.Sprintf("%s: %s (%d files, %d bytes)", info.Scope, label, info.Files, info.Bytes)
	if info.FaultTitle != "" {
		line += " - " + info.FaultTitle
	}
	return line
}

// dbNewer is the exit for store.ErrReaderVersion (22 s6.1 step 8).
func dbNewer(env Env, err error) int {
	fmt.Fprintln(env.Stderr, "The database needs a newer version of AAM Backup. Use the installer of the newer version.")
	_ = env.Win.EventLog(191, "Error", err.Error())
	return ExitDBNewer
}
