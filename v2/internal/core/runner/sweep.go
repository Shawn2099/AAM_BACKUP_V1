package runner

import (
	"context"
	"log/slog"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/winsys"
)

// SweepReport summarizes the startup sweep actions.
type SweepReport struct {
	Abandoned  []int64
	RetryRows  []int64
	CrashLoops []int64
	BudgetGone []int64
}

// Sweep marks stale RUNNING rows as ABANDONED, detects crash loops, and enqueues after_crash/upgrade retry rows.
func (r *Runner) Sweep(ctx context.Context, flagPurpose string) (SweepReport, error) {
	now := r.now()
	var rep SweepReport

	upgrade := flagPurpose == "upgrade" || flagPurpose == "rollback"
	// P219: a run still RUNNING from an earlier boot was cut by a Windows restart or power cut, not by a crash of the
	// service, so it is closed "reboot", which the crash-loop count ignores. A run of this boot (or one whose boot
	// cannot be read) was cut by a crash: "crash", counted as before.
	reasonFor := func(run store.Run) string {
		switch {
		case upgrade:
			return "upgrade"
		case run.BootID != nil && winsys.DifferentBoot(*run.BootID, r.d.BootID):
			return "reboot"
		default:
			return "crash"
		}
	}

	type sweepItem struct {
		abandoned store.Run
		followup  *store.Run
		crashLoop bool
	}
	var items []sweepItem

	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		newlyAbandoned, err := tx.AbandonRunningBy(ctx, reasonFor, now)
		if err != nil {
			return err
		}
		for _, a := range newlyAbandoned {
			rep.Abandoned = append(rep.Abandoned, a.ID)
		}

		unresolved, err := tx.UnresolvedAbandoned(ctx)
		if err != nil {
			return err
		}
		for _, u := range unresolved {
			// Check if already has a retry row or crash loop.
			cnt, err := tx.CountAbandoned(ctx, u.Job, u.Target, u.ScheduledFor, u.FY)
			if err != nil {
				return err
			}
			cuts, err := tx.CountAbandonedCuts(ctx, u.Job, u.Target, u.ScheduledFor, u.FY)
			if err != nil {
				return err
			}
			// P226 d: restarts do not count as crashes, but 4 cuts (crash and reboot together) of one night end its retries.
			if cnt >= CrashLoopAbandons || cuts >= CutLoopAbandons {
				rep.CrashLoops = append(rep.CrashLoops, u.ID)
				items = append(items, sweepItem{abandoned: u, crashLoop: true})
				continue
			}

			// Check budget for scheduled/retry rows.
			if u.DeadlineAt != nil && !now.Before(*u.DeadlineAt) {
				rep.BudgetGone = append(rep.BudgetGone, u.ID)
				items = append(items, sweepItem{abandoned: u})
				continue
			}

			// Enqueue after_crash / upgrade retry row if not already queued.
			queued, err := tx.QueuedFor(ctx, u.Job, u.Target)
			if err != nil {
				return err
			}
			alreadyQueued := false
			for _, q := range queued {
				if q.ScheduledFor.Equal(u.ScheduledFor) && q.FY == u.FY {
					alreadyQueued = true
					break
				}
			}
			if alreadyQueued {
				items = append(items, sweepItem{abandoned: u})
				continue
			}

			retryReason := "after_crash"
			if u.StatusReason != nil && *u.StatusReason == "upgrade" {
				retryReason = "upgrade"
			}
			nb := now.Add(5 * time.Second)
			if retryReason == "after_crash" {
				nb = now.Add(RetryAfter)
			}
			rid, err := tx.InsertRun(ctx, buildRetryRow(u, nb, retryReason, buildinfo.Version))
			if err != nil {
				return err
			}
			rep.RetryRows = append(rep.RetryRows, rid)
			fRun := store.Run{
				ID:           rid,
				Job:          u.Job,
				Target:       u.Target,
				FY:           u.FY,
				ScheduledFor: u.ScheduledFor,
				EnqueuedAt:   now,
				NotBefore:    &nb,
				Status:       string(status.Queued),
			}
			items = append(items, sweepItem{abandoned: u, followup: &fRun})
		}
		return nil
	})
	if err != nil {
		return rep, err
	}

	newly := make(map[int64]bool, len(rep.Abandoned))
	for _, id := range rep.Abandoned {
		newly[id] = true
	}
	budgetGone := make(map[int64]bool, len(rep.BudgetGone))
	for _, id := range rep.BudgetGone {
		budgetGone[id] = true
	}
	// F6: one line per run the sweep looked at, with the reason, the retry row and the crash-loop verdict.
	for _, it := range items {
		a := it.abandoned
		reason := ""
		if a.StatusReason != nil {
			reason = *a.StatusReason
		}
		attrs := []any{applog.KeyEvent, applog.EvStartupStep, applog.KeyRunID, a.ID, applog.KeyJob, a.Job, applog.KeyTarget, a.Target,
			applog.KeyFY, a.FY, "scheduled_for", buildinfo.TS(a.ScheduledFor), "reason", reason,
			"newly_abandoned", newly[a.ID], "crash_loop", it.crashLoop, "budget_gone", budgetGone[a.ID]}
		if it.followup != nil {
			attrs = append(attrs, "retry_row", it.followup.ID)
		}
		if r.d.Log != nil {
			if newly[a.ID] || it.crashLoop {
				r.d.Log.Warn("run abandoned at startup", attrs...)
			} else {
				r.d.Log.Info("earlier abandoned run seen at startup", attrs...)
			}
		}
	}
	if r.d.Notify != nil {
		for _, it := range items {
			// A1: an older ABANDONED row with no later row of its occurrence (budget gone, crash loop) comes back
			// at every start. Its alert was raised by the sweep that abandoned it; raising it again after a good
			// night closed the incident would open and mail it again. It is skipped only when that earlier run
			// end is on record; otherwise (the process stopped before it) it is raised now: a duplicate is
			// preferred over no mail (P155).
			if !newly[it.abandoned.ID] && r.alertedBefore(ctx, it.abandoned.ID) {
				continue
			}
			if nerr := r.d.Notify.OnRunEnd(ctx, it.abandoned, notify.RunEndInfo{
				Followup:  it.followup,
				CrashLoop: it.crashLoop,
			}); nerr != nil && r.d.Log != nil {
				r.d.Log.Warn("run end alert failed at startup", applog.KeyEvent, applog.EvIncident, applog.KeyRunID, it.abandoned.ID, "err", nerr.Error())
			}
		}
	}
	if r.d.Log != nil && (len(rep.Abandoned) > 0 || len(rep.CrashLoops) > 0 || len(rep.BudgetGone) > 0 || len(rep.RetryRows) > 0) {
		lvl := slog.LevelInfo
		if len(rep.CrashLoops) > 0 {
			lvl = slog.LevelWarn
		}
		r.d.Log.Log(ctx, lvl, "startup sweep complete", applog.KeyEvent, applog.EvStartupStep, "abandoned", len(rep.Abandoned), "abandoned_ids", rep.Abandoned,
			"retries", len(rep.RetryRows), "retry_ids", rep.RetryRows, "crash_loops", len(rep.CrashLoops), "crash_loop_ids", rep.CrashLoops,
			"budget_gone", len(rep.BudgetGone))
	}
	return rep, nil
}

// alertedBefore reports whether the run end of runID was handled by notify before: its Event Log marker and an
// incident notification are recorded. A read error counts as not handled.
func (r *Runner) alertedBefore(ctx context.Context, runID int64) bool {
	marked, err := r.d.Store.HasEventLogMarker(ctx, runID)
	if err != nil || !marked {
		return false
	}
	alerted, err := r.d.Store.RunAlerted(ctx, runID)
	return err == nil && alerted
}
