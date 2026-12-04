package runner

import (
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/store"
)

const (
	// RetryAfter is the delay before a transport retry or after_crash row runs (spec 03 s9: 30 min).
	// Defined once in notify; runner imports notify, so the value cannot drift.
	RetryAfter = notify.RetryAfter
	// CrashLoopAbandons is the number of crash-abandoned rows for the same pass that trips AAM-RUN-05. Rows cut by a
	// restart (reason "reboot", P219), a stop or an upgrade are not counted.
	CrashLoopAbandons = 2
	// CutLoopAbandons is the number of "crash" and "reboot" rows together of one pass that also trips AAM-RUN-05 (P226 d).
	CutLoopAbandons = 4
	// BudgetMinRemaining is the least budget a retry row may start with (spec 07 s6.4, PROPOSED-ADD
	// 60 s). A retry whose deadline - not_before is not greater than this is not written (s6.9 rule 3).
	BudgetMinRemaining = 60 * time.Second
)

// retryReasonTransport is the reason of a transport retry row (spec 07 s6.9).
const retryReasonTransport = "transport"

func buildRetryRow(orig store.Run, notBefore time.Time, reason string, appVersion string) store.NewRun {
	var rPtr *string
	if reason != "" {
		rs := reason
		rPtr = &rs
	}
	nb := notBefore
	return store.NewRun{
		Job:          orig.Job,
		Target:       orig.Target,
		FY:           orig.FY,
		PassOrder:    orig.PassOrder,
		Trigger:      "retry",
		Reason:       rPtr,
		ScheduledFor: orig.ScheduledFor,
		NotBefore:    &nb,
		DeadlineAt:   orig.DeadlineAt,
		Status:       string(status.Queued),
		AppVersion:   appVersion,
		DetailJSON:   orig.DetailJSON,
	}
}

// hasTransportRetry reports whether rows of one occurrence already hold a transport retry for fy
// (spec 07 s6.9 rule 2: one transport retry per (occurrence, fy)).
func hasTransportRetry(rows []store.Run, fy string) bool {
	for _, rw := range rows {
		if rw.FY == fy && rw.Trigger == "retry" && rw.Reason != nil && *rw.Reason == retryReasonTransport {
			return true
		}
	}
	return false
}

func isRetryableFailure(st, faultCode string) bool {
	if st != string(status.Failed) || faultCode == "" {
		return false
	}
	return faults.Retryable(faultCode)
}
