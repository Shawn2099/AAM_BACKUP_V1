package verify

import (
	"time"

	"aam/internal/buildinfo"
)

// Night rules. A run belongs to the night that began on the evening before it: the Indian-time date of the
// run time minus NightShift. A run at 23:00 on Saturday and one at 05:00 on Sunday are both Saturday night.
const NightShift = 12 * time.Hour

// NightDate returns the night of t as YYYY-MM-DD (Indian time).
func NightDate(t time.Time) string {
	return t.In(buildinfo.IST()).Add(-NightShift).Format("2006-01-02")
}

// NightWeekday returns the weekday of the night of t.
func NightWeekday(t time.Time) time.Weekday {
	return t.In(buildinfo.IST()).Add(-NightShift).Weekday()
}

// IsCheckNight reports whether the weekly full check of target runs after its backup on the night of
// scheduledFor (P88: NAS on Saturday night, cloud on Sunday night). Any other target never has a check night.
func IsCheckNight(target string, scheduledFor time.Time) bool {
	switch target {
	case "nas":
		return NightWeekday(scheduledFor) == time.Saturday
	case "cloud":
		return NightWeekday(scheduledFor) == time.Sunday
	}
	return false
}

// FullCheckWanted reports whether the full check runs after a pass: only on a check night and only after a
// pass that ended SUCCESS or SKIPPED_FILES (ARCHITECTURE s12 [d6]: otherwise the check waits for the next
// night). reason is "" when it runs, else "not_check_night" or "backup_not_good".
func FullCheckWanted(checkNight bool, passStatus string) (bool, string) {
	if !checkNight {
		return false, "not_check_night"
	}
	if passStatus != "SUCCESS" && passStatus != "SKIPPED_FILES" {
		return false, "backup_not_good"
	}
	return true, ""
}

// Repair limits (ARCHITECTURE s12 [d6], P121): no repair when more than 1% of the compared files differ and
// at least RepairMinDiffs do. That many points to a wrong destination or snapshot, not to damage.
const RepairMinDiffs = 50

// RepairInput are the facts the repair rule needs.
type RepairInput struct {
	Compared       int  // files the check compared ('=' and '*')
	Repairable     int  // '+' and '*' entries: missing or different at the destination
	ClockConfirmed bool // the clock gate said confirmed for this run
	MarkerOK       bool // the destination marker guard passed for this run
	SourceReadable bool // the check read the source without errors ('!' entries or error lines)
}

// RepairDecision says whether the repair copy runs.
type RepairDecision struct {
	Allowed bool
	Reason  string // "" when allowed; nothing_to_repair, clock, marker, source, over_limit
}

// DecideRepair applies ARCHITECTURE s12 (P99, P103, P121).
func DecideRepair(in RepairInput) RepairDecision {
	switch {
	case in.Repairable == 0:
		return RepairDecision{Reason: "nothing_to_repair"}
	case !in.ClockConfirmed:
		return RepairDecision{Reason: "clock"}
	case !in.MarkerOK:
		return RepairDecision{Reason: "marker"}
	case !in.SourceReadable:
		return RepairDecision{Reason: "source"}
	case overRepairLimit(in.Repairable, in.Compared):
		return RepairDecision{Reason: "over_limit"}
	}
	return RepairDecision{Allowed: true}
}

// overRepairLimit: more than 1% of the compared files, and at least RepairMinDiffs.
func overRepairLimit(diffs, compared int) bool {
	return diffs >= RepairMinDiffs && diffs*100 > compared
}

// CheckRun is one rclone check (the full check or the second check after the repair).
type CheckRun struct {
	Ran        bool
	Exit       int
	Killed     string // "", "stop", "stall", "wall", "deadline"
	SpawnErr   bool
	DiffParsed bool
	Entries    []Entry
	// SourceDuplicates is the number of "Duplicate object found in source" lines in the check's log (U1): rclone
	// dropped a source name that folds to another one, so that file was not compared. Not zero: never a pass.
	SourceDuplicates int
}

// FullCheckInput is the whole full check of one pass.
type FullCheckInput struct {
	Check    CheckRun
	Repair   RepairDecision
	Repaired bool     // the repair copy ran and exited 0
	Recheck  CheckRun // the second check of the repaired paths; Ran false when no repair ran
}

// Full check results.
const (
	FullVerified         = "verified"           // compared at least one file, no difference
	FullNothingToCompare = "nothing_to_compare" // the folder is empty at both ends
	FullRepaired         = "repaired"           // differences found, repaired, the second check is clean
	FullDifferences      = "differences"        // differences remain: CHECK_FAILED
	FullIncomplete       = "incomplete"         // the check did not finish (time limit, stop, kill): tried next night
	FullCouldNotCheck    = "could_not_check"    // the check failed or read errors: not verified
)

// FullCheckVerdict is the outcome of DecideFullCheck.
type FullCheckVerdict struct {
	Result     string `json:"result"`
	Compared   int    `json:"compared"`
	Missing    int    `json:"missing"`     // '+' entries of the first check
	Different  int    `json:"different"`   // '*' entries
	Extra      int    `json:"extra"`       // '-' entries: never repaired (left to the next sync), still a difference
	Errors     int    `json:"errors"`      // '!' entries
	Remaining  int    `json:"remaining"`   // differences left after the repair (or all, when no repair ran)
	CheckFails bool   `json:"check_fails"` // the pass becomes CHECK_FAILED differences
}

// CountEntries counts the --combined entries by symbol.
func CountEntries(es []Entry) (same, missing, different, extra, errs int) {
	for _, e := range es {
		switch e.Sym {
		case '=':
			same++
		case '+':
			missing++
		case '*':
			different++
		case '-':
			extra++
		case '!':
			errs++
		}
	}
	return
}

// DecideFullCheck decides the full check of one pass (ARCHITECTURE s12). A check that compared nothing is never
// verified; a check that did not finish is incomplete, never verified; differences that the repair did not fix,
// '-' entries included, make the pass CHECK_FAILED.
func DecideFullCheck(in FullCheckInput) FullCheckVerdict {
	c := in.Check
	if !c.Ran || c.SpawnErr {
		return FullCheckVerdict{Result: FullCouldNotCheck}
	}
	if c.Killed != "" {
		return FullCheckVerdict{Result: FullIncomplete}
	}
	if !c.DiffParsed || (c.Exit != 0 && c.Exit != 1) || c.SourceDuplicates > 0 {
		return FullCheckVerdict{Result: FullCouldNotCheck}
	}
	same, missing, different, extra, errs := CountEntries(c.Entries)
	v := FullCheckVerdict{Compared: same + different, Missing: missing, Different: different, Extra: extra, Errors: errs}
	if errs > 0 {
		v.Result = FullCouldNotCheck
		return v
	}
	diffs := missing + different + extra
	if diffs == 0 {
		if c.Exit != 0 {
			v.Result = FullCouldNotCheck // rclone says it failed but listed no difference
			return v
		}
		if v.Compared == 0 {
			v.Result = FullNothingToCompare
			return v
		}
		v.Result = FullVerified
		return v
	}
	v.Remaining = diffs
	if in.Repair.Allowed && in.Repaired && in.Recheck.Ran {
		r := in.Recheck
		if r.SpawnErr || r.Killed != "" || !r.DiffParsed || (r.Exit != 0 && r.Exit != 1) || r.SourceDuplicates > 0 {
			v.Result = FullDifferences
			v.CheckFails = true
			return v
		}
		_, m2, d2, x2, e2 := CountEntries(r.Entries)
		v.Remaining = m2 + d2 + x2 + e2 + extra
		if v.Remaining == 0 && r.Exit == 0 {
			v.Result = FullRepaired
			return v
		}
		if v.Remaining == 0 {
			v.Remaining = missing + different + extra // exit 1 with no entries: unproven
		}
	}
	v.Result = FullDifferences
	v.CheckFails = true
	return v
}

// QuickPrecheck decides whether the quick hash check of the copied files runs (ARCHITECTURE s12): it compares
// the files both attempts copied. An empty list with nothing transferred skips it ("nothing_copied"); an empty
// list while rclone reports transfers cannot be checked (the list is lost): could_not_check.
func QuickPrecheck(copied int, transfers int64, statsKnown bool) (run bool, skipped string, v *DailyVerdict) {
	if copied > 0 {
		return true, "", nil
	}
	if !statsKnown || transfers > 0 {
		return false, "", &DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}
	return false, "nothing_copied", &DailyVerdict{Pass: true}
}
