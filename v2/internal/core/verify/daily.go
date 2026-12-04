// Package verify implements pure (L0) daily-check and weekly-audit verdict rules.
package verify

import (
	"strings"
	"time"
)

// Sym is one rclone --combined status symbol ('+', '-', '*', '!', '=').
type Sym byte

// Entry is one parsed line from rclone --combined diff output.
type Entry struct {
	Sym  Sym
	Path string
}

// TimeInfo holds a source or destination timestamp when known.
type TimeInfo struct {
	T     time.Time
	Known bool
}

// DailyInput holds all inputs for DecideDaily (13 s3.1).
type DailyInput struct {
	Exit          int
	Killed        string // "" | "stall" | "wall" | "deadline" | "stop"
	SpawnErr      bool
	DiffParsed    bool
	Entries       []Entry
	SourceTimes   map[string]TimeInfo // key = NormPath(path)
	Locked        map[string]bool     // key = NormPath(path)
	SyncStartedAt time.Time
	// Now is when the check ended. A source time after it is not "changed during the run" (a wrong clock on the
	// PC that saved the file, review R1-13). Zero: no upper bound.
	Now time.Time
	// Listed is the copied.txt list the check was given. Every listed file must have an entry in the diff file or
	// be in Vanished: rclone check --files-from-raw skips a listed file it cannot find at the source without an
	// error, so a missing entry means the file was not compared (review R1-5). Empty: no coverage rule.
	Listed []string
	// Vanished holds the listed files (NormPath) found missing at the source after the check: deleted or moved
	// since the copy, so changed during the run (excused, like AF-12).
	Vanished map[string]bool
	// SourceDuplicates is the number of "Duplicate object found in source" lines in the check's log (U1): rclone
	// dropped a source name that folds to another one, so that file was not compared. Not zero: never a pass.
	SourceDuplicates int
}

// DailyVerdict is the outcome of DecideDaily.
type DailyVerdict struct {
	Pass          bool
	Reason        string // "" | "differences" | "could_not_check"
	Fault         string // "" | "AAM-CHK-01" | "AAM-CHK-02"
	DiffTotal     int
	ExcusedAF12   int
	ExcusedLocked int
	Failing       int
	// ExcusedVanished counts listed files gone from the source since the copy (not compared, excused).
	ExcusedVanished int `json:",omitempty"`
	// Uncompared counts listed files neither compared nor gone from the source (the check could not prove them).
	Uncompared int `json:",omitempty"`
	// Skipped names why the check did not run (spec 07 s6.8.5, "nothing_copied"). Empty when the check ran.
	Skipped string `json:"skipped,omitempty"`
}

// NormPath normalises a relative path for map lookups: '\' -> '/', trim leading '/' and './', lower-case.
func NormPath(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	for {
		if strings.HasPrefix(p, "./") {
			p = p[2:]
			continue
		}
		if strings.HasPrefix(p, "/") {
			p = p[1:]
			continue
		}
		break
	}
	return strings.ToLower(p)
}

// DailyPrecheck determines whether the daily check should run for a finished transfer (13 s6.2).
func DailyPrecheck(kind string, copiedCount int, transfers *int64) (run bool, skipped string, v *DailyVerdict) {
	// Only the NAS leg ("nas" in the spec, "smb" as the runtime target kind) uses the
	// copied-count shortcut; every other kind (cloud, gcs) always runs the check.
	if kind != "nas" && kind != "smb" {
		return true, "", nil
	}
	if copiedCount == 0 {
		if transfers != nil && *transfers > 0 {
			return false, "", &DailyVerdict{
				Pass:   false,
				Reason: "could_not_check",
				Fault:  "AAM-CHK-02",
			}
		}
		return false, "nothing_copied", &DailyVerdict{Pass: true}
	}
	return true, "", nil
}

// DecideDaily evaluates the daily post-transfer check verdict (13 s6.3).
func DecideDaily(in DailyInput) DailyVerdict {
	if in.SpawnErr || in.Killed != "" || in.SourceDuplicates > 0 {
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}

	if !in.DiffParsed {
		// An unreadable diff file proves nothing, whatever the exit code (R1-5).
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}
	hasNonEq, compared := false, 0
	seen := make(map[string]bool, len(in.Entries))
	for _, e := range in.Entries {
		seen[NormPath(e.Path)] = true
		if e.Sym != '=' {
			hasNonEq = true
		} else {
			compared++
		}
	}
	// Coverage (R1-5): every listed file was compared or is gone from the source since the copy.
	vanished, uncompared := 0, 0
	for _, p := range in.Listed {
		k := NormPath(p)
		switch {
		case seen[k]:
		case in.Vanished[k]:
			vanished++
		default:
			uncompared++
		}
	}
	if uncompared > 0 {
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02", ExcusedVanished: vanished, Uncompared: uncompared}
	}

	if in.Exit == 0 {
		if hasNonEq || compared == 0 {
			// A difference with exit 0 contradicts itself; a check that compared nothing is never a pass
			// (ARCHITECTURE s12).
			return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02", ExcusedVanished: vanished}
		}
		return DailyVerdict{Pass: true, ExcusedVanished: vanished}
	}

	if in.Exit != 1 {
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}

	var diffTotal, excusedAF12, excusedLocked, failingDiff, failingErr int
	for _, e := range in.Entries {
		if e.Sym == '=' {
			continue
		}
		diffTotal++
		k := NormPath(e.Path)
		switch e.Sym {
		case '+', '*':
			if in.Locked[k] {
				excusedLocked++
			} else if st, ok := in.SourceTimes[k]; ok && st.Known && !st.T.Before(in.SyncStartedAt) && (in.Now.IsZero() || !st.T.After(in.Now)) {
				excusedAF12++
			} else {
				failingDiff++
			}
		case '!':
			if in.Locked[k] {
				excusedLocked++
			} else {
				failingErr++
			}
		default: // '-' or unexpected symbol
			failingErr++
		}
	}

	if diffTotal == 0 {
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}
	if failingDiff > 0 {
		return DailyVerdict{
			Pass:            false,
			Reason:          "differences",
			Fault:           "AAM-CHK-01",
			DiffTotal:       diffTotal,
			ExcusedAF12:     excusedAF12,
			ExcusedLocked:   excusedLocked,
			ExcusedVanished: vanished,
			Failing:         failingDiff + failingErr,
		}
	}
	if failingErr > 0 {
		return DailyVerdict{
			Pass:            false,
			Reason:          "could_not_check",
			Fault:           "AAM-CHK-02",
			DiffTotal:       diffTotal,
			ExcusedAF12:     excusedAF12,
			ExcusedLocked:   excusedLocked,
			ExcusedVanished: vanished,
			Failing:         failingErr,
		}
	}
	return DailyVerdict{
		Pass:            true,
		DiffTotal:       diffTotal,
		ExcusedAF12:     excusedAF12,
		ExcusedLocked:   excusedLocked,
		ExcusedVanished: vanished,
	}
}
