package rclone

import "aam/internal/core/status"

// ClassifyInput holds all inputs to Classify (03 s5).
type ClassifyInput struct {
	R           Result
	Transport   Fault
	FirstUpload bool
}

// Outcome is the classified transfer result.
type Outcome struct {
	Status string
	Reason string
	Fault  string
	Retry  bool
	Row    string
}

var fatalExit7Codes = map[string]bool{
	"AAM-CLD-03": true,
	"AAM-CLD-05": true,
	"AAM-CLD-06": true,
	"AAM-CLD-07": true,
	"AAM-NAS-03": true,
}

var fatalExit16Codes = map[string]bool{
	"AAM-CLD-03": true,
	"AAM-CLD-04": true,
	"AAM-CLD-05": true,
	"AAM-CLD-06": true,
	"AAM-CLD-07": true,
	"AAM-NAS-03": true,
	"AAM-DST-11": true,
}

// Classify maps a transfer step Result to a canonical status, reason, fault, and retry decision.
//
// Deprecated: for backup passes use ClassifyPass (ARCHITECTURE section 13, the new status table with the skip
// rerun). Classify stays, and the runner keeps calling it, until the runner is rewritten in phase B.
func Classify(in ClassifyInput) Outcome {
	r := in.R
	errs := r.Summary.FinalErrorCount
	allLocked := errs > 0 && r.Summary.FinalNonLockedCount == 0
	fatal := r.Stats != nil && r.Stats.FatalError

	// Row 1
	if r.SpawnErr != nil {
		return Outcome{Status: string(status.Failed), Reason: "fault", Fault: "AAM-TOOL-03", Row: "1"}
	}
	// Row 2
	if r.Killed == "stop" {
		return Outcome{Status: string(status.Abandoned), Reason: "stop", Row: "2"}
	}
	// Row 3
	if r.Killed == "stall" || r.Killed == "wall" || r.Killed == "deadline" {
		return Outcome{Status: string(status.Failed), Reason: "fault", Fault: "AAM-TOOL-02", Retry: true, Row: "3"}
	}
	// Row 4 (the --max-delete backstop) is gone: no --max-delete is passed (P43).
	// Row 5
	if r.Exit == 10 {
		if in.FirstUpload {
			return Outcome{Status: string(status.Partial), Reason: "first_upload", Row: "5"}
		}
		return Outcome{Status: string(status.Partial), Reason: "time_limit", Fault: "AAM-RUN-01", Row: "5"}
	}
	// Row 6
	if r.Exit != 0 && r.Exit != 7 && r.Exit != 10 && allLocked && !fatal {
		return Outcome{Status: string(status.SkippedFiles), Row: "6"}
	}
	// Row 7
	if r.Exit == 0 && r.Stats != nil && r.Stats.Errors == 0 && errs == 0 {
		reason := ""
		if r.Stats.Transfers == 0 && r.Stats.Deletes == 0 && r.Stats.Renames == 0 && r.Stats.Bytes == 0 {
			reason = "no_changes"
		}
		return Outcome{Status: string(status.Success), Reason: reason, Row: "7"}
	}
	// Row 8
	if r.Exit == 0 {
		return Outcome{Status: string(status.Failed), Reason: "unproven", Fault: "AAM-TOOL-04", Row: "8"}
	}
	// Row 9
	if r.Exit == 3 {
		return Outcome{Status: string(status.Failed), Reason: "fault", Fault: "AAM-SRC-01", Row: "9"}
	}
	// Row 10
	if r.Exit == 7 {
		fault := "AAM-TOOL-04"
		if fatalExit7Codes[in.Transport.Code] {
			fault = in.Transport.Code
		}
		return Outcome{Status: string(status.Failed), Reason: "fault", Fault: fault, Row: "10"}
	}
	// Row 11
	switch r.Exit {
	case 1, 2, 4, 5, 6, 8:
		if in.Transport.Retryable {
			return Outcome{Status: string(status.Failed), Reason: "fault", Fault: in.Transport.Code, Retry: true, Row: "11"}
		}
	}
	// Row 11a
	if (r.Exit == 1 || r.Exit == 6) && fatalExit16Codes[in.Transport.Code] {
		return Outcome{Status: string(status.Failed), Reason: "fault", Fault: in.Transport.Code, Row: "11a"}
	}
	// Row 12
	if r.Exit == 4 || r.Exit == 5 || ((r.Exit == 1 || r.Exit == 6) && r.Stats != nil && r.Stats.Errors > 0 && !fatal) {
		return Outcome{Status: string(status.Partial), Reason: "errors", Fault: "AAM-RUN-02", Row: "12"}
	}
	// Row 13
	return Outcome{Status: string(status.Failed), Reason: "fault", Fault: "AAM-TOOL-04", Row: "13"}
}
