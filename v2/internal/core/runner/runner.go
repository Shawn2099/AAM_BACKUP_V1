package runner

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/audit"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/core/verify"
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

// ReportRunner runs one weekly_report or monthly_report row (spec 07 s6.14, 16 s3): report.Run bound to
// its Deps. It returns "SUCCESS" or "FAILED" with a fault code (AAM-MAIL-01/02, AAM-SYS-13).
type ReportRunner func(ctx context.Context, kind report.Kind, scheduledFor time.Time) (status, faultCode string)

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

	// Clock is the clock checker of the prepare clock gate (07 s6.5 step 1, 27 s6.2). It runs for
	// fy-mode rows only. Nil means no gate: every FY action is allowed, as before M4-C16b.
	Clock *clockcheck.Checker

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
}

// MinFreeRuntimeBytes is the runtime free-space floor (spec 03 s9: 1 GiB). Below it, or when the free space
// cannot be read, a prepare or run-folder step fails with AAM-SYS-05.
const MinFreeRuntimeBytes = int64(1) << 30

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
	if d.Sleep == nil {
		d.Sleep = realSleep
	}
	if d.DiskFree == nil {
		d.DiskFree = winsys.RealDiskFree{}.DiskFreeBytes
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

// runtimeFreeFault is the runtime free-space check of spec 07 s6.5 step 3: "" when DiskFree(Paths.Root) is at
// least MinFreeRuntimeBytes, AAM-SYS-05 when it is below the floor or cannot be read.
func (r *Runner) runtimeFreeFault() string {
	free, err := r.d.DiskFree(r.d.Paths.Root)
	if err != nil || free < MinFreeRuntimeBytes {
		if r.d.Log != nil {
			r.d.Log.Warn("runtime_disk_low", applog.KeyEvent, applog.EvRunStart, "free_bytes", free, "min_bytes", MinFreeRuntimeBytes, "err", errString(err))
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
		return s == status.Verified || s == status.PendingBackup
	default:
		return s == status.Success
	}
}

// transferBWLimit returns the --bwlimit of a transfer row (spec 07 s6.10.6, 01 config). A NAS row
// uses nas.bwlimit. A cloud row uses the value frozen at enqueue in detail.first_upload.bwlimit when
// present; otherwise the seed limit while the cloud target is in first-upload state, else
// cloud.bwlimit. An empty result means no --bwlimit flag.
func (r *Runner) transferBWLimit(ctx context.Context, row store.Run, kind rclone.Kind, cfg *config.Config) string {
	if kind != rclone.KindGCS {
		if cfg.NAS != nil {
			return cfg.NAS.BWLimit
		}
		return ""
	}
	if bw, ok := firstUploadBWLimit(row.DetailJSON); ok {
		return bw
	}
	fu, _ := FirstUploadState(ctx, r.d.Store, row.Target)
	if fu {
		return effectiveSeedBWLimit(cfg)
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
	// weekly_audit rows run as one audit.Run per occurrence, not row by row (spec 07 s6.3 step 4).
	// The audit driver does the head check of each row through RowWriter.
	if row.Job == "weekly_audit" && r.d.Audit != nil {
		r.executeAuditOccurrence(ctx, row)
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

	r.executeBackupRow(ctx, row)
}

func (r *Runner) executeBackupRow(ctx context.Context, row store.Run) {
	now := r.now()
	// spec 07 s5.1 T10 (RUN-290): a fy-mode row without an FY cannot run; no rclone call.
	if r.fyRowShapeMismatch(row) {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(faults.CodeSYS13),
			EndedAt:      now,
		}, false)
		return
	}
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
		// spec 07 T10: the run folder failure is AAM-SYS-05 when the runtime disk is short, else AAM-SYS-13.
		code := r.runtimeFreeFault()
		if code == "" {
			code = faults.CodeSYS13
		}
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(code),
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
	// The terminal tx reads started_at for the good-run rule (05 s6.6); it is the MarkRunning value.
	row.StartedAt = &now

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
	_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.SetPhase(ctx, row.ID, "prepare")
	})
	// spec 07 s6.5 step 1: the clock gate of fy-mode rows runs first in prepare. A SKEWED clock
	// ends the pass FAILED AAM-CLK-03 (not retried) before any NAS wake or guard. Otherwise the
	// verdict decides whether FY actions run in this pass (fyActionsGated, fystate.go).
	if cfg.Source.Mode == fy.ModeFY && r.d.Clock != nil {
		clk := r.checkClock(ctx, log, row, now, clockcheck.ForFY)
		if clk.Kind == clockcheck.KindSkewed {
			_ = r.finishTerminal(ctx, row, store.Terminal{
				Status:       string(status.Failed),
				StatusReason: "fault",
				FaultCode:    ptrStr(faults.CodeCLK03),
				EndedAt:      r.now(),
			}, false)
			return
		}
		ctx = withFYActions(ctx, clk.AllowsFYActions())
	}
	// spec 07 s6.5 step 3: runtime free space is checked before Target.Prepare (no NAS wake on a full disk).
	if code := r.runtimeFreeFault(); code != "" {
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(code),
			EndedAt:      r.now(),
		}, false)
		return
	}
	if stopped, err := r.prepareWithRetry(ctx, log, tgt); err != nil {
		if stopped {
			// spec 07 s6.13: the stop write uses a fresh context, the stopped ctx would fail it.
			_ = r.finishTerminal(context.Background(), row, store.Terminal{
				Status:       string(status.Abandoned),
				StatusReason: r.stopReason(),
				EndedAt:      r.now(),
			}, false)
			return
		}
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

	if _, ok := r.budgetOf(row).limit(rclone.StepLimitVersion); !ok {
		_ = r.finishTerminal(ctx, row, budgetMissedTerminal(r.now()), false)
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

	mode := guard.ModeSync
	maxDelete := int64(cfg.Guards.MaxDeleteFiles)
	var decisionID int64
	var verdicts []guard.Verdict
	var plannedReal, destFiles *int64

	if r.d.EnableGuards {
		gr := r.runGuardsAndPlan(ctx, row, tgt, rdir, cfg)
		if !gr.Proceed {
			if gr.Terminal != nil {
				// gr.Retry carries the measurement's transport decision (D-060); the fault code rule
				// still applies for the guard failures that do not set it.
				_ = r.finishTerminalRetry(ctx, row, *gr.Terminal, gr.Retry || faultRetryable(*gr.Terminal))
			}
			return
		}
		mode = gr.Mode
		maxDelete = gr.MaxDelete
		decisionID = gr.DecisionID
		verdicts = gr.Verdicts
		plannedReal, destFiles = &gr.PlannedReal, &gr.DestFiles
		patch := map[string]any{"verdicts": verdicts}
		// spec 03 s3.6 `plan`: persisted BEFORE the transfer so a crash mid-sync still
		// leaves max_delete for the fail-safe delete accounting (sumDeletedFailSafe).
		for _, v := range verdicts {
			if v.Guard == "G3" {
				patch["plan"] = v.Metrics
			}
		}
		if vb, err := json.Marshal(patch); err == nil {
			_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
				return tx.MergeDetail(ctx, row.ID, string(vb))
			})
		}
	}

	// Transfer-start check (spec 07 s6.4): no time left means MISSED/budget in phase plan, no transfer.
	if budgetGone(row.DeadlineAt, r.now()) {
		_ = r.finishTerminal(ctx, row, budgetMissedTerminal(r.now()), false)
		return
	}
	syncStarted := r.now()
	_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.StartTransfer(ctx, row.ID, syncStarted)
	})
	var decPtr *int64
	if decisionID > 0 {
		decPtr = &decisionID
	}
	_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.SetMode(ctx, row.ID, string(mode), decPtr)
	})

	pass := target.Pass{FY: row.FY}
	src := cfg.Source.Path
	if cfg.Source.Mode == "fy" && row.FY != "" {
		src = filepath.Join(cfg.Source.Path, row.FY)
	}
	remote := tgt.Remote(pass)
	bwLimit := r.transferBWLimit(ctx, row, rcloneKind(tgt.Kind()), cfg)
	noOutMins := cfg.Rclone.NoOutputMinutes

	limit := transferHours(row, rcloneKind(tgt.Kind()), cfg)
	limit = transferMaxDuration(limit, row.DeadlineAt, syncStarted)

	// spec 07 s6.8.2: the NAS --backup-dir is the target's VersionsDir for this pass; cloud has none.
	var backupDir string
	if v, ok := tgt.(target.Versioned); ok {
		backupDir = v.VersionsDir(row.FY, syncStarted)
	}

	args, buildErr := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rcloneKind(tgt.Kind()),
		Mode:        string(mode),
		Src:         src,
		Remote:      remote,
		RunDir:      rdir.Path,
		Tree:        rclone.TreeOpts{WholeDrive: cfg.Source.Mode == "whole_drive"},
		MaxDelete:   maxDelete,
		MaxDuration: limit,
		BwLimit:     bwLimit,
		BackupDir:   backupDir,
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

	// spec 07 s6.8.3: the NAS leg writes copied.txt in the run folder through the transfer Handler.
	// The cloud leg gets no Handler, so its run folder and transfer are unchanged.
	var (
		copied  *copiedFile
		handler rclone.Handler
	)
	if rcloneKind(tgt.Kind()) == rclone.KindSMB {
		cf, cerr := newCopiedFile(rdir.Path)
		if cerr != nil {
			_ = r.finishTerminal(ctx, row, store.Terminal{
				Status:       string(status.Failed),
				StatusReason: "fault",
				FaultCode:    ptrStr(faults.CodeSYS13),
				EndedAt:      r.now(),
			}, false)
			return
		}
		copied = cf
		handler = cf
	}

	// Hard kill at deadline_at + HardKillGrace (spec 07 s6.8.2); --max-duration ends the run first.
	var hardDeadline time.Time
	if row.DeadlineAt != nil {
		hardDeadline = row.DeadlineAt.Add(HardKillGrace)
	}
	res, runErr := r.d.Tool.Run(ctx, rclone.Request{
		Step:          "transfer",
		Args:          args,
		Env:           tgt.Env(),
		RunDir:        rdir.Path,
		StallWatch:    true,
		NoOutputLimit: time.Duration(noOutMins) * time.Minute,
		HardDeadline:  hardDeadline,
		Redact:        tgt.RedactValues(),
		Handler:       handler,
	})
	if copied != nil {
		if cerr := copied.Close(); cerr != nil {
			log.Warn("copied_txt_write_failed", "err", cerr.Error())
		}
	}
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
		reason := r.stopReason()
		_ = r.finishTerminal(context.Background(), row, store.Terminal{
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

	finalStatus := out.Status
	finalReason := out.Reason
	finalFault := out.Fault

	if mode == guard.ModeCopyOnly && (finalStatus == string(status.Success) || finalStatus == string(status.LockedFiles)) {
		finalStatus = string(status.CopyOnly)
		finalReason = "g3"
		finalFault = faults.CodeDEL01
	}

	if bsVerdict, cancelDec := guard.Backstop(mode, res.Summary.MaxDeleteHit, decisionID); bsVerdict != nil {
		verdicts = append(verdicts, *bsVerdict)
		if cancelDec > 0 {
			_ = r.d.Store.MarkDecision(ctx, cancelDec, "CANCELLED", nil)
		}
	}

	var ft, bt, fd, errs *int64
	if res.Stats != nil {
		ft = &res.Stats.Transfers
		bt = &res.Stats.Bytes
		fd = &res.Stats.Deletes
		errs = &res.Stats.Errors
	}

	detail := map[string]any{
		"exit_code": res.Exit,
	}
	if len(verdicts) > 0 {
		detail["verdicts"] = verdicts
	}

	if r.d.EnableGuards && (finalStatus == string(status.Success) || finalStatus == string(status.LockedFiles) || finalStatus == string(status.CopyOnly)) {
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
			return tx.SetPhase(ctx, row.ID, "verify")
		})
		dv, aborted := r.runDailyVerify(ctx, tgt, rcloneKind(tgt.Kind()), src, remote, rdir.Path, rclone.TreeOpts{WholeDrive: cfg.Source.Mode == "whole_drive"}, syncStarted, res)
		if aborted {
			_ = r.finishTerminal(context.Background(), row, store.Terminal{
				Status:       string(status.Abandoned),
				StatusReason: r.stopReason(),
				EndedAt:      r.now(),
			}, false)
			return
		}
		if dv != nil {
			detail["verify"] = dv
			if !dv.Pass {
				detail["verify_transfer_status"] = finalStatus
				finalStatus = string(status.CheckFailed)
				finalReason = dv.Reason
				finalFault = dv.Fault
			}
		}
	}

	var errCount int64
	if errs != nil {
		errCount = *errs
	}
	deletesHeld := !(mode == guard.ModeSync && finalStatus == string(status.Success) && errCount == 0)
	detail["deletes_held"] = deletesHeld

	// spec 07 s6.8.3: locked-file evidence. Only a transfer that ran to its end has a complete stderr
	// parse; a spawn error or a killed run leaves locked_count and locked_paths out (unknown, not zero).
	if res.SpawnErr == nil && res.Killed == "" {
		if err := recordLockedEvidence(detail, rdir, res.Summary.LockedPaths); err != nil {
			log.Warn("locked_evidence_write_failed", "err", err.Error())
			delete(detail, "locked_count")
			delete(detail, "locked_paths")
		}
	}

	if decisionID > 0 && mode == guard.ModeSync && status.IsGood("backup", status.Status(finalStatus)) {
		_ = r.d.Store.MarkDecision(ctx, decisionID, "USED", &row.ID)
	}

	r.postVersionsPurge(ctx, row, tgt, log)

	patchBytes, _ := json.Marshal(detail)
	_ = r.finishTerminal(ctx, row, store.Terminal{
		Status:           finalStatus,
		StatusReason:     finalReason,
		FaultCode:        ptrStr(finalFault),
		EndedAt:          r.now(),
		FilesTransferred: ft,
		BytesTransferred: bt,
		FilesDeleted:     fd,
		PlannedDeletes:   plannedReal,
		DestFiles:        destFiles,
		Errors:           errs,
		DetailPatch:      string(patchBytes),
	}, true)
}

func (r *Runner) runDailyVerify(
	ctx context.Context,
	tgt target.Target,
	kind rclone.Kind,
	src, remote, runDir string,
	tree rclone.TreeOpts,
	syncStarted time.Time,
	transferRes rclone.Result,
) (*verify.DailyVerdict, bool) {
	var transfers *int64
	if transferRes.Stats != nil {
		t := transferRes.Stats.Transfers
		transfers = &t
	}
	run, skipped, preV := verify.DailyPrecheck(tgt.Kind(), int(transferRes.Summary.CopiedCount), transfers)
	if !run {
		if preV != nil && skipped != "" {
			preV.Skipped = skipped
		}
		return preV, false
	}

	args, err := rclone.BuildCheck(kind, src, remote, runDir, tree)
	if err != nil {
		return &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: faults.CodeCHK02}, false
	}
	res, err := r.d.Tool.Run(ctx, rclone.Request{
		Step:       "check",
		Args:       args,
		Env:        tgt.Env(),
		RunDir:     runDir,
		Limit:      StepLimitCheck,
		StallWatch: true,
		Redact:     tgt.RedactValues(),
	})
	if err != nil {
		return &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: faults.CodeCHK02}, false
	}
	if res.Killed == "stop" {
		return nil, true
	}

	var entries []verify.Entry
	var diffParsed bool
	if f, ferr := os.Open(filepath.Join(runDir, "diff.txt")); ferr == nil {
		comb, perr := rclone.ParseCombined(f)
		_ = f.Close()
		if perr == nil {
			diffParsed = true
			var needTimes []string
			for _, e := range comb.Entries {
				entries = append(entries, verify.Entry{Sym: verify.Sym(e.Sym), Path: e.Path})
				if e.Sym == '+' || e.Sym == '*' {
					needTimes = append(needTimes, e.Path)
				}
			}
			var srcTimes map[string]verify.TimeInfo
			if len(needTimes) > 0 {
				mt := r.sourceFS().Mtimes(src, needTimes)
				srcTimes = make(map[string]verify.TimeInfo, len(mt))
				for p, info := range mt {
					if !info.Missing && info.Err == nil {
						srcTimes[verify.NormPath(p)] = verify.TimeInfo{T: info.T, Known: true}
					}
				}
			}
			locked := make(map[string]bool, len(transferRes.Summary.LockedPaths))
			for _, lp := range transferRes.Summary.LockedPaths {
				locked[verify.NormPath(lp)] = true
			}
			dv := verify.DecideDaily(verify.DailyInput{
				Exit:          res.Exit,
				Killed:        res.Killed,
				SpawnErr:      res.SpawnErr != nil,
				DiffParsed:    diffParsed,
				Entries:       entries,
				SourceTimes:   srcTimes,
				Locked:        locked,
				SyncStartedAt: syncStarted,
			})
			return &dv, false
		}
	}

	dv := verify.DecideDaily(verify.DailyInput{
		Exit:          res.Exit,
		Killed:        res.Killed,
		SpawnErr:      res.SpawnErr != nil,
		DiffParsed:    false,
		SyncStartedAt: syncStarted,
	})
	return &dv, false
}

// transferHours is the --max-duration ceiling before the row deadline is applied: cloud.max_hours for
// cloud, nas.max_hours for NAS, and the first-upload session budget for a NAS first upload.
func transferHours(row store.Run, kind rclone.Kind, cfg *config.Config) time.Duration {
	hours := cfg.Cloud.MaxHours
	if kind == rclone.KindSMB && cfg.NAS != nil {
		hours = cfg.NAS.MaxHours
		if row.DeadlineAt != nil && strings.Contains(row.DetailJSON, `"first_upload"`) {
			hours = max(hours, FirstUploadSessionHours)
		}
	}
	if hours <= 0 {
		hours = 6
	}
	return time.Duration(hours) * time.Hour
}
