package runner

import (
	"context"

	"aam/internal/core/fy"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/store"
)

// fyRowShapeMismatch reports whether row cannot run under source.mode: in fy mode every backup row
// names its FY (spec 07 s5.1 T10, RUN-290). A row that fails this check is FAILED AAM-SYS-13 before
// any rclone call.
func (r *Runner) fyRowShapeMismatch(row store.Run) bool {
	if r.d.Config == nil {
		return false
	}
	cfg := r.d.Config()
	return cfg != nil && cfg.Source.Mode == fy.ModeFY && row.FY == ""
}

// retirePrevFYInTx applies the previous-FY good-run rule (spec 07 s6.8.6 step 4, 05 s6.6) inside the
// terminal tx of row, after tx.Finish. It runs only for a backup pass of order 1 (the previous FY)
// whose final status is SUCCESS (status.RetiresYear: a SKIPPED_FILES pass never retires a year, R5), in
// fy mode, and whose detail records a clean full comparison of the year (P84, verify.FinalCompareClean). The state is read with loadPrevFY, changed with
// fy.OnGoodRun and written with the caller's tx, so the writes commit with the row.
//
// A write or read failure is logged and never changes the row's status (spec 07 s6.8.6): the
// function reports no retirement and the terminal tx still commits. It returns the FY retired by
// this row, or "" when nothing was retired (RunEndInfo.RetiredFY).
//
// When the pass clock verdict forbids FY actions (spec 07 s6.5 step 1, AllowsFYActions false), no
// retirement is applied and the previous-FY state is not touched at all: the row status is unchanged.
func (r *Runner) retirePrevFYInTx(ctx context.Context, tx *store.Tx, row store.Run, term store.Terminal) string {
	if row.Job != "backup" || row.PassOrder != 1 || row.Target == "" || row.FY == "" {
		return ""
	}
	if fyActionsGated(ctx) {
		r.logFYWrite("fy_action_skipped", "clock forbids FY actions", nil)
		return ""
	}
	if !status.RetiresYear(row.Job, status.Status(term.Status)) {
		return ""
	}
	if r.d.Config == nil {
		return ""
	}
	cfg := r.d.Config()
	if cfg == nil || cfg.Source.Mode != fy.ModeFY {
		return ""
	}
	if row.StartedAt == nil {
		r.logFYWrite("fy_action_skipped", "row has no started_at", nil)
		return ""
	}
	end := term.EndedAt
	if _, err := fyConfig(cfg); err != nil {
		r.logFYWrite("fy_action_skipped", "fy config invalid", err)
		return ""
	}
	prev, err := maint.LoadPrevFY(ctx, tx, row.Target, end, cfg)
	if err != nil {
		r.logFYWrite("fy_action_skipped", "previous FY state read failed", err)
		return ""
	}
	if row.FY != prev.FY.Name() {
		return ""
	}
	// P84: the final backup counts only with a clean full comparison of the year, read from the detail
	// this terminal writes (detail.full_check). A terminal without one cannot retire the year.
	clean := verify.FinalCompareClean(term.StatusReason, term.DetailPatch)
	_, ch := fy.OnGoodRun(prev, row.Target, *row.StartedAt, end, clean)
	if !clean && prev.State != fy.StateRetired && r.d.Log != nil {
		r.d.Log.Info("fy_action_skipped", "reason", "final backup needs a clean full comparison (P84)",
			"target", row.Target, "fy", prev.FY.Name(), "run_id", row.ID)
	}

	// The first-use or repair settings of the previous FY (05 s6.5) are written with the change, as
	// the caller's writer tx requires; the change itself follows them.
	writes := make([]fy.Setting, 0, len(prev.Init)+len(ch.Writes))
	writes = append(writes, prev.Init...)
	writes = append(writes, ch.Writes...)
	for _, s := range writes {
		if err := tx.SetSetting(ctx, s.Key, s.Value); err != nil {
			r.logFYWrite("fy_action_skipped", "previous FY state write failed", err)
			return ""
		}
	}
	if !ch.Retired {
		return ""
	}
	if r.d.Log != nil {
		r.d.Log.Info("fy_action", "action", "retired", "target", row.Target, "fy", prev.FY.Name(), "run_id", row.ID)
	}
	return prev.FY.Name()
}

// logFYWrite logs a previous-FY state problem at WARN. It is a no-op without a logger.
func (r *Runner) logFYWrite(event, msg string, err error) {
	if r.d.Log == nil {
		return
	}
	if err != nil {
		r.d.Log.Warn(event, "reason", msg, "err", err.Error())
		return
	}
	r.d.Log.Warn(event, "reason", msg)
}
