package runner

import (
	"aam/internal/core/status"
	"aam/internal/rclone"
)

// storedPassOutcome maps a ClassifyPass outcome onto the status vocabulary of the runs table
// (status.ReasonAllowed, 03 s4.1). ClassifyPass names finer reasons (snapshot_lost, source_root, rerun_failed,
// skipped, ...) than the table allows; those are kept in detail.pass.reason and the row gets the nearest allowed
// reason, so the store never refuses the terminal write (a refused write would be rewritten to FAILED
// AAM-SYS-13 and the real cause lost).
func storedPassOutcome(o rclone.PassOutcome) (st status.Status, reason string) {
	st = o.Status
	if status.ReasonAllowed(st, o.Reason) {
		return st, o.Reason
	}
	switch st {
	case status.Partial:
		return st, "errors"
	case status.Failed:
		return st, "fault"
	case status.Abandoned:
		return st, "stop"
	}
	return st, ""
}
