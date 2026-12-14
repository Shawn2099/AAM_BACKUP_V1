// Package status defines the canonical AAM run status taxonomy, categories, and pure classification helpers.
package status

import (
	"strconv"
	"time"
)

// Status represents the database text of a run status.
type Status string

const (
	Queued          Status = "QUEUED"
	Running         Status = "RUNNING"
	Success         Status = "SUCCESS"
	SkippedFiles    Status = "SKIPPED_FILES" // was LOCKED_FILES (migration 002); COPY_ONLY is gone (P43)
	Partial         Status = "PARTIAL"
	Blocked         Status = "BLOCKED"
	Failed          Status = "FAILED"
	CheckFailed     Status = "CHECK_FAILED"
	Missed          Status = "MISSED"
	Abandoned       Status = "ABANDONED"
	Retired         Status = "RETIRED"
	Verified        Status = "VERIFIED"
	PendingBackup   Status = "PENDING_BACKUP"
	AuditIncomplete Status = "AUDIT_INCOMPLETE"
	AuditFailed     Status = "AUDIT_FAILED"
)

// Cat groups statuses for UI and reporting.
type Cat string

const (
	CatRunning   Cat = "running"
	CatOK        Cat = "ok"
	CatAttention Cat = "attention"
	CatAction    Cat = "action"
	CatIdle      Cat = "idle"
)

// CatchupThreshold is the delay beyond which a scheduled run is labelled catch-up.
const CatchupThreshold = 5 * time.Minute

var allStatuses = []Status{
	Queued, Running, Success, SkippedFiles, Partial, Blocked, Failed,
	CheckFailed, Missed, Abandoned, Retired, Verified, PendingBackup, AuditIncomplete, AuditFailed,
}

var knownSet = func() map[Status]bool {
	m := make(map[Status]bool, len(allStatuses))
	for _, s := range allStatuses {
		m[s] = true
	}
	return m
}()

// All returns the 15 canonical statuses in 03 s4.1 table order.
func All() []Status {
	out := make([]Status, len(allStatuses))
	copy(out, allStatuses)
	return out
}

// Parse performs an exact, case-sensitive match against the canonical statuses.
func Parse(s string) (Status, bool) {
	st := Status(s)
	return st, knownSet[st]
}

// IsTerminal reports whether s is a terminal status. Unknown statuses are terminal.
func IsTerminal(s Status) bool {
	return s != Queued && s != Running
}

// Category returns the UI/reporting category for s. Unknown statuses map to CatAction.
func Category(s Status) Cat {
	switch s {
	case Queued, Running:
		return CatRunning
	case Success, Verified, PendingBackup:
		return CatOK
	case SkippedFiles, Partial, AuditIncomplete:
		return CatAttention
	case Retired:
		return CatIdle
	default:
		return CatAction
	}
}

// IsGood reports whether s counts as a good backup outcome for job: SUCCESS or SKIPPED_FILES
// (ARCHITECTURE s13, "Backed up").
func IsGood(job string, s Status) bool {
	if job != "backup" {
		return false
	}
	return s == Success || s == SkippedFiles
}

// GoodStatuses returns the statuses that satisfy IsGood("backup", s).
func GoodStatuses() []Status {
	return []Status{Success, SkippedFiles}
}

// RetiresYear reports whether a backup pass that ended with s may retire its financial year
// (ARCHITECTURE s13, "Final"): only SUCCESS. A SKIPPED_FILES pass left files out, so it never retires
// a year (R5).
func RetiresYear(job string, s Status) bool {
	return job == "backup" && s == Success
}

// Allowed reports whether status s is legal for job.
func Allowed(job string, s Status) bool {
	if !knownSet[s] {
		return false
	}
	switch job {
	case "backup":
		switch s {
		case Queued, Running, Failed, Abandoned, Success, SkippedFiles, Partial, Blocked, CheckFailed, Retired, Missed:
			return true
		}
	case "weekly_audit":
		switch s {
		case Queued, Running, Failed, Abandoned, Missed, Verified, PendingBackup, AuditIncomplete, AuditFailed, Success:
			return true
		}
	case "weekly_report", "monthly_report", "maintenance":
		switch s {
		case Queued, Running, Failed, Abandoned, Success:
			return true
		}
	}
	return false
}

var allowedReasons = map[Status]map[string]bool{
	Success:     {"": true, "no_changes": true, "nothing_to_do": true, ReasonNothingToCompare: true, ReasonNotInstalled: true},
	Partial:     {"time_limit": true, "first_upload": true, "errors": true},
	Failed:      {"fault": true, "unproven": true},
	Blocked:     {"g1": true, "target": true},
	Missed:      {"gap": true, "budget": true, "superseded": true, ReasonClockAhead: true, ReasonDestOff: true},
	Abandoned:   {"crash": true, "stop": true, "upgrade": true, "reboot": true, ReasonClockAhead: true},
	Retired:     {"accepted": true, "folder_retired": true},
	CheckFailed: {"differences": true, "could_not_check": true},
}

// ReasonNothingToCompare is the status_reason of a SUCCESS weekly_audit row that compared no file (the year folder
// is empty at both ends, R4). It is a clean result, never VERIFIED; the word is verify.FullNothingToCompare.
const ReasonNothingToCompare = "nothing_to_compare"

// ReasonClockAhead is the status_reason of a QUEUED row the scheduler ended without running because its
// scheduled_for lies in the future: it was queued while the server clock was ahead, then the clock was corrected
// (TIME-5, schedule.ClockAheadFor). MISSED for jobs that have it, ABANDONED for the others. No mail.
const ReasonClockAhead = "clock_ahead"

// ReasonDestOff is the status_reason of a QUEUED backup or weekly_audit row the runner ended without running
// because its destination was switched off after the row was queued (P183, P165: no backups when off). No mail.
// The word is provisional (P180).
const ReasonDestOff = "dest_off"

// EndedDestOff reports whether a row ended without running because its destination was switched off (MISSED
// dest_off). It stands for no night and no check: the dashboard's colours and strip and the report's nights and
// exceptions leave it out, so a switched-off destination does not show a failure for it (P183).
func EndedDestOff(s Status, reason string) bool {
	return s == Missed && reason == ReasonDestOff
}

// ReasonFirstUpload is the status_reason of a PARTIAL backup pass that stopped because the first upload
// continues the next night. It is progress, not a failure (no mail, not a missed backup).
const ReasonFirstUpload = "first_upload"

// ReasonNotInstalled is the status_reason of a SUCCESS report row whose period ended before AAM was installed:
// nothing was sent (2.1 #78, report.NoteNotInstalled).
const ReasonNotInstalled = "not_installed"

// ReasonAllowed reports whether reason is permitted for status s.
func ReasonAllowed(s Status, reason string) bool {
	if !knownSet[s] {
		return false
	}
	if set, ok := allowedReasons[s]; ok {
		return set[reason]
	}
	return reason == ""
}

// EmptyCurrentYear reports whether a pass that ended with s and reason found the current year's folder empty at
// both ends. The pass counts as a good run, but it protects nothing, so the status page and the weekly report
// show it amber (#36). It is no incident and sends no mail.
func EmptyCurrentYear(s Status, reason string) bool {
	return s == Success && reason == "nothing_to_do"
}

// EmptyYearText is the line shown for an empty current-year folder (#36). year "" is a whole-folder row, which has
// no year: the line then names the source folder (#98).
func EmptyYearText(year string) string {
	if year == "" {
		return "Nothing to back up yet. The source folder is empty. Make sure that the source folder is the correct one."
	}
	return "Nothing to back up yet. The folder " + year + " is empty. Make sure that the source folder is the correct one."
}

// Label returns the human-readable label for status s, reason, and lockedCount.
func Label(s Status, reason string, lockedCount int) string {
	switch s {
	case Queued:
		return "Waiting"
	case Running:
		return "Running now"
	case Success:
		switch reason {
		case "no_changes":
			return "No changes"
		case "nothing_to_do":
			return "Nothing to back up yet"
		case ReasonNothingToCompare:
			return "Passed, nothing to compare"
		case ReasonNotInstalled:
			return "No report. This period ended before AAM Backup was installed"
		default:
			return "Completed"
		}
	case SkippedFiles:
		if lockedCount == 1 {
			return "Completed. AAM Backup skipped 1 file"
		}
		if lockedCount >= 2 {
			return "Completed. AAM Backup skipped " + strconv.Itoa(lockedCount) + " files"
		}
		return "Completed. AAM Backup skipped some files"
	case Partial:
		switch reason {
		case "time_limit":
			return "Not complete (time limit)"
		case "first_upload":
			return "Not complete (first backup)"
		case "errors":
			return "Not complete (AAM Backup could not copy some files)"
		default:
			return "Not complete"
		}
	case Blocked:
		return "Stopped to protect your files"
	case Failed:
		return "Failed"
	case CheckFailed:
		return "Copied. The daily check found a problem"
	case Missed:
		if reason == ReasonClockAhead {
			return "Did not run (the clock of the main server was ahead)"
		}
		if reason == ReasonDestOff {
			return "Did not run (destination turned off)"
		}
		return "Did not run"
	case Abandoned:
		if reason == ReasonClockAhead {
			return "Did not run (the clock of the main server was ahead)"
		}
		return "Not complete (stopped before the end)"
	case Retired:
		return "FY folder closed, backup kept"
	case Verified:
		return "Passed"
	case PendingBackup:
		return "Passed. Newer files wait for the next backup"
	case AuditIncomplete:
		return "Weekly check did not finish"
	case AuditFailed:
		return "Weekly check found differences"
	default:
		if s == "" {
			return "Unknown"
		}
		return string(s)
	}
}

// IsCatchup reports whether a run started strictly more than CatchupThreshold after scheduledFor.
func IsCatchup(trigger string, scheduledFor, startedAt time.Time) bool {
	if trigger != "scheduled" || startedAt.IsZero() {
		return false
	}
	return startedAt.Sub(scheduledFor) > CatchupThreshold
}

// TriggerLabel returns the human-readable label for a run's trigger and reason.
func TriggerLabel(trigger, reason string, catchup bool) string {
	switch trigger {
	case "scheduled":
		if catchup {
			return "Scheduled (late)"
		}
		return "Scheduled"
	case "manual":
		return "Manual"
	case "retry":
		switch reason {
		case "transport":
			return "Retry after a network error"
		case "mail":
			return "Try again after the report email failed"
		case "after_crash":
			return "Try again after a stop"
		case "upgrade":
			return "Try again after an upgrade"
		case "first_upload":
			return "First upload continues"
		default:
			return "Try again"
		}
	default:
		return trigger
	}
}
