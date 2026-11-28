package runner

import (
	"context"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/store"
)

// finishTerminal writes the terminal row. allowRetry lets a fault that faults.Retryable names write
// the transport retry row (spec 07 s6.9); callers whose retry decision comes from a transport
// classifier use finishTerminalRetry instead.
func (r *Runner) finishTerminal(ctx context.Context, row store.Run, term store.Terminal, allowRetry bool) error {
	return r.finishTerminalRetry(ctx, row, term, allowRetry && faultRetryable(term))
}

// faultRetryable reports whether the terminal row is a FAILED row whose fault code is retryable.
func faultRetryable(term store.Terminal) bool {
	faultStr := ""
	if term.FaultCode != nil {
		faultStr = *term.FaultCode
	}
	return isRetryableFailure(term.Status, faultStr)
}

// finishTerminalRetry writes the terminal row in one transaction. retry is the caller's decision
// that the failure is retryable (spec 07 s6.9 rule 1). The transport retry row is written only for
// a FAILED row when no transport retry exists yet for the occurrence and fy (rule 2) and the retry
// keeps more than BudgetMinRemaining before its deadline (rule 3).
func (r *Runner) finishTerminalRetry(ctx context.Context, row store.Run, term store.Terminal, retry bool) error {
	now := r.now()
	if term.EndedAt.IsZero() {
		term.EndedAt = now
	}

	var (
		followup        *store.Run
		firstUploadDone bool
	)

	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := tx.Finish(ctx, row.ID, term); err != nil {
			return err
		}

		if retry && term.Status == string(status.Failed) {
			nb := term.EndedAt.Add(RetryAfter)
			if row.DeadlineAt == nil || row.DeadlineAt.Sub(nb) > BudgetMinRemaining {
				rows, err := tx.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
				if err != nil {
					return err
				}
				if !hasTransportRetry(rows, row.FY) {
					rid, err := tx.InsertRun(ctx, buildRetryRow(row, nb, retryReasonTransport, buildinfo.Version))
					if err != nil {
						return err
					}
					followup = &store.Run{
						ID:           rid,
						Job:          row.Job,
						Target:       row.Target,
						FY:           row.FY,
						ScheduledFor: row.ScheduledFor,
						EnqueuedAt:   now,
						NotBefore:    &nb,
						Status:       string(status.Queued),
					}
				}
			}
		}

		// Check FirstUploadDone transition for good backup runs.
		if row.Job == "backup" && row.Target != "" && status.IsGood(row.Job, status.Status(term.Status)) {
			since, err := r.d.Store.GetTime(ctx, store.KeyBaselineSince(row.Target))
			if err == nil && since != nil {
				// Mark first upload done if this is the first good run since baseline.
				goodBefore, err := r.d.Store.HasGoodSince(ctx, row.Target, *since)
				if err == nil && !goodBefore {
					firstUploadDone = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	updated, err := r.d.Store.GetRun(ctx, row.ID)
	if err != nil {
		updated = row
		updated.Status = term.Status
		if term.StatusReason != "" {
			sr := term.StatusReason
			updated.StatusReason = &sr
		}
		if term.FaultCode != nil {
			updated.FaultCode = term.FaultCode
		}
		updated.EndedAt = &term.EndedAt
	}

	if r.d.Notify != nil {
		_ = r.d.Notify.OnRunEnd(ctx, updated, notify.RunEndInfo{
			Followup:        followup,
			FirstUploadDone: firstUploadDone,
		})
	}

	// Occurrence-end healthcheck ping for backup occurrences.
	if r.d.Notify != nil && row.Job == "backup" {
		rows, err := r.d.Store.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
		if err == nil && allTerminal(rows) {
			if occurrenceGood(rows) {
				r.d.Notify.Ping(ctx, notify.PingSuccess)
			} else {
				r.d.Notify.Ping(ctx, notify.PingFail)
			}
		}
	}
	return nil
}

func allTerminal(rows []store.Run) bool {
	if len(rows) == 0 {
		return false
	}
	for _, rw := range rows {
		if !status.IsTerminal(status.Status(rw.Status)) {
			return false
		}
	}
	return true
}

func occurrenceGood(rows []store.Run) bool {
	byFY := make(map[string]store.Run)
	for _, rw := range rows {
		prev, ok := byFY[rw.FY]
		if !ok || rw.ID > prev.ID {
			byFY[rw.FY] = rw
		}
	}
	for _, rw := range byFY {
		if !status.IsGood(rw.Job, status.Status(rw.Status)) {
			return false
		}
	}
	return len(byFY) > 0
}
