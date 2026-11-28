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
	// CrashLoopAbandons is the number of crash-abandoned rows for the same pass that trips AAM-RUN-05.
	CrashLoopAbandons = 2
)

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

func isRetryableFailure(st, faultCode string) bool {
	if st != string(status.Failed) || faultCode == "" {
		return false
	}
	return faults.Retryable(faultCode)
}
