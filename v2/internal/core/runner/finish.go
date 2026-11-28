package runner

import (
	"context"
	"encoding/json"
	"strconv"

	"aam/internal/applog"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/notify"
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

	res, ferr := fin.FinishOccurrence(ctx, target.OccurrenceFinishInput{
		AllPassesGood: occurrenceGood(rows),
		RetryPending:  false,
		RunDir:        lastPassRunDir(rows),
	})
	if ferr != nil && res.Error == "" {
		res.Error = ferr.Error()
	}

	// Steps 5 and 6 in one tx: the counter, the woken flag and the newest row's detail.
	raise := false
	err = r.d.Store.Write(ctx, func(tx *store.Tx) error {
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
	args := append([]any{applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, row.ID, "event", event}, kv...)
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
