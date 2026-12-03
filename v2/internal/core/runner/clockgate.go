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
// allows them, which is the case when no clock gate is wired (Deps.ClockWatch nil) or the row is not in
// fy mode.
func fyActionsGated(ctx context.Context) bool {
	allowed, ok := ctx.Value(fyActionsKey{}).(bool)
	return ok && !allowed
}

// checkClock runs the clock check (P166, P171) through the shared clock watcher. The newest run start excludes
// the row itself (store.MaxStartedAt); it gives the year-step facts of a result without internet time. The
// result is written to detail.clock; the watcher writes settings clock_last and clock_state and raises or closes
// the clock incidents (one mail per episode, P164). Write failures are logged and never change the result. The
// caller pauses on SKEWED (the verdict paused). purpose is ForFY for fy-mode rows and ForBackup otherwise.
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

	res := r.d.ClockWatch.Check(ctx, now, lastStarted, purpose)

	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		patch, err := json.Marshal(map[string]any{"clock": res.DetailJSON()})
		if err != nil {
			return err
		}
		return tx.MergeDetail(ctx, row.ID, string(patch))
	}); err != nil {
		log.Warn("clock_write_failed", applog.KeyEvent, applog.EvClock, "err", err.Error())
	}

	switch res.Kind {
	case clockcheck.KindOK:
	case clockcheck.KindSkewed:
		log.Error("clock", applog.KeyEvent, applog.EvClock, "code", faults.CodeCLK03,
			"skew_s", res.SkewS, "source", res.Source, "verdict", res.Verdict)
	case clockcheck.KindOff:
		log.Warn("clock", applog.KeyEvent, applog.EvClock, "code", faults.CodeCLK04,
			"skew_s", res.SkewS, "source", res.Source, "verdict", res.Verdict)
	default:
		log.Info("clock", applog.KeyEvent, applog.EvClock, "kind", string(res.Kind),
			"source", res.Source, "forward_suspect", res.ForwardSuspect, "plausible", res.Plausible,
			"fy_actions_allowed", res.AllowsFYActions())
	}
	return res
}
