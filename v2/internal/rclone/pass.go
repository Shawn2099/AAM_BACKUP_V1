package rclone

import "aam/internal/core/status"

// AttemptResult is what ClassifyPass needs from one rclone attempt (the first sync or the rerun).
type AttemptResult struct {
	Exit     int
	Killed   string // "", "stop", "stall", "wall", "deadline"
	SpawnErr error
	Evidence Evidence
}

// PassInput is the whole story of one backup pass.
type PassInput struct {
	First       AttemptResult
	Rerun       RerunDecision  // the decision made after the first attempt (zero value: no decision, no rerun)
	Second      *AttemptResult // the rerun's result; nil when no rerun ran
	FirstUpload bool
	Transport   Fault // classified transport fault of the first attempt
}

// PassOutcome is the status table of ARCHITECTURE section 13 for one backup pass.
type PassOutcome struct {
	Status status.Status
	Reason string
	Fault  string
	Retry  bool
	// Skipped are the unreadable paths of a SKIPPED_FILES pass.
	Skipped []SkipCandidate
	// RerunRefused is the DecideRerun reason code when source-read errors existed but no rerun was allowed.
	RerunRefused string
	// Row names the rule that decided, for the flow trace and tests.
	Row string
}

// ClassifyPass decides the status of a backup pass. It replaces the logic of Classify for backup passes.
//
//	rule                                                                     status
//	spawn error                                                              FAILED  AAM-TOOL-03
//	stop requested                                                           ABANDONED stop
//	killed (stall, wall, deadline)                                           FAILED  AAM-TOOL-02, retry
//	exit 10 (time limit)                                                     PARTIAL time_limit (first_upload: quiet)
//	exit 0, stats present, zero errors                                       SUCCESS
//	exit 0, clean but for "Duplicate object found in source" lines (U1)      PARTIAL errors AAM-RUN-02
//	exit 0 otherwise                                                         FAILED  unproven AAM-TOOL-04
//	exit 3, source root error, snapshot gone                                 FAILED  AAM-SRC-01, no rerun
//	exit 7                                                                   FAILED  (fatal transport code or AAM-TOOL-04)
//	rerun allowed, rerun clean, skipped list not empty                       SKIPPED_FILES
//	rerun allowed, rerun not clean / not run                                 PARTIAL (rerun_failed, rerun_not_run, ...)
//	retryable transport fault / fatal transport code                         FAILED  as before
//	exit 4, 5, or 1 or 6 with stats.errors > 0 and no fatal                  PARTIAL errors AAM-RUN-02
//	anything else                                                            FAILED  AAM-TOOL-04
//
// SKIPPED_FILES needs both an allowed rerun decision and a rerun that ended clean (exit 0, stats present, no
// error lines): only then were the deletions applied.
func ClassifyPass(in PassInput) PassOutcome {
	if o, done := classifyAttemptEnd(in.First, in.FirstUpload); done {
		return o
	}
	first := in.First
	if first.Exit == 0 {
		if duplicatesOnly(first) {
			// U1: rclone copied and deleted everything else but left out one of two names that look the same.
			// Some files are not in the backup: PARTIAL, as for a run with errors. The names go to the run log
			// and to AAM-NAM-02 (detail.source_duplicates).
			return PassOutcome{Status: status.Partial, Reason: "errors", Fault: "AAM-RUN-02", Row: "P-duplicates"}
		}
		return classifyExitZero(first, "unproven", "AAM-TOOL-04", status.Failed, "P-exit0")
	}
	if first.Exit == 3 || first.Evidence.HasSourceRootError() || in.Rerun.Failed(ReasonRootError) || in.Rerun.Failed(ReasonSnapshotGone) {
		reason := "fault"
		switch {
		case in.Rerun.Failed(ReasonSnapshotGone):
			reason = "snapshot_lost"
		case first.Exit != 3:
			reason = "source_root"
		}
		return PassOutcome{Status: status.Failed, Reason: reason, Fault: "AAM-SRC-01", Row: "P-source"}
	}
	if first.Exit == 7 {
		fault := "AAM-TOOL-04"
		if fatalExit7Codes[in.Transport.Code] {
			fault = in.Transport.Code
		}
		return PassOutcome{Status: status.Failed, Reason: "fault", Fault: fault, Row: "P-exit7"}
	}

	// An allowed decision next to an exit code that cannot allow one is a contradiction: no rerun is trusted.
	if in.Rerun.Allowed && rerunExitCode(first.Exit) {
		return classifyRerun(in)
	}

	refused := ""
	if len(in.Rerun.Conditions) > 0 && !in.Rerun.Failed(ReasonNoCandidates) {
		refused = in.Rerun.Reason
	}
	switch first.Exit {
	case 1, 2, 4, 5, 6, 8:
		if in.Transport.Retryable {
			return PassOutcome{Status: status.Failed, Reason: "fault", Fault: in.Transport.Code, Retry: true, RerunRefused: refused, Row: "P-transport"}
		}
	}
	if (first.Exit == 1 || first.Exit == 6) && fatalExit16Codes[in.Transport.Code] {
		return PassOutcome{Status: status.Failed, Reason: "fault", Fault: in.Transport.Code, RerunRefused: refused, Row: "P-transport-fatal"}
	}
	fatal := first.Evidence.HasFatal()
	st := first.Evidence.Stats
	if first.Exit == 4 || first.Exit == 5 || ((first.Exit == 1 || first.Exit == 6) && st != nil && st.Errors > 0 && !fatal) {
		return PassOutcome{Status: status.Partial, Reason: "errors", Fault: "AAM-RUN-02", RerunRefused: refused, Row: "P-errors"}
	}
	return PassOutcome{Status: status.Failed, Reason: "fault", Fault: "AAM-TOOL-04", RerunRefused: refused, Row: "P-other"}
}

// classifyAttemptEnd handles what is true for any attempt, first or rerun: a spawn error, a stop, a kill and
// the time limit. done is false when the attempt ran to an exit code that needs more rules.
func classifyAttemptEnd(a AttemptResult, firstUpload bool) (PassOutcome, bool) {
	switch {
	case a.SpawnErr != nil:
		return PassOutcome{Status: status.Failed, Reason: "fault", Fault: "AAM-TOOL-03", Row: "P-spawn"}, true
	case a.Killed == "stop":
		return PassOutcome{Status: status.Abandoned, Reason: "stop", Row: "P-stop"}, true
	case a.Killed != "":
		return PassOutcome{Status: status.Failed, Reason: "fault", Fault: "AAM-TOOL-02", Retry: true, Row: "P-killed"}, true
	case a.Exit == 10:
		if firstUpload {
			return PassOutcome{Status: status.Partial, Reason: "first_upload", Row: "P-time-first"}, true
		}
		return PassOutcome{Status: status.Partial, Reason: "time_limit", Fault: "AAM-RUN-01", Row: "P-time"}, true
	}
	return PassOutcome{}, false
}

// cleanRun is true for exit 0 with a stats object, stats.errors 0 and no error line of any kind.
func cleanRun(a AttemptResult) bool {
	ev := a.Evidence
	return a.Exit == 0 && ev.Stats != nil && ev.Stats.Errors == 0 && !ev.Stats.FatalError &&
		ev.ErrorLineCount() == 0 && len(ev.Generic) == 0
}

// duplicatesOnly is true for exit 0 with a stats object, stats.errors 0, and no error line of any kind except
// "Duplicate object found in source" lines, of which there is at least one (U1).
func duplicatesOnly(a AttemptResult) bool {
	ev := a.Evidence
	if a.Exit != 0 || ev.Stats == nil || ev.Stats.Errors != 0 || ev.Stats.FatalError || len(ev.SourceDuplicates) == 0 ||
		len(ev.Companions) > 0 || len(ev.RootErrors) > 0 || len(ev.Fatal) > 0 || len(ev.Generic) > 0 {
		return false
	}
	for _, e := range ev.Errors {
		if !IsSourceDuplicateLine(LogLine{Msg: e.Msg}) {
			return false
		}
	}
	return true
}

func classifyExitZero(a AttemptResult, badReason, badFault string, badStatus status.Status, badRow string) PassOutcome {
	if !cleanRun(a) {
		return PassOutcome{Status: badStatus, Reason: badReason, Fault: badFault, Row: badRow}
	}
	st := a.Evidence.Stats
	reason := ""
	if st.Transfers == 0 && st.Deletes == 0 && st.Renames == 0 && st.Bytes == 0 {
		reason = "no_changes"
	}
	return PassOutcome{Status: status.Success, Reason: reason, Row: "P-success"}
}

func classifyRerun(in PassInput) PassOutcome {
	if in.Second == nil {
		return PassOutcome{Status: status.Partial, Reason: "rerun_not_run", Fault: "AAM-RUN-02", Row: "P-rerun-missing"}
	}
	second := *in.Second
	if o, done := classifyAttemptEnd(second, in.FirstUpload); done {
		o.Row = "rerun:" + o.Row
		return o
	}
	switch {
	case second.Exit == 0:
		if !cleanRun(second) {
			return PassOutcome{Status: status.Partial, Reason: "rerun_unproven", Fault: "AAM-RUN-02", Row: "P-rerun-unproven"}
		}
		if len(in.Rerun.Exclude) == 0 {
			return PassOutcome{Status: status.Partial, Reason: "no_skipped", Fault: "AAM-RUN-02", Row: "P-rerun-nolist"}
		}
		return PassOutcome{Status: status.SkippedFiles, Reason: "skipped", Skipped: append([]SkipCandidate(nil), in.Rerun.Exclude...), Row: "P-skipped"}
	case second.Exit == 3 || second.Evidence.HasSourceRootError():
		return PassOutcome{Status: status.Failed, Reason: "snapshot_lost", Fault: "AAM-SRC-01", Row: "P-rerun-source"}
	case second.Exit == 7:
		return PassOutcome{Status: status.Failed, Reason: "fault", Fault: "AAM-TOOL-04", Row: "P-rerun-exit7"}
	}
	return PassOutcome{Status: status.Partial, Reason: "rerun_failed", Fault: "AAM-RUN-02", Row: "P-rerun-failed"}
}

// rerunExitCode is the exit codes after which DecideRerun may allow a rerun.
func rerunExitCode(exit int) bool { return exit == 1 || exit == 4 || exit == 5 || exit == 6 }
