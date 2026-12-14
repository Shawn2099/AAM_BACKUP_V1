package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/core/audit"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/runlog"
	"aam/internal/store"
)

// nasTargetName is the configured name of the NAS target (spec 07 s6.11 step 5 applies to it only).
const nasTargetName = "nas"

// shutdownDetail is detail.shutdown of the newest row of an occurrence (spec 07 s6.11 step 6).
type shutdownDetail struct {
	Attempted bool   `json:"attempted"`
	Verified  bool   `json:"verified"`
	Skipped   string `json:"skipped"`
	Error     string `json:"error"`
}

// endOccurrenceIfComplete runs the occurrence Finish of spec 07 s6.11 after a backup row reached a
// terminal state. It returns at once while any QUEUED or RUNNING row of the occurrence remains (a
// pending transport retry postpones Finish). It is skipped on stop (spec 07 s6.13) and for targets
// that do not implement target.OccurrenceFinisher (cloud). The target decides the shutdown; the
// runner records the result, the woken flag, the fail-night counter and the incident.
func (r *Runner) endOccurrenceIfComplete(ctx context.Context, row store.Run) {
	if row.Job != "backup" || row.Target == "" || ctx.Err() != nil {
		return
	}
	fin, ok := r.d.Targets[row.Target].(target.OccurrenceFinisher)
	if !ok {
		return
	}

	rows, err := r.d.Store.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
	if err != nil {
		r.logFinish("occurrence_rows_read_failed", row, "err", err.Error())
		return
	}
	if len(rows) == 0 || anyOpenRow(rows) {
		return
	}

	r.finishOccurrenceTarget(ctx, row, fin, rows, occurrenceGood(rows))
}

// finishOccurrenceTarget runs steps 4-6 of spec 07 s6.11 for one target occurrence: the target's
// shutdown decision (FinishOccurrence with allGood as AllPassesGood), the NAS fail-night counter, the
// newest row's shutdown detail, then the incident close or raise. row is the newest row of the
// occurrence; its target names the NAS rules and its id the log lines. Shared by the backup occurrence
// end and the audit FinishTarget.
func (r *Runner) finishOccurrenceTarget(ctx context.Context, row store.Run, fin target.OccurrenceFinisher, rows []store.Run, allGood bool) {
	res, ferr := fin.FinishOccurrence(ctx, target.OccurrenceFinishInput{
		AllPassesGood: allGood,
		RetryPending:  false,
		RunDir:        lastPassRunDir(rows),
	})
	if ferr != nil && res.Error == "" {
		res.Error = ferr.Error()
	}

	// Steps 5 and 6 in one tx: the counter, the woken flag and the newest row's detail.
	raise := false
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if row.Target == nasTargetName && res.Attempted {
			prev, err := txSettingInt(ctx, tx, store.KeyNASShutdownFailNights)
			if err != nil {
				return err
			}
			next, doRaise := nas.NextFailNights(prev, nas.FinishResult{Attempted: res.Attempted, Verified: res.Verified})
			raise = doRaise
			if err := tx.SetSetting(ctx, store.KeyNASShutdownFailNights, strconv.Itoa(next)); err != nil {
				return err
			}
			if res.Verified {
				if err := tx.SetSetting(ctx, store.KeyNASWokenByUs, ""); err != nil {
					return err
				}
			}
		}
		// SetShutdownDetail wraps the body as detail.shutdown itself.
		detail, err := json.Marshal(shutdownDetail{
			Attempted: res.Attempted,
			Verified:  res.Verified,
			Skipped:   res.Skipped,
			Error:     res.Error,
		})
		if err != nil {
			return err
		}
		return tx.SetShutdownDetail(ctx, newestRowID(rows), string(detail))
	})
	if err != nil {
		r.logFinish("occurrence_finish_write_failed", row, "err", err.Error())
		return
	}

	if r.d.Notify == nil {
		return
	}
	if row.Target == nasTargetName && res.Verified {
		key := notify.IncidentKey("shutdown", row.Target, "", faults.CodeNAS06, "")
		if err := r.d.Notify.CloseKey(ctx, key, "shutdown_ok"); err != nil {
			r.logFinish("shutdown_incident_close_failed", row, "err", err.Error())
		}
	}
	if raise {
		if err := r.d.Notify.Raise(ctx, notify.Event{Code: faults.CodeNAS06, Target: row.Target}); err != nil {
			r.logFinish("shutdown_incident_raise_failed", row, "err", err.Error())
		}
	}
}

// logFinish logs a warning of the occurrence Finish with the row context.
func (r *Runner) logFinish(event string, row store.Run, kv ...any) {
	if r.d.Log == nil {
		return
	}
	args := append([]any{applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, row.ID, "step", event}, kv...)
	r.d.Log.Warn("occurrence finish", args...)
}

// anyOpenRow reports whether a row of the occurrence is still QUEUED or RUNNING.
func anyOpenRow(rows []store.Run) bool {
	for _, rw := range rows {
		if rw.Status == string(status.Queued) || rw.Status == string(status.Running) {
			return true
		}
	}
	return false
}

// newestRowID returns the highest row id of the occurrence ("newest row", spec 03 s18.14).
func newestRowID(rows []store.Run) int64 {
	var best int64
	for _, rw := range rows {
		if rw.ID > best {
			best = rw.ID
		}
	}
	return best
}

// lastPassRunDir returns the run folder of the newest row of the occurrence that has one.
func lastPassRunDir(rows []store.Run) string {
	var (
		bestID int64 = -1
		dir    string
	)
	for _, rw := range rows {
		if rw.RunDir != nil && *rw.RunDir != "" && rw.ID > bestID {
			bestID = rw.ID
			dir = *rw.RunDir
		}
	}
	return dir
}

// txSettingInt reads an integer setting inside tx; a missing or empty value reads as 0.
func txSettingInt(ctx context.Context, tx *store.Tx, key string) (int, error) {
	v, ok, err := tx.GetSetting(ctx, key)
	if err != nil || !ok || v == "" {
		return 0, err
	}
	return strconv.Atoi(v)
}

// ---------------------------------------------------------------------------
// weekly_audit dispatch and audit.RowWriter (spec 07 s6.3 step 4, s6.3a). core/audit drives the rows of
// one occurrence and asks the runner for each state write. Every method reuses the runner's own head
// check, start, prepare, phase, terminal and occurrence-finish code, so the state machine is not repeated.
// ---------------------------------------------------------------------------

var _ audit.RowWriter = (*Runner)(nil)

// executeAuditOccurrence runs the weekly_audit rows of row's occurrence through Deps.Audit: every QUEUED
// row of the same job, target and scheduled_for that is runnable now goes into one audit.Run call, in id
// order (spec 07 s6.3 step 4). A row that is no longer QUEUED was ended by an earlier call and is left
// alone. A store or row writer error waits TickInterval before the worker looks at the queue again
// (s6.3 step 5); the rows stay as they are.
func (r *Runner) executeAuditOccurrence(ctx context.Context, row store.Run) {
	if row.Status != string(status.Queued) {
		return
	}
	now := r.now()
	all, err := r.d.Store.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
	if err != nil {
		r.d.Log.Error("audit rows read failed", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, row.ID, "err", err.Error())
		_ = r.d.Sleep(ctx, TickInterval)
		return
	}
	var rows []store.Run
	for _, rw := range all {
		if rw.Status == string(status.Queued) && (rw.NotBefore == nil || !rw.NotBefore.After(now)) {
			rows = append(rows, rw)
		}
	}
	if len(rows) == 0 {
		return
	}
	if err := r.d.Audit.Run(ctx, rows, r); err != nil {
		r.d.Log.Error("audit run failed", applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, row.ID, "err", err.Error())
		_ = r.d.Sleep(ctx, TickInterval)
	}
}

// HeadCheck is the head check of spec 07 s6.4 for an audit row. Too little budget left ends the row
// MISSED/budget through the terminal write (T9) and ok is false, so the audit skips the row.
func (r *Runner) HeadCheck(ctx context.Context, row store.Run) (bool, error) {
	now := r.now()
	if row.DeadlineAt == nil || !headBudgetGone(row, now) {
		return true, nil
	}
	return false, r.finishTerminal(ctx, row, budgetMissedTerminal(now), false)
}

// Start opens an audit row (spec 07 s6.5 T11): the run folder, then RUNNING with phase prepare. The
// returned row carries the new status, started_at and run folder. A folder that cannot be created ends
// the row FAILED AAM-SYS-13 (T10) and returns the error, so the audit stops this occurrence.
func (r *Runner) Start(ctx context.Context, row store.Run) (store.Run, error) {
	now := r.now()
	rdir, err := runlog.Create(r.d.Paths.RunLogsDir(), now, row.Job, row.Target, row.FY, row.ID)
	if err != nil {
		r.logRunFolderErr(row, err)
		_ = r.finishTerminal(ctx, row, store.Terminal{
			Status:       string(status.Failed),
			StatusReason: "fault",
			FaultCode:    ptrStr(faults.CodeSYS13),
			EndedAt:      now,
		}, false)
		return row, fmt.Errorf("run folder of row %d: %w", row.ID, err)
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
		return tx.SetPhase(ctx, row.ID, "prepare")
	}); err != nil {
		return row, fmt.Errorf("mark row %d running: %w", row.ID, err)
	}
	dir := rdir.Path
	row.Status = string(status.Running)
	row.Phase = "prepare"
	row.StartedAt = &now
	row.RunDir = &dir
	return row, nil
}

// Prepare runs the prepare phase of spec 07 s6.5 for an audit row: the clock check (FY purpose in fy
// mode, backup purpose otherwise), the budget and the rclone version check, then Target.Prepare with
// the connectivity retries. Prepare writes no terminal row: a failed outcome is ended by the audit
// driver with the fault it names. Only a stop comes back as Stopped.
func (r *Runner) Prepare(ctx context.Context, row store.Run, tgt target.Target) (audit.PrepareOutcome, error) {
	if row.RunDir == nil {
		return audit.PrepareOutcome{}, fmt.Errorf("row %d has no run folder", row.ID)
	}
	runDir := *row.RunDir
	log, done := r.rowLogger(runDir)
	defer done()

	out := audit.PrepareOutcome{FYActionsAllowed: true}
	if r.d.ClockWatch != nil {
		purpose := clockcheck.ForBackup
		if r.d.Config().Source.Mode == fy.ModeFY {
			purpose = clockcheck.ForFY
		}
		clk := r.checkClock(ctx, log, row, r.now(), purpose)
		if b, err := json.Marshal(clk.DetailJSON()); err == nil {
			out.Clock = b
		}
		out.FYActionsAllowed = clk.AllowsFYActions()
		if clk.Kind == clockcheck.KindSkewed {
			out.Fault = faults.CodeCLK03
			return out, nil
		}
	}

	// Budget of the version step (spec 07 s6.4). The head check has just left more than
	// BudgetMinRemaining, so this does not trigger in practice; it keeps the step rule.
	if _, ok := r.budgetOf(row).limit(rclone.StepLimitVersion); !ok {
		out.Fault = faults.CodeRUN03
		return out, nil
	}
	ver, verFault := r.d.Tool.CheckVersion(ctx, runDir)
	if verFault != "" {
		out.Fault = verFault
		return out, nil
	}
	if ver != "" {
		r.warnWrite("rclone_version", row.ID, r.d.Store.Write(ctx, func(tx *store.Tx) error {
			return tx.SetRcloneVersion(ctx, row.ID, ver)
		}))
	}

	// spec 07 s6.5 step 3: runtime free space before Target.Prepare (AAM-SYS-05 is a local prepare fault).
	if code := r.runtimeFreeFault(); code != "" {
		out.Fault = code
		return out, nil
	}
	stopped, err := r.prepareWithRetry(ctx, log, tgt)
	if err != nil {
		if stopped {
			out.Stopped = true
			return out, nil
		}
		code := faults.CodeSYS13
		var fe *target.FaultError
		if errors.As(err, &fe) && fe.Code != "" {
			code = fe.Code
		}
		out.Fault = code
		return out, nil
	}
	out.OK = true
	return out, nil
}

// rowLogger returns the runner log with the run.jsonl of runDir added, and the function that closes the
// file. A folder or file that cannot be opened leaves the runner log in place.
func (r *Runner) rowLogger(runDir string) (*slog.Logger, func()) {
	if dir, err := runlog.Open(runDir); err == nil {
		if p, ferr := dir.File("run.jsonl"); ferr == nil {
			if lg, closer, lerr := applog.WithRunFile(r.d.Log, p); lerr == nil {
				return lg, func() { _ = closer.Close() }
			}
		}
	}
	return r.d.Log, func() {}
}

// SetPhase writes the phase of a running audit row (spec 07 s5.2).
func (r *Runner) SetPhase(ctx context.Context, id int64, phase string) error {
	return r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.SetPhase(ctx, id, phase)
	})
}

// Finish writes the terminal row of an audit row (spec 07 s6.16) with the outcome of the audit driver.
// A FAILED outcome without a reason takes the "fault" reason that the status rules need. An audit row
// never gets a transport retry row.
func (r *Runner) Finish(ctx context.Context, row store.Run, o audit.Outcome) error {
	term := store.Terminal{
		Status:       o.Status,
		StatusReason: o.Reason,
		FaultCode:    ptrStr(o.Fault),
		EndedAt:      r.now(),
	}
	if term.StatusReason == "" && o.Status == string(status.Failed) {
		term.StatusReason = "fault"
	}
	if len(o.Detail) > 0 {
		b, err := json.Marshal(o.Detail)
		if err != nil {
			return fmt.Errorf("audit detail of row %d: %w", row.ID, err)
		}
		term.DetailPatch = string(b)
	}
	return r.finishTerminal(ctx, row, term, false)
}

// Abandon ends an audit row stopped by the context (spec 07 s6.13): ABANDONED with the stop or upgrade
// reason, no follow-up row and no occurrence end. The audit driver passes a context that survives the
// stop, as the runner does for its own stop writes.
func (r *Runner) Abandon(ctx context.Context, row store.Run) error {
	return r.finishTerminal(ctx, row, store.Terminal{
		Status:       string(status.Abandoned),
		StatusReason: r.stopReason(),
		EndedAt:      r.now(),
	}, false)
}

// FinishTarget ends the occurrence of one audited target (spec 07 s6.3a, s6.11 steps 4-6).
// shutdownAllowed is the AllPassesGood the audit computed. The rows are read again so the run folders
// written by Start are seen. A target without an occurrence finisher (cloud) has nothing to do.
func (r *Runner) FinishTarget(ctx context.Context, t target.Target, rows []store.Run, shutdownAllowed bool) error {
	fin, ok := t.(target.OccurrenceFinisher)
	if !ok || len(rows) == 0 {
		return nil
	}
	fresh := make([]store.Run, 0, len(rows))
	for _, rw := range rows {
		got, err := r.d.Store.GetRun(ctx, rw.ID)
		if err != nil {
			return fmt.Errorf("read row %d: %w", rw.ID, err)
		}
		fresh = append(fresh, got)
	}
	newest := fresh[0]
	for _, rw := range fresh[1:] {
		if rw.ID > newest.ID {
			newest = rw
		}
	}
	r.finishOccurrenceTarget(ctx, newest, fin, fresh, shutdownAllowed)
	return nil
}
