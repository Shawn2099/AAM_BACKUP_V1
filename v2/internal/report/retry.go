package report

import (
	"time"

	"aam/internal/core/faults"
)

// Report mail retry (2.1 #56). A report whose send fails with a mail fault is tried again later instead of ending
// FAILED for good. The runner (runReportRow) applies these rules; they are pure so that they are tested here.
const (
	// MailRetryDelay is the wait before the report is tried again.
	MailRetryDelay = 30 * time.Minute
	// MailRetryMax is the number of tries in all, the first one included. After the last failed try the row ends
	// FAILED and notify raises a dashboard incident.
	MailRetryMax = 6
)

// MailRetryable reports whether a fault code from Run is a send failure worth trying again (MAIL-01, MAIL-02).
// Any other code (AAM-SYS-13: the report could not be built) is not.
func MailRetryable(faultCode string) bool {
	return faultCode == faults.CodeMAIL01 || faultCode == faults.CodeMAIL02
}

// NextMailTry decides what follows a failed send. tries is how many tries have been made, this one included.
// It returns the time of the next try, or ok false when the tries are used up or the fault is not retryable.
func NextMailTry(faultCode string, tries int, now time.Time) (at time.Time, ok bool) {
	if !MailRetryable(faultCode) || tries >= MailRetryMax {
		return time.Time{}, false
	}
	return now.Add(MailRetryDelay), true
}
