package status

// Incident identifies an open problem for run-based incident closing.
type Incident struct {
	Class  string
	Guard  string
	Target string
	FY     string
	Job    string
	// Fault is the incident's fault code (store.Incident.FaultCode). Only AAM-CHK-01 changes the rule today.
	Fault string
}

// FaultCheckDifferences is faults.CodeCHK01 (a test keeps the two equal; L0 packages do not import each other).
const FaultCheckDifferences = "AAM-CHK-01"

// Verdict records one guard verdict from runs.detail_json.verdicts.
type Verdict struct {
	Guard   string
	Verdict string
}

// Outcome summarizes a terminal run for incident closing.
type Outcome struct {
	Job      string
	Target   string
	FY       string
	Status   Status
	Mode     string
	Verdicts []Verdict
	// WholeFolder is true when the row is a pass of whole-folder mode (source mode whole_drive): it has no year,
	// and it speaks for the whole source folder. An incident keyed by a year, opened before the owner switched to
	// the mode, is then closed by it as one with no year (#114). The caller decides the mode; this package stays
	// free of config (L0).
	WholeFolder bool
	// FullCheckClean is true when the row is a backup pass whose detail.full_check records a check that ran to
	// the end with no difference left (verify.FullCheckRecord.Clean: verified, repaired or nothing to compare).
	// The caller parses the detail; this package stays free of JSON (L0).
	FullCheckClean bool
}

// SameYear reports whether an incident of year incFY and a row of year rowFY are about the same year. In
// whole-folder mode (#114) the row has no year and covers the whole source folder, so the incident's year does not
// matter: an incident opened in year-folder mode, before the switch, closes like one with no year.
func SameYear(incFY, rowFY string, wholeFolder bool) bool {
	return wholeFolder || incFY == rowFY
}

func hasGuardPass(verdicts []Verdict, guard string) bool {
	for _, v := range verdicts {
		if v.Guard == guard && (v.Verdict == "PASS" || v.Verdict == "ADOPTED") {
			return true
		}
	}
	return false
}

// hasGuardBlock reports a BLOCK verdict of guard.
func hasGuardBlock(verdicts []Verdict, guard string) bool {
	for _, v := range verdicts {
		if v.Guard == guard && v.Verdict == "BLOCK" {
			return true
		}
	}
	return false
}

// hasGuardNotFailed reports a verdict of guard that is not FAIL (PASS, BLOCK, ADOPTED).
func hasGuardNotFailed(verdicts []Verdict, guard string) bool {
	for _, v := range verdicts {
		if v.Guard == guard && v.Verdict != "FAIL" {
			return true
		}
	}
	return false
}

// ClosesIncident reports whether out closes inc per 03 s7.3.
func ClosesIncident(inc Incident, out Outcome) (closes bool, note string) {
	good := IsGood(out.Job, out.Status)
	sameT := inc.Target == out.Target
	sameFY := SameYear(inc.FY, out.FY, out.WholeFolder)

	switch inc.Class {
	case "run_failed":
		// AAM-CHK-01 (the full check found differences) closes only on a later full check of the same target
		// (and year) that ran to the end with nothing left. A good backup, an unfinished check, or a check that
		// did not run says nothing about the files that differed.
		if inc.Fault == FaultCheckDifferences {
			if out.Job == "backup" && sameT && (inc.FY == "" || sameFY) && out.FullCheckClean {
				return true, "check_ok"
			}
			return false, ""
		}
		switch inc.Job {
		case "weekly_report", "monthly_report", "maintenance":
			if out.Job == inc.Job && out.Status == Success {
				return true, "good_run"
			}
			return false, ""
		default:
			if out.Job == "backup" && good && sameT && (inc.FY == "" || sameFY) {
				return true, "good_run"
			}
			return false, ""
		}
	case "blocked":
		switch inc.Guard {
		case "TARGET":
			// A layout block (AAM-DST-15, #19) records TARGET PASS too, but the pass is still blocked: it closes nothing.
			if out.Job == "backup" && sameT && hasGuardPass(out.Verdicts, "TARGET") && !hasGuardBlock(out.Verdicts, "LAYOUT") {
				return true, "guard_passed"
			}
		case "G1":
			if out.Job == "backup" && sameT && sameFY && hasGuardPass(out.Verdicts, inc.Guard) {
				return true, "guard_passed"
			}
		}
		return false, ""
	case "yearfolder":
		// AAM-FY-05 / AAM-FY-06 (P78, P192): one incident per year for every destination (no target). It closes
		// once a backup pass of the year on any destination got past the year-folder rules: its G1 check found
		// the folder (exactly one matching folder; PASS, or BLOCK for an empty one), or the row is good. A missing
		// source root (G1 FAIL) does not close it.
		if out.Job == "backup" && sameFY && (good || hasGuardNotFailed(out.Verdicts, "G1")) {
			if out.WholeFolder {
				// The year-folder problem does not apply in whole-folder mode. The note is stored as the incident's
				// close note, so it must not say that the folder was found.
				return true, "AAM Backup now backs up the whole folder, so this year-folder problem no longer applies."
			}
			return true, "folder_found"
		}
		return false, ""
	case "crash_loop":
		if out.Job == "backup" && good && sameT && sameFY {
			return true, "good_run"
		}
		return false, ""
	case "stale":
		if out.Job == "backup" && good && sameT {
			return true, "good_run"
		}
		return false, ""
	case "mail":
		// #56: a report that could not be mailed (AAM-MAIL-01/02 of a report row) closes when a later report of
		// the same kind is sent.
		if (inc.Job == "weekly_report" || inc.Job == "monthly_report") && out.Job == inc.Job && out.Status == Success {
			return true, "report_sent"
		}
		return false, ""
	case "audit":
		if out.Job == "weekly_audit" && sameT && (out.Status == Verified || out.Status == PendingBackup || out.Status == Success) {
			return true, "audit_ok"
		}
		// The weekly full check now runs inside the backup on check nights (P118, P120). A clean check of the
		// same destination and year closes the incident; an incomplete one, one with differences left, or a
		// backup without a check does not. The year must match: one year's check says nothing of another's.
		if out.Job == "backup" && sameT && sameFY && out.FullCheckClean {
			return true, "check_ok"
		}
		return false, ""
	default:
		return false, ""
	}
}
