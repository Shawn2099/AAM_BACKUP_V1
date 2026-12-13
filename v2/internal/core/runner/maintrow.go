package runner

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"aam/internal/applog"
	"aam/internal/core/faults"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/report"
	"aam/internal/runlog"
	"aam/internal/store"
)

// executeMaintenanceRow runs a maintenance row through Deps.Maint (spec 07 s6.14). The row is marked
// RUNNING, maint.Run does the steps of s6.15, and the terminal row takes its status and fault from the
// Result (a FAILED result without a fault is AAM-SYS-13). The clock verdict goes to detail.clock. A
// stop (context done) ends the row ABANDONED with the stop or upgrade reason (s6.13) and no follow-up.
func (r *Runner) executeMaintenanceRow(ctx context.Context, row store.Run, now time.Time) {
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
	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, row.ID, store.RunStart{
			StartedAt: now,
			BootID:    r.d.BootID,
			PID:       int64(r.d.PID),
			RunDir:    rdir.Path,
		})
	}); err != nil {
		r.markRunningFailed(ctx, row, rdir.Path, err)
		return
	}

	res := r.d.Maint.Run(ctx, row)
	if ctx.Err() != nil {
		_ = r.finishTerminal(context.Background(), row, store.Terminal{
			Status:       string(status.Abandoned),
			StatusReason: r.stopReason(),
			EndedAt:      r.now(),
		}, false)
		return
	}

	term := store.Terminal{
		Status:  string(status.Success),
		EndedAt: r.now(),
	}
	if res.Status != maint.StatusSuccess {
		fault := res.Fault
		if fault == "" {
			fault = faults.CodeSYS13
		}
		term.Status = string(status.Failed)
		term.StatusReason = "fault"
		term.FaultCode = ptrStr(fault)
	}
	if patch, err := json.Marshal(map[string]any{"clock": res.Clock.DetailJSON()}); err == nil {
		term.DetailPatch = string(patch)
	}
	_ = r.finishTerminal(ctx, row, term, false)
}

// executeReportRow runs a weekly_report or monthly_report row through Deps.Report (spec 07 s6.14). The
// row is marked RUNNING in phase run, the report function renders and sends the mail, and the terminal
// row takes SUCCESS, or FAILED with the fault the report function returns (AAM-SYS-13 when it names none).
// A stop ends the row ABANDONED; the sweep retries it inside LightJobWindow. The only follow-up a report row
// writes is the mail retry (2.1 #56, retryPlan).
func (r *Runner) executeReportRow(ctx context.Context, row store.Run, now time.Time) {
	kind := report.KindWeekly
	if row.Job == "monthly_report" {
		kind = report.KindMonthly
	}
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
	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := tx.MarkRunning(ctx, row.ID, store.RunStart{
			StartedAt: now,
			BootID:    r.d.BootID,
			PID:       int64(r.d.PID),
			RunDir:    rdir.Path,
		}); err != nil {
			return err
		}
		return tx.SetPhase(ctx, row.ID, "run")
	}); err != nil {
		r.markRunningFailed(ctx, row, rdir.Path, err)
		return
	}

	// The report mail is stored with this row's Run id (report.WithRunID), not 0.
	st, fault, note := r.d.Report(report.WithRunID(ctx, row.ID), kind, row.ScheduledFor)
	if ctx.Err() != nil {
		_ = r.finishTerminal(context.Background(), row, store.Terminal{
			Status:       string(status.Abandoned),
			StatusReason: r.stopReason(),
			EndedAt:      r.now(),
		}, false)
		return
	}

	term := store.Terminal{
		Status:  string(status.Success),
		EndedAt: r.now(),
	}
	if st == string(status.Success) && note != "" {
		term.StatusReason = note // 2.1 #78: e.g. not_installed, shown by status.Label
	}
	if st != string(status.Success) {
		if fault == "" {
			fault = faults.CodeSYS13
		}
		term.Status = string(status.Failed)
		term.StatusReason = "fault"
		term.FaultCode = ptrStr(fault)
	}
	// 2.1 #56: a failed send is tried again later (a retry row, passed to notify as the follow-up, so the mail
	// incident is raised only by the last failed try). The worker does not wait: the row's not_before wakes it.
	_ = r.finishTerminalRetry(ctx, row, term, report.MailRetryable(fault))
}

// markRunningFailed handles a light row whose RUNNING state could not be written: the row stays QUEUED, its new,
// empty run folder goes, and the worker waits a tick before it picks the row again, so a store that cannot be
// written neither spins the worker nor leaves a folder per attempt (#40, as startRow does for backups).
func (r *Runner) markRunningFailed(ctx context.Context, row store.Run, dir string, err error) {
	r.d.Log.Error("mark running failed", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, row.ID, "err", err.Error())
	_ = os.Remove(dir)
	_ = r.d.Sleep(ctx, TickInterval)
}
