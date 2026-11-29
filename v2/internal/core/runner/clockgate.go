package runner

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/store"
)

// fyActionsKey is the context key of the clock verdict for FY actions of one pass.
type fyActionsKey struct{}

// withFYActions returns ctx carrying the pass verdict fyActionsAllowed (07 s6.5 step 1 result
// AllowsFYActions). The terminal path and the guard inputs of the pass read it from ctx, so the
// verdict reaches them without a new field on the row or on every terminal call.
func withFYActions(ctx context.Context, fyActionsAllowed bool) context.Context {
	return context.WithValue(ctx, fyActionsKey{}, fyActionsAllowed)
}

// fyActionsGated reports whether the clock verdict of the pass forbids FY actions: FY folder
// creation (guard MayCreate) and previous-FY retirement by a good run. A context without a verdict
// allows them, which is the case when no clock gate is wired (Deps.Clock nil) or the row is not in
// fy mode.
func fyActionsGated(ctx context.Context) bool {
	allowed, ok := ctx.Value(fyActionsKey{}).(bool)
	return ok && !allowed
}

// checkClock runs the clock check of spec 07 s6.5 step 1 for a fy-mode row (ForFY, 27 s6.2 runner
// row). The newest run start excludes the row itself (store.MaxStartedAt). The result is written to
// detail.clock and settings.clock_last. An OK result closes the clock incident class; an UNVERIFIED
// result continues with a WARN AAM-CLK-02. Write failures are logged and never change the result.
// The caller turns a SKEWED result into the pass failure. purpose is ForFY for fy-mode rows and
// ForBackup otherwise (spec 07 s6.5 step 1).
func (r *Runner) checkClock(ctx context.Context, log *slog.Logger, row store.Run, now time.Time, purpose clockcheck.Purpose) clockcheck.Result {
	var lastStarted time.Time
	last, err := r.d.Store.MaxStartedAt(ctx, row.ID)
	switch {
	case err != nil:
		// Fail closed: without history an offline clock is UNVERIFIED and not plausible (27 s6.1).
		log.Warn("clock_history_unreadable", applog.KeyEvent, applog.EvClock, "err", err.Error())
	case last != nil:
		lastStarted = *last
	}

	res := r.d.Clock.Check(ctx, now, lastStarted, purpose)

	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		patch, err := json.Marshal(map[string]any{"clock": res.DetailJSON()})
		if err != nil {
			return err
		}
		if err := tx.MergeDetail(ctx, row.ID, string(patch)); err != nil {
			return err
		}
		return tx.SetSetting(ctx, store.KeyClockLast, res.SettingJSON(now))
	}); err != nil {
		log.Warn("clock_write_failed", applog.KeyEvent, applog.EvClock, "err", err.Error())
	}

	switch res.Kind {
	case clockcheck.KindOK:
		if r.d.Notify != nil {
			if _, err := r.d.Notify.CloseFor(ctx, "", "", []string{"clock"}, "clock_ok"); err != nil {
				log.Warn("clock_close_failed", applog.KeyEvent, applog.EvClock, "err", err.Error())
			}
		}
	case clockcheck.KindSkewed:
		log.Error("clock", applog.KeyEvent, applog.EvClock, "code", faults.CodeCLK03,
			"skew_s", res.SkewS, "source", res.Source)
	default:
		log.Warn("clock", applog.KeyEvent, applog.EvClock, "code", faults.CodeCLK02,
			"source", res.Source, "forward_suspect", res.ForwardSuspect, "plausible", res.Plausible,
			"fy_actions_allowed", res.AllowsFYActions())
	}
	return res
}
