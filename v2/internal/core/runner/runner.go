package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/audit"
	"aam/internal/core/clockwatch"
	"aam/internal/core/faults"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/flowtrace"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/report"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/winsys"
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

const (
	// ConnectRetries is the number of Prepare retries after the first attempt (spec 07 s9).
	ConnectRetries = 3
	// ConnectRetryWait is the wait between Prepare attempts (spec 07 s9).
	ConnectRetryWait = 30 * time.Second
)

// MaintRunner runs one maintenance row (spec 07 s6.14, s6.15). *maint.Job satisfies it.
type MaintRunner interface {
	Run(ctx context.Context, row store.Run) maint.Result
}

// ReportRunner runs one weekly_report or monthly_report row (spec 07 s6.14, 16 s3): report.RunNoted bound to
// its Deps. It returns "SUCCESS" or "FAILED" with a fault code (AAM-MAIL-01/02, AAM-SYS-13), and a note that
// becomes the SUCCESS row's status reason ("" for none; "not_installed", 2.1 #78).
type ReportRunner func(ctx context.Context, kind report.Kind, scheduledFor time.Time) (status, faultCode, note string)

// Deps holds dependencies for Runner.
type Deps struct {
	Store        *store.DB
	Tool         RcloneRunner
	Targets      map[string]target.Target
	Notify       Notifier
	Source       SourceFS
	Config       func() *config.Config
	Paths        paths.Paths
	Now          func() time.Time
	Log          *slog.Logger
	BootID       string
	PID          int
	FlagPurpose  func() string
	EnableGuards bool

	// Clock is the internet time source of the clock gate (07 s6.5 step 1, 27 s6.2). Nil (with ClockWatch
	// nil) means no gate: every FY action is allowed, as before M4-C16b.
	Clock *clockcheck.Checker

	// ClockWatch applies the clock verdict (P188) and is shared with the scheduler and maintenance.
	// Production sets it. Nil with Clock set: New builds one over Clock.
	ClockWatch *clockwatch.Watcher

	// Maint runs maintenance rows (07 s6.14). Nil keeps the M1 stub that marks a maintenance row
	// SUCCESS without doing anything; production composition always sets it.
	Maint MaintRunner

	// Audit runs weekly_audit occurrences (spec 07 s6.3 step 4, spec 13 s3.2). The runner is its
	// audit.RowWriter. Nil keeps the M1 stub that marks an audit row SUCCESS without checking anything.
	Audit *audit.Job

	// Report runs weekly_report and monthly_report rows (spec 07 s6.14). Nil keeps the M1 stub.
	Report ReportRunner

	// Sleep waits d or until ctx is done; it serves the Prepare connectivity waits (s6.5 step 4).
	// Nil means real time. A test passes the fake clock's Sleep so the waits run on fake time.
	Sleep func(ctx context.Context, d time.Duration) error

	// DiskFree returns the bytes free to the caller on the volume holding path (spec 07 s6.5 step 3,
	// spec 21 DiskFreeBytes). Nil means the Windows call (winsys.RealDiskFree).
	DiskFree func(path string) (int64, error)

	// Snapshots makes the run's one source snapshot and removes recorded leftovers (core/snap, ARCHITECTURE s5).
	// Nil means no snapshot: every run reads the drive and says so.
	Snapshots Snapshotter

	// Trace is the flow trace (P142). Nil writes nothing.
	Trace *flowtrace.Writer

	// CheckNight reports whether the weekly full check of target runs after its backup on the night of
	// scheduledFor (verify.IsCheckNight in production). Nil means never.
	CheckNight func(target string, scheduledFor time.Time) bool

	// ProbeSource is the program's own source-open test of a skip candidate (source.ProbeReadable when nil).
	ProbeSource func(root, rel string, folder bool) (readable bool, detail string)
}

// MinFreeRuntimeBytes is the runtime free-space floor (spec 03 s9: 1 GiB). Below it, or when the free space
// cannot be read, a prepare or run-folder step fails with AAM-SYS-05.
const MinFreeRuntimeBytes = int64(1) << 30

// Runner manages the DB run queue and heavy/light workers.
type Runner struct {
	d         Deps
	heavyWake chan struct{}
	lightWake chan struct{}
	thr       applog.Throttle // rate-limits errors that repeat every worker cycle (F25)
}

// New validates Deps and constructs a Runner.
func New(d Deps) (*Runner, error) {
	if d.Store == nil {
		return nil, errors.New("runner: Store is required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Sleep == nil {
		d.Sleep = realSleep
	}
	if d.DiskFree == nil {
		d.DiskFree = winsys.RealDiskFree{}.DiskFreeBytes
	}
	if d.Log == nil {
		d.Log = applog.Discard()
	}
	if d.ClockWatch == nil && d.Clock != nil {
		wd := clockwatch.Deps{Store: d.Store, Measure: d.Clock, Now: d.Now, Log: d.Log}
		if d.Notify != nil {
			wd.Notify = d.Notify
		}
		d.ClockWatch = clockwatch.New(wd)
	}
	return &Runner{
		d:         d,
		heavyWake: make(chan struct{}, 1),
		lightWake: make(chan struct{}, 1),
	}, nil
}

// runtimeFreeFault is the runtime free-space check of spec 07 s6.5 step 3: "" when DiskFree(Paths.Root) is at
// least MinFreeRuntimeBytes, AAM-SYS-05 when it is below the floor or cannot be read.
func (r *Runner) runtimeFreeFault() string {
	free, err := r.d.DiskFree(r.d.Paths.Root)
	if err != nil || free < MinFreeRuntimeBytes {
		if r.d.Log != nil {
			if err != nil {
				r.d.Log.Warn("runtime disk free unreadable", applog.KeyEvent, "disk", "path", r.d.Paths.Root, "err", err.Error())
			} else {
				r.d.Log.Warn("runtime disk low", applog.KeyEvent, "disk", "path", r.d.Paths.Root, "free_bytes", free, "min_bytes", MinFreeRuntimeBytes)
			}
		}
		return faults.CodeSYS05
	}
	return ""
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// GuardsEnabled reports whether the M2 guards (G1, target guard, G3, daily verify) run on backup rows.
func (r *Runner) GuardsEnabled() bool { return r.d.EnableGuards }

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

// WorkerPanic is a panic in one of the runner's worker goroutines, raised again by Run in the caller's goroutine
// (#48): Value is what the worker panicked with, Stack the worker's stack at the panic.
type WorkerPanic struct {
	Worker string // "heavy" or "light"
	Value  any
	Stack  []byte
}

func (p *WorkerPanic) Error() string {
	return fmt.Sprintf("runner %s worker panic: %v", p.Worker, p.Value)
}

// Run starts the heavy and light workers and blocks until ctx is cancelled and both stop cleanly. A panic in a
// worker (maintenance, reports, audit and notify calls all run inside them) stops the other worker, and Run then
// panics with a *WorkerPanic in the caller's goroutine, where the service's panic guard logs it (#48).
func (r *Runner) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first *WorkerPanic
	)
	worker := func(name string, fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if rec := recover(); rec != nil {
					mu.Lock()
					if first == nil {
						first = &WorkerPanic{Worker: name, Value: rec, Stack: debug.Stack()}
					}
					mu.Unlock()
					cancel()
				}
			}()
			fn()
		}()
	}
	worker("heavy", func() {
		// P151, ARCHITECTURE s5: at service start, delete the recorded leftover snapshots before the first run.
		r.StartupSnapshotCleanup(ctx)
		r.workerLoop(ctx, heavyJobs, r.heavyWake, false)
	})
	worker("light", func() {
		r.sweepUnnotified(ctx) // #57: at service start
		r.workerLoop(ctx, lightJobs, r.lightWake, true)
	})
	wg.Wait()
	if first != nil {
		panic(first)
	}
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
			r.sweepUnnotified(ctx) // #57
			if ferr := r.d.Notify.Flush(ctx); ferr != nil {
				if logNow, repeats := r.thr.Failed("flush", ferr.Error(), r.now()); logNow {
					r.d.Log.Warn("mail flush failed", applog.KeyEvent, applog.EvMail, "err", ferr.Error(), "repeats", repeats)
				}
			} else if r.thr.OK("flush") {
				r.d.Log.Info("mail flush works again", applog.KeyEvent, applog.EvMail)
			}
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

// sweepUnnotified raises the alert of a finished FAILED or BLOCKED row whose run end never reached notify (#57).
func (r *Runner) sweepUnnotified(ctx context.Context) {
	s, ok := r.d.Notify.(notify.UnnotifiedSweeper)
	if !ok || ctx.Err() != nil {
		return
	}
	if _, err := s.SweepUnnotified(ctx, r.now()); err != nil && r.d.Log != nil {
		r.d.Log.Warn("unnotified sweep failed", applog.KeyEvent, applog.EvIncident, "err", err.Error())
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
			if err != nil || !foregroundGood(after.Job, status.Status(after.Status)) {
				allGood = false
			}
		}
	}
	return ForegroundResult{RowIDs: allIDs, AllGood: allGood}, nil
}

// foregroundGood reports whether a finished row counts as good for the foreground exit code. Backup
// rows use status.IsGood. A weekly_audit row is good when the audit verdict is VERIFIED or
// PENDING_BACKUP (the audit driver's own rule). Other jobs are good when they end SUCCESS.
// status.IsGood covers backup rows only, so it cannot answer for the other jobs.
func foregroundGood(job string, s status.Status) bool {
	switch job {
	case "backup":
		return status.IsGood(job, s)
	case "weekly_audit":
		return s == status.Verified || s == status.PendingBackup || s == status.Success // SUCCESS: nothing to compare
	default:
		return s == status.Success
	}
}

// transferBWLimit returns the --bwlimit of a transfer row (01 config): nas.bwlimit for a NAS row,
// cloud.bwlimit for a cloud row. The first-upload seed limit is gone (P58, ARCHITECTURE s15). An empty
// result means no --bwlimit flag.
func transferBWLimit(kind rclone.Kind, cfg *config.Config) string {
	if kind != rclone.KindGCS {
		if cfg.NAS != nil {
			return cfg.NAS.BWLimit
		}
		return ""
	}
	return cfg.Cloud.BWLimit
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

// prepareWithRetry runs Target.Prepare with the connectivity retries of spec 07 s6.5 step 4:
// a retryable AAM-NAS-01 or AAM-NAS-07 is retried up to ConnectRetries times, ConnectRetryWait
// apart (4 attempts in all). Any other error ends the retries at once. stopped is true when the
// row was stopped during a wait; the caller then ends the row ABANDONED.
func (r *Runner) prepareWithRetry(ctx context.Context, log *slog.Logger, tgt target.Target) (bool, error) {
	for retries := 0; ; retries++ {
		err := tgt.Prepare(ctx, log, target.PrepareOptions{})
		if err == nil || retries >= ConnectRetries || !connectRetryable(err) {
			return false, err
		}
		log.Warn("prepare_retry", "attempt", retries+1, "wait", ConnectRetryWait.String(), "err", err.Error())
		if werr := r.d.Sleep(ctx, ConnectRetryWait); werr != nil {
			return true, werr
		}
	}
}

// connectRetryable reports whether err is a retryable NAS connectivity fault (spec 07 s6.5 step 4).
// NAS-02 is excluded: the wake already waited WakeTimeout (spec 12 s3.1).
func connectRetryable(err error) bool {
	var fe *target.FaultError
	if !errors.As(err, &fe) || !fe.Retryable {
		return false
	}
	return fe.Code == faults.CodeNAS01 || fe.Code == faults.CodeNAS07
}

// realSleep waits d of real time or until ctx is done.
func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (r *Runner) executeRow(ctx context.Context, row store.Run) {
	now := r.now()
	// A destination switched off after its row was queued does not run (P183).
	if r.skipOffTarget(ctx, row) {
		return
	}
	// weekly_audit rows run as one audit.Run per occurrence, not row by row (spec 07 s6.3 step 4).
	// The audit driver does the head check of each row through RowWriter.
	if row.Job == "weekly_audit" && r.d.Audit != nil {
		r.executeAuditOccurrence(ctx, row)
		return
	}
	// A backup row runs with the other runnable rows of its occurrence as one run (pipeline.go), which does its
	// own head check per row.
	if row.Job == "backup" {
		r.executeBackupRun(ctx, row)
		return
	}
	// Head check before any phase (spec 07 s6.4): backup and weekly_audit rows need more than
	// BudgetMinRemaining left. Light rows (reports, maintenance) skip it and run late; MISSED is not
	// allowed for them (03 s4.1), see headBudgetGone.
	if row.DeadlineAt != nil && headBudgetGone(row, now) {
		_ = r.finishTerminal(ctx, row, budgetMissedTerminal(now), false)
		return
	}

	if row.Job == "maintenance" && r.d.Maint != nil {
		r.executeMaintenanceRow(ctx, row, now)
		return
	}
	if (row.Job == "weekly_report" || row.Job == "monthly_report") && r.d.Report != nil {
		r.executeReportRow(ctx, row, now)
		return
	}
	if row.Job != "backup" {
		// M1 light jobs / audit stub: mark running then complete SUCCESS.
		rdir, err := runlog.Create(r.d.Paths.RunLogsDir(), now, row.Job, row.Target, row.FY, row.ID)
		if err != nil {
			r.logRunFolderErr(row, err)
			_ = r.finishTerminal(ctx, row, store.Terminal{
				Status:       string(status.Failed),
				StatusReason: "fault",
				FaultCode:    ptrStr(faults.CodeSYS13),
				EndedAt:      r.now(),
			}, false)
			return
		}
		r.warnWrite("mark running", row.ID, r.d.Store.Write(ctx, func(tx *store.Tx) error {
			return tx.MarkRunning(ctx, row.ID, store.RunStart{
				StartedAt: now,
				BootID:    r.d.BootID,
				PID:       int64(r.d.PID),
				RunDir:    rdir.Path,
			})
		}))
		// weekly_audit does not end SUCCESS (status.Allowed): with no audit job wired, the stub fails the
		// row with AAM-SYS-13 instead of writing an illegal terminal that would leave it RUNNING.
		term := store.Terminal{Status: string(status.Success), EndedAt: r.now()}
		if row.Job == "weekly_audit" {
			term = store.Terminal{
				Status:       string(status.Failed),
				StatusReason: "fault",
				FaultCode:    ptrStr(faults.CodeSYS13),
				EndedAt:      r.now(),
			}
		}
		if err := r.finishTerminal(ctx, row, term, false); err != nil {
			r.d.Log.Error("finish stub row failed", applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, row.ID, "err", err.Error())
		}
		return
	}

}

// transferHours is the --max-duration ceiling before the row deadline is applied: cloud.max_hours for
// cloud, nas.max_hours for NAS. The 10-hour first-upload session is gone (P58, ARCHITECTURE s15).
func transferHours(kind rclone.Kind, cfg *config.Config) time.Duration {
	hours := cfg.Cloud.MaxHours
	if kind == rclone.KindSMB && cfg.NAS != nil {
		hours = cfg.NAS.MaxHours
	}
	if hours <= 0 {
		hours = 6
	}
	return time.Duration(hours) * time.Hour
}

// warnWrite logs a run-detail write that failed and used to be dropped (F22). The row keeps its status; the flow
// trace still has the fact.
func (r *Runner) warnWrite(what string, id int64, err error) {
	if err != nil {
		r.d.Log.Warn("run detail not written", applog.KeyRunID, id, "what", what, "err", err.Error())
	}
}

// logRunFolderErr records why a run folder could not be created: path, permission or disk text (F8). The row ends
// FAILED as before.
func (r *Runner) logRunFolderErr(row store.Run, err error) {
	r.d.Log.Error("run folder not created", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, row.ID, applog.KeyJob, row.Job,
		applog.KeyTarget, row.Target, applog.KeyFY, row.FY, "dir", r.d.Paths.RunLogsDir(), "err", err.Error())
}
