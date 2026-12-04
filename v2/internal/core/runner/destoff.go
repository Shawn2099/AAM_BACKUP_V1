package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"aam/internal/applog"
	"aam/internal/core/status"
	"aam/internal/flowtrace"
	"aam/internal/store"
)

// KindCloseOffFaults is the decision that closes the open faults of a destination that is switched off (P183).
// The faults were mailed one last time at switch-off and stay open until someone approves this. The word is
// provisional (P180).
const KindCloseOffFaults = "close_off_faults"

// CloseNoteDestOff is the close_note of a fault closed by an approved close_off_faults decision: the reason
// recorded on each incident. No RESOLVED mail is sent for it; the fault was not resolved, its destination is off.
const CloseNoteDestOff = "dest_off_approved"

// applyCloseOffFaults closes every open fault of q.Target, which must still be switched off, and records a USED
// decision row with the closed keys, in one transaction (P183).
func (r *Runner) applyCloseOffFaults(ctx context.Context, q DecisionRequest, now time.Time) (ApplyResult, error) {
	if q.FY != "" || q.FromRunID != 0 {
		return ApplyResult{}, fmt.Errorf("%w: %s takes no fy and no from_run_id", ErrBadRequest, KindCloseOffFaults)
	}
	if !r.targetOff(q.Target) {
		return ApplyResult{}, fmt.Errorf("%w: %s is not turned off", ErrNotAllowed, q.Target)
	}
	var res ApplyResult
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		t := q.Target
		open, err := tx.OpenIncidents(ctx, &t)
		if err != nil {
			return err
		}
		if len(open) == 0 {
			return fmt.Errorf("%w: %s has no open faults", ErrStale, q.Target)
		}
		keys := make([]string, 0, len(open))
		for _, inc := range open {
			if err := tx.CloseIncident(ctx, inc.Key, now, CloseNoteDestOff); err != nil {
				return err
			}
			keys = append(keys, inc.Key)
		}
		params, err := json.Marshal(map[string]any{"reason": CloseNoteDestOff, "closed": keys})
		if err != nil {
			return err
		}
		res.DecisionID, err = tx.CreateDecision(ctx, store.Decision{
			Kind: KindCloseOffFaults, Target: q.Target, ParamsJSON: string(params),
			CreatedBy: q.Actor, CreatedAt: now, State: "USED",
		})
		return err
	})
	if err != nil {
		return ApplyResult{}, mapWriteErr(err)
	}
	return res, nil
}

// skipOffTarget ends, without running, a QUEUED backup or weekly_audit row whose destination was switched off
// after it was queued, together with the other QUEUED rows of its occurrence (P183; P165: no backups and no
// checks when off). The rows end MISSED with reason dest_off. Nothing is raised or mailed, and the target is not
// touched (no NAS wake or shutdown). It reports whether row was handled here.
func (r *Runner) skipOffTarget(ctx context.Context, row store.Run) bool {
	if (row.Job != "backup" && row.Job != "weekly_audit") || row.Target == "" || !r.targetOff(row.Target) {
		return false
	}
	now := r.now()
	tr := &tracer{w: r.d.Trace, occ: occKey(row.Target, row.ScheduledFor), target: row.Target}
	sp := tr.start("S1", row.ID, row.FY, nil)
	rows, err := r.d.Store.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
	if err != nil {
		rows = []store.Run{row}
	}
	var ended []int64
	werr := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		ended = ended[:0]
		for _, rw := range rows {
			if rw.Status != string(status.Queued) {
				continue
			}
			if err := tx.Finish(ctx, rw.ID, store.Terminal{
				Status: string(status.Missed), StatusReason: status.ReasonDestOff, EndedAt: now,
				DetailPatch: `{"dest_off":true}`,
			}); err != nil {
				return err
			}
			ended = append(ended, rw.ID)
		}
		return nil
	})
	if werr != nil {
		sp.end(flowtrace.Fail, "dest_off_not_recorded", nil)
		r.d.Log.Error("queued run of a switched-off destination not ended", applog.KeyEvent, applog.EvRunEnd,
			applog.KeyRunID, row.ID, applog.KeyTarget, row.Target, "err", werr.Error())
		// The rows stay QUEUED: wait a tick before the worker picks them again, so a store that cannot be
		// written does not make it spin (#40).
		_ = r.d.Sleep(ctx, TickInterval)
		return true
	}
	sp.end(flowtrace.Skip, status.ReasonDestOff, map[string]any{"ended": ended})
	r.d.Log.Info("queued run not started: destination turned off", applog.KeyEvent, applog.EvRunEnd,
		applog.KeyRunID, row.ID, applog.KeyTarget, row.Target, "job", row.Job, "rows", len(ended))
	return true
}
