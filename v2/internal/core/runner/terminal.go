package runner

import (
	"context"
	"errors"
	"sync"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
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
//
// A terminal the store refuses (03 s4.1 status/reason pair, e.g. MISSED for a report row) must never
// leave the row QUEUED or RUNNING: the refusal is logged at error level and the row is finished as
// FAILED with AAM-SYS-13, which every job kind allows. The returned error is the refusal, so a caller
// that ignores it still gets the refusal logged here.
func (r *Runner) finishTerminalRetry(ctx context.Context, row store.Run, term store.Terminal, retry bool) error {
	err := r.finishTerminalWrite(ctx, row, term, retry)
	if err == nil {
		return nil
	}
	r.logTerminalError(row, term, err)
	if !errors.Is(err, store.ErrBadStatus) {
		return err
	}
	fallback := store.Terminal{
		Status:       string(status.Failed),
		StatusReason: "fault",
		FaultCode:    ptrStr(faults.CodeSYS13),
		EndedAt:      term.EndedAt,
	}
	if ferr := r.finishTerminalWrite(ctx, row, fallback, false); ferr != nil {
		r.logTerminalError(row, fallback, ferr)
	}
	return err
}

// logTerminalError logs a failed terminal write at error level. The row id, job and the requested
// status are logged so the refused pair can be found in the app log.
func (r *Runner) logTerminalError(row store.Run, term store.Terminal, err error) {
	if r.d.Log == nil {
		return
	}
	r.d.Log.Error("finish terminal row failed", applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, row.ID,
		"job", row.Job, "status", term.Status, "reason", term.StatusReason, "err", err.Error())
}

// finishTerminalWrite is the single-transaction terminal write behind finishTerminalRetry.
func (r *Runner) finishTerminalWrite(ctx context.Context, row store.Run, term store.Terminal, retry bool) error {
	now := r.now()
	if term.EndedAt.IsZero() {
		term.EndedAt = now
	}

	var (
		followup        *store.Run
		firstUploadDone bool
		retiredFY       string
		heldPrev        *fy.Effective
	)

	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		// spec 07 s6.10 step 2: the first-upload state before this row's terminal tx, read inside the
		// tx before Finish so the row itself is excluded. A read error is logged and reads as false,
		// so a settings read failure cannot leave the row unfinished.
		fuBefore := false
		if row.Job == "backup" && row.Target != "" {
			fu, err := FirstUploadState(ctx, tx, row.Target)
			if err != nil && r.d.Log != nil {
				r.d.Log.Warn("first_upload_state_read_failed", "err", err.Error())
			}
			fuBefore = fu
		}

		if err := tx.Finish(ctx, row.ID, term); err != nil {
			return err
		}

		// spec 07 s6.8.6 step 4: the previous-FY good-run retirement, in this tx. It never fails the tx.
		pr := r.retirePrevFYInTx(ctx, tx, row, term)
		retiredFY, heldPrev = pr.retiredFY, pr.held
		r.rememberLayoutInTx(ctx, tx, row, term)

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

		// spec 07 s6.10 step 1: the first good row since the first-upload state began raises INFO once.
		if row.Job == "backup" && row.Target != "" {
			firstUploadDone = fuBefore && status.IsGood(row.Job, status.Status(term.Status))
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

	// P185: an old year held by its empty final backup raises its hold mail once the hold is committed.
	if heldPrev != nil {
		r.raiseEmptyFinalHeld(ctx, row, *heldPrev)
	}

	info := notify.RunEndInfo{
		Followup:        followup,
		FirstUploadDone: firstUploadDone,
		RetiredFY:       retiredFY,
	}
	// notify hears of the row now, with the row (S7f), so a power cut later in the run cannot lose its incident.
	// A backup run driven by executeBackupRun then does the snapshot release, purge and NAS shutdown (S9) and
	// the healthcheck ping (S10) itself once every pass has ended.
	var notifyErr error
	if r.d.Notify != nil {
		notifyErr = r.d.Notify.OnRunEnd(ctx, updated, info)
	}
	if b, ok := ctx.Value(endBatchKey{}).(*endBatch); ok && b != nil && row.Job == "backup" {
		b.add(updated, info, notifyErr)
		return nil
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

	// Occurrence Finish (spec 07 s6.11). An ABANDONED row is a stop: no Finish (spec 07 s6.13).
	if term.Status != string(status.Abandoned) {
		r.endOccurrenceIfComplete(ctx, row)
	}
	return nil
}

// endBatchKey is the context key of the end batch of a backup run.
type endBatchKey struct{}

// endBatch collects the rows a backup run has recorded, with what notify must be told about each.
type endBatch struct {
	mu    sync.Mutex
	items []endItem
}

type endItem struct {
	row       store.Run
	info      notify.RunEndInfo
	notifyErr error
}

func (b *endBatch) add(row store.Run, info notify.RunEndInfo, notifyErr error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items = append(b.items, endItem{row: row, info: info, notifyErr: notifyErr})
}

func (b *endBatch) all() []endItem {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]endItem(nil), b.items...)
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

// occurrenceGood is the occurrence-good rule of spec 03 s18.1: per fy the newest row decides, and
// RETIRED rows are ignored.
func occurrenceGood(rows []store.Run) bool {
	byFY := make(map[string]store.Run)
	for _, rw := range rows {
		if rw.Status == string(status.Retired) {
			continue
		}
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
