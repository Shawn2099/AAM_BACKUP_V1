package runner

import (
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/report"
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

// retryReasonMail is the reason of a report row tried again after its mail failed (2.1 #56).
const retryReasonMail = "mail"

// retryPlan decides the retry row of a FAILED row whose caller allowed a retry. rows are the occurrence's rows read
// in the terminal tx, the finished row included. A report row whose mail failed is tried again report.MailRetryDelay
// later until report.MailRetryMax tries (FAILED rows of the occurrence with a mail fault) are used (2.1 #56). Any
// other row gets one transport retry per (occurrence, fy) that keeps its budget (spec 07 s6.9 rules 2 and 3).
func retryPlan(row store.Run, term store.Terminal, rows []store.Run) (notBefore time.Time, reason string, ok bool) {
	fault := ""
	if term.FaultCode != nil {
		fault = *term.FaultCode
	}
	if isReportJob(row.Job) {
		at, ok := report.NextMailTry(fault, mailTries(rows), term.EndedAt)
		return at, retryReasonMail, ok
	}
	nb := term.EndedAt.Add(RetryAfter)
	if row.DeadlineAt != nil && row.DeadlineAt.Sub(nb) <= BudgetMinRemaining {
		return time.Time{}, "", false
	}
	if hasTransportRetry(rows, row.FY) {
		return time.Time{}, "", false
	}
	return nb, retryReasonTransport, true
}

func isReportJob(job string) bool { return job == "weekly_report" || job == "monthly_report" }

// mailTries counts the tries of a report occurrence that failed on the mail (2.1 #56).
func mailTries(rows []store.Run) int {
	n := 0
	for _, rw := range rows {
		if rw.Status == string(status.Failed) && rw.FaultCode != nil && report.MailRetryable(*rw.FaultCode) {
			n++
		}
	}
	return n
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
