package sched

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/schedule"
	"aam/internal/notify"
	"aam/internal/store"
)

// reportOffFaults mails the open faults of each destination that is switched off one last time (P183). The
// state lives in store.KeyDestModeSince (written by trackDestModes when the destination is first seen off), so
// the mail goes once per switch-off, also across restarts. A destination with no open faults is marked reported
// without a mail. A mail that did not go out is tried again after notify.MailResendAfter. The faults stay open
// until someone approves closing them (runner.KindCloseOffFaults).
func (s *Scheduler) reportOffFaults(ctx context.Context, cfg *config.Config, now time.Time) {
	if s.d.Notify == nil {
		return
	}
	for _, target := range []string{"cloud", "nas"} {
		if mode, ok := cfg.DestMode(target); !ok || mode != schedule.ModeOff {
			continue
		}
		cur, had, err := s.d.Store.GetDestModeSince(ctx, target)
		if err != nil || !had || cur.Mode != string(schedule.ModeOff) || cur.FaultsReported {
			continue
		}
		// An attempt dated more than an hour ahead was made while the clock was ahead and does not hold the retry
		// back (PB2). The tick reaches this step only when the clock check did not pause it (step 4b): no episode
		// is open and the clock is not behind its last good time, so the tolerance is safe here.
		if cur.ReportTriedAt != nil && now.Sub(*cur.ReportTriedAt) < notify.MailResendAfter &&
			!schedule.IgnoreFutureStamp(*cur.ReportTriedAt, now, true) {
			continue
		}
		n, merr := s.d.Notify.ReportDestOff(ctx, target, cur.Since)
		next := cur
		switch {
		case merr == nil:
			next.FaultsReported, next.ReportTriedAt = true, nil
		case errors.Is(merr, notify.ErrNotSent):
			tried := now
			next.ReportTriedAt = &tried
		default:
			s.d.Log.Error("switched-off destination: open faults unreadable", applog.KeyEvent, applog.EvTick,
				applog.KeyTarget, target, "error", merr.Error())
			continue
		}
		werr := s.d.Store.Write(ctx, func(tx *store.Tx) error {
			// Write only over the state just read: a mode change in between starts its own report.
			var stored store.DestModeSince
			raw, ok, err := tx.GetSetting(ctx, store.KeyDestModeSince(target))
			if err != nil || !ok {
				return err
			}
			if err := json.Unmarshal([]byte(raw), &stored); err != nil || stored.Mode != cur.Mode || !stored.Since.Equal(cur.Since) {
				return err
			}
			return tx.SetJSON(ctx, store.KeyDestModeSince(target), next)
		})
		if werr != nil {
			s.d.Log.Error("switched-off destination: report state not recorded", applog.KeyEvent, applog.EvTick,
				applog.KeyTarget, target, "error", werr.Error())
			continue
		}
		if merr != nil {
			s.d.Log.Warn("switched-off destination: open faults not mailed yet", applog.KeyEvent, applog.EvTick,
				applog.KeyTarget, target, "faults", n, "error", merr.Error())
			continue
		}
		s.d.Log.Info("switched-off destination: open faults reported", applog.KeyEvent, applog.EvTick,
			applog.KeyTarget, target, "faults", n)
	}
}
