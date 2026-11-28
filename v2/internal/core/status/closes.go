package status

// Incident identifies an open problem for run-based incident closing.
type Incident struct {
	Class  string
	Guard  string
	Target string
	FY     string
	Job    string
}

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
}

func hasGuardPass(verdicts []Verdict, guard string) bool {
	for _, v := range verdicts {
		if v.Guard == guard && (v.Verdict == "PASS" || v.Verdict == "ADOPTED") {
			return true
		}
	}
	return false
}

// ClosesIncident reports whether out closes inc per 03 s7.3.
func ClosesIncident(inc Incident, out Outcome) (closes bool, note string) {
	good := IsGood(out.Job, out.Status)
	sameT := inc.Target == out.Target
	sameFY := inc.FY == out.FY

	switch inc.Class {
	case "run_failed":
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
			if out.Job == "backup" && sameT && hasGuardPass(out.Verdicts, "TARGET") {
				return true, "guard_passed"
			}
		case "G1", "BACKSTOP":
			if out.Job == "backup" && sameT && sameFY && hasGuardPass(out.Verdicts, inc.Guard) {
				return true, "guard_passed"
			}
		}
		return false, ""
	case "copy_only":
		if out.Job == "backup" && good && out.Mode == "SYNC" && sameT && sameFY {
			return true, "sync_good"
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
	case "audit":
		if out.Job == "weekly_audit" && sameT && (out.Status == Verified || out.Status == PendingBackup) {
			return true, "audit_ok"
		}
		return false, ""
	default:
		return false, ""
	}
}
