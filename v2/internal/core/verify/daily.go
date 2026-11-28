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
	if in.SpawnErr || in.Killed != "" {
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}

	hasNonEq := false
	for _, e := range in.Entries {
		if e.Sym != '=' {
			hasNonEq = true
			break
		}
	}

	if in.Exit == 0 {
		if !in.DiffParsed || !hasNonEq {
			return DailyVerdict{Pass: true}
		}
		return DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	}

	if in.Exit != 1 || !in.DiffParsed {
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
			} else if st, ok := in.SourceTimes[k]; ok && st.Known && !st.T.Before(in.SyncStartedAt) {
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
			Pass:          false,
			Reason:        "differences",
			Fault:         "AAM-CHK-01",
			DiffTotal:     diffTotal,
			ExcusedAF12:   excusedAF12,
			ExcusedLocked: excusedLocked,
			Failing:       failingDiff + failingErr,
		}
	}
	if failingErr > 0 {
		return DailyVerdict{
			Pass:          false,
			Reason:        "could_not_check",
			Fault:         "AAM-CHK-02",
			DiffTotal:     diffTotal,
			ExcusedAF12:   excusedAF12,
			ExcusedLocked: excusedLocked,
			Failing:       failingErr,
		}
	}
	return DailyVerdict{
		Pass:          true,
		DiffTotal:     diffTotal,
		ExcusedAF12:   excusedAF12,
		ExcusedLocked: excusedLocked,
	}
}
