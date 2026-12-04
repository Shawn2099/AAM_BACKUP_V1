package runner

import (
	"context"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/notify"
	"aam/internal/store"
)

// Row shape mismatches (fyRowShapeMismatch): the trace reason of the row's end.
const (
	shapeFYMissing  = "fy_missing"      // fy mode, the row names no year
	shapeLeftoverFY = "layout_leftover" // whole-folder mode, the row names a year (#44)
)

// fyRowShapeMismatch reports why row cannot run under source.mode, "" when it can: in fy mode every backup row
// names its FY (spec 07 s5.1 T10, RUN-290); in whole-folder mode no row does (#44: a year row queued before a
// switch to whole-folder mode would sync the whole source into the year folder). A row that fails this check is
// FAILED AAM-SYS-13 before any rclone call.
func (r *Runner) fyRowShapeMismatch(row store.Run) string {
	if r.d.Config == nil {
		return ""
	}
	cfg := r.d.Config()
	switch {
	case cfg == nil:
		return ""
	case cfg.Source.Mode == fy.ModeFY && row.FY == "":
		return shapeFYMissing
	case cfg.Source.Mode != fy.ModeFY && row.FY != "":
		return shapeLeftoverFY
	}
	return ""
}

// prevFYResult is what retirePrevFYInTx did to the previous FY: the FY retired by the row
// (RunEndInfo.RetiredFY), or the state it held (P185), whose hold mail the caller raises after the commit.
type prevFYResult struct {
	retiredFY string
	held      *fy.Effective
}

// retirePrevFYInTx applies the previous-FY good-run rule (spec 07 s6.8.6 step 4, 05 s6.6) inside the
// terminal tx of row, after tx.Finish. It runs only for a backup pass of order 1 (the previous FY)
// whose final status is SUCCESS (status.RetiresYear: a SKIPPED_FILES pass never retires a year, R5), in
// fy mode. A pass whose detail records a clean full comparison of the year retires it (P84,
// verify.FinalCompareClean, fy.OnGoodRun); a pass that found the year empty at both ends (nothing_to_do)
// holds it at once (P185, fy.OnEmptyFinal); any other SUCCESS pass leaves it open (P186). The state is read
// with LoadPrevFY and written with the caller's tx, so the writes commit with the row.
//
// A write or read failure is logged and never changes the row's status (spec 07 s6.8.6): the
// function reports no change and the terminal tx still commits.
//
// When the pass clock verdict forbids FY actions (spec 07 s6.5 step 1, AllowsFYActions false), no
// retirement is applied and the previous-FY state is not touched at all: the row status is unchanged.
func (r *Runner) retirePrevFYInTx(ctx context.Context, tx *store.Tx, row store.Run, term store.Terminal) prevFYResult {
	if row.Job != "backup" || row.PassOrder != 1 || row.Target == "" || row.FY == "" {
		return prevFYResult{}
	}
	if fyActionsGated(ctx) {
		r.logFYWrite("fy_action_skipped", "clock forbids FY actions", nil)
		return prevFYResult{}
	}
	if !status.RetiresYear(row.Job, status.Status(term.Status)) {
		return prevFYResult{}
	}
	if r.d.Config == nil {
		return prevFYResult{}
	}
	cfg := r.d.Config()
	if cfg == nil || cfg.Source.Mode != fy.ModeFY {
		return prevFYResult{}
	}
	if row.StartedAt == nil {
		r.logFYWrite("fy_action_skipped", "row has no started_at", nil)
		return prevFYResult{}
	}
	end := term.EndedAt
	if _, err := fyConfig(cfg); err != nil {
		r.logFYWrite("fy_action_skipped", "fy config invalid", err)
		return prevFYResult{}
	}
	prev, err := maint.LoadPrevFY(ctx, tx, row.Target, end, cfg)
	if err != nil {
		r.logFYWrite("fy_action_skipped", "previous FY state read failed", err)
		return prevFYResult{}
	}
	if row.FY != prev.FY.Name() {
		return prevFYResult{}
	}
	var (
		next fy.Effective
		ch   fy.Change
	)
	if term.StatusReason == "nothing_to_do" {
		// P185: the old year is empty at both ends: held at once, never retired automatically.
		next, ch = fy.OnEmptyFinal(prev, row.Target, *row.StartedAt)
	} else {
		// P84: the final backup counts only with a clean full comparison of the year, read from the detail
		// this terminal writes (detail.full_check). A terminal without one cannot retire the year (P186).
		clean := verify.FinalCompareClean(term.DetailPatch)
		next, ch = fy.OnGoodRun(prev, row.Target, *row.StartedAt, end, clean)
		if !clean && prev.State != fy.StateRetired && r.d.Log != nil {
			r.d.Log.Info("fy_action_skipped", "reason", "final backup needs a clean full comparison (P84)",
				"target", row.Target, "fy", prev.FY.Name(), "run_id", row.ID)
		}
	}

	// The first-use or repair settings of the previous FY (05 s6.5) are written with the change, as
	// the caller's writer tx requires; the change itself follows them.
	writes := make([]fy.Setting, 0, len(prev.Init)+len(ch.Writes))
	writes = append(writes, prev.Init...)
	writes = append(writes, ch.Writes...)
	for _, s := range writes {
		if err := tx.SetSetting(ctx, s.Key, s.Value); err != nil {
			r.logFYWrite("fy_action_skipped", "previous FY state write failed", err)
			return prevFYResult{}
		}
	}
	switch {
	case ch.Held:
		if r.d.Log != nil {
			r.d.Log.Info("fy_action", "action", "held", "reason", "empty final backup (P185)", "target", row.Target, "fy", prev.FY.Name(), "run_id", row.ID)
		}
		return prevFYResult{held: &next}
	case ch.Retired:
		if r.d.Log != nil {
			r.d.Log.Info("fy_action", "action", "retired", "target", row.Target, "fy", prev.FY.Name(), "run_id", row.ID)
		}
		return prevFYResult{retiredFY: prev.FY.Name()}
	}
	return prevFYResult{}
}

// raiseEmptyFinalHeld raises the critical ACTION AAM-FY-04 for an old year held because its final backup found
// it empty (P185), after the terminal tx committed. The hold, the dashboard buttons and the closing of the
// incident (class final) are those of AAM-FY-01. A notify failure is logged only.
func (r *Runner) raiseEmptyFinalHeld(ctx context.Context, row store.Run, prev fy.Effective) {
	if r.d.Notify == nil {
		return
	}
	lastGood := ""
	if row.StartedAt != nil {
		lastGood = buildinfo.TS(*row.StartedAt)
	}
	name := prev.FY.Name()
	ev := notify.Event{
		Code:   faults.CodeFY04,
		Target: row.Target,
		FY:     name,
		RunID:  &row.ID,
		Vars: map[string]string{
			"fy":        name,
			"target":    row.Target,
			"deadline":  prev.FinalDeadline.String(),
			"last_good": lastGood,
		},
	}
	if err := r.d.Notify.Raise(ctx, ev); err != nil {
		r.logFYWrite("fy04_raise_failed", "hold mail not raised", err)
	}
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
