package notify

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/store"
)

// Thresholds of the run facts the runner records in detail_json (ARCHITECTURE s5, s6, s13, s14).
const (
	// SkippedCriticalNights: "a file skipped 3 nights is critical" (ARCHITECTURE s6 [d6], s13).
	SkippedCriticalNights = 3
	// WithoutSnapshotCriticalNights: "several nights in a row is critical" (ARCHITECTURE s5). The documents give
	// no number; 3 matches the skipped-files rule.
	WithoutSnapshotCriticalNights = 3
	// TimeLimitMailNights: a backup that stops at its time limit (PARTIAL time_limit) is mailed only when it
	// happens this many nights in a row for the same destination and year (P190). One night is on the dashboard.
	TimeLimitMailNights = 3
	// listRuneBudget keeps a rendered list under faults' 500-rune cap on one variable, with room for "and N more".
	listRuneBudget = 440
)

// runFacts is the part of runs.detail_json the run pipeline writes for these alerts (core/runner pipeline*.go).
// Pointers tell a missing key (row ended before the step, ABANDONED) from a false or zero value.
type runFacts struct {
	Deletions *struct {
		OverLimit *bool  `json:"over_limit"`
		Files     int    `json:"files"`
		Limit     *int64 `json:"limit"`
		Folders   []struct {
			Folder string `json:"Folder"`
			Files  int    `json:"Files"`
		} `json:"folders"`
	} `json:"deletions"`
	SourceVolume *struct {
		Verdict string `json:"verdict"`
		Current string `json:"current"`
	} `json:"source_volume"`
	WithoutSnapshot *bool `json:"without_snapshot"`
	// UnsupportedNames are the skipped paths whose name ends in a dot or a space (P159).
	UnsupportedNames []string `json:"unsupported_names"`
	// Verify is the quick check after the copy (verify.DailyVerdict, which has no JSON tags).
	Verify *struct {
		Fault   string `json:"Fault"`
		Failing int    `json:"Failing"`
	} `json:"verify"`
	// FullCheck is the full check of the year (runner fullCheckDetail).
	FullCheck *struct {
		CheckFails bool `json:"check_fails"`
		Remaining  int  `json:"remaining"`
	} `json:"full_check"`
}

// checkDifferences is the number of files a CHECK_FAILED differences row (AAM-CHK-01) found different, from what
// the run recorded: the full check's remaining differences when it failed the pass (it decides last), else the
// quick check's failing files. ok is false when the row recorded no count: the mail then says "an unknown number".
func checkDifferences(f runFacts) (n int, ok bool) {
	if f.FullCheck != nil && f.FullCheck.CheckFails && f.FullCheck.Remaining > 0 {
		return f.FullCheck.Remaining, true
	}
	if f.Verify != nil && f.Verify.Fault == faults.CodeCHK01 && f.Verify.Failing > 0 {
		return f.Verify.Failing, true
	}
	return 0, false
}

func parseRunFacts(detail string) runFacts {
	var f runFacts
	if detail != "" {
		_ = json.Unmarshal([]byte(detail), &f)
	}
	return f
}

// RunFactsIn is what OnRunEnd knows about one finished backup row for the rules of RunFactsDecide.
type RunFactsIn struct {
	OverLimit       bool   // detail.deletions.over_limit
	SerialVerdict   string // detail.source_volume.verdict ("" when absent)
	WithoutSnapshot *bool  // detail.without_snapshot; nil when the row did not record it
	SnapshotNights  int    // newest consecutive nights of (target, fy) backed up without a snapshot
	SkippedCritical int    // paths of this row skipped SkippedCriticalNights nights in a row or more
	Good            bool   // the row is a good backup (status.IsGood)
	// TimeLimitNights is the number of newest consecutive nights of (target, fy) that ended PARTIAL time_limit,
	// counted only when this row is one (0 otherwise).
	TimeLimitNights int
	// UnsupportedNames is the number of paths this row skipped because their name ends in a dot or a space (P159).
	UnsupportedNames int
}

// RunFactsOut is what OnRunEnd does for the row.
type RunFactsOut struct {
	Deletion      bool // raise AAM-DEL-01 (critical, one mail per night over the limit, no repeats: P164)
	Serial        bool // raise AAM-SRC-05 (critical, once per new serial)
	SerialClose   bool // the recorded serial is back (or acknowledged): close AAM-SRC-05
	Snapshot      bool // raise AAM-SNP-01 (critical)
	SnapshotClose bool // a snapshot was made: close AAM-SNP-01
	Skipped       bool // raise AAM-LCK-01 (critical, one incident per destination and year listing the paths)
	SkippedClose  bool // a good row with no path at the threshold: close AAM-LCK-01
	TimeLimit     bool // raise AAM-RUN-01 (warning, one mail for the streak; closed by a good row, P190, P164)
	Names         bool // raise AAM-NAM-01 (one incident per year folder listing the names, P159, P164)
	NamesClose    bool // a good row with no such name: close AAM-NAM-01 (one RESOLVED mail)
}

// RunFactsDecide is the pure rule table for the run facts. Below the thresholds nothing is mailed: the dashboard
// shows the row (MAIL-2, ARCHITECTURE s14: critical mail only for the P49 list, repeated skipped files or
// missing snapshots).
func RunFactsDecide(in RunFactsIn) RunFactsOut {
	var out RunFactsOut
	out.Deletion = in.OverLimit
	switch in.SerialVerdict {
	case guard.SerialChanged:
		out.Serial = true
	case guard.SerialSame:
		out.SerialClose = true
	}
	if in.WithoutSnapshot != nil {
		if *in.WithoutSnapshot {
			out.Snapshot = in.SnapshotNights >= WithoutSnapshotCriticalNights
		} else {
			out.SnapshotClose = true
		}
	}
	out.TimeLimit = in.TimeLimitNights >= TimeLimitMailNights
	out.Skipped = in.SkippedCritical > 0
	out.SkippedClose = in.Good && in.SkippedCritical == 0
	// P159: mailed from the first night (renaming is the fix, waiting does not help); not critical.
	out.Names = in.UnsupportedNames > 0
	out.NamesClose = in.Good && in.UnsupportedNames == 0
	return out
}

// SkippedCriticalPaths returns the skipped paths of one row that reached SkippedCriticalNights: recorded by this
// run (last_run_id) with a streak of at least the threshold. Longest streak first, then by path.
func SkippedCriticalPaths(rows []store.SkippedPath, runID int64) []store.SkippedPath {
	var out []store.SkippedPath
	for _, r := range rows {
		if r.LastRunID == nil || *r.LastRunID != runID || r.Streak < SkippedCriticalNights {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Streak != out[j].Streak {
			return out[i].Streak > out[j].Streak
		}
		return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path)
	})
	return out
}

// SnapshotNightsInRow counts the newest consecutive nights backed up without a snapshot. flags holds one entry
// per night, newest first: true = without a snapshot, false = with one, nil = not recorded (stops the count).
func SnapshotNightsInRow(flags []*bool) int {
	n := 0
	for _, f := range flags {
		if f == nil || !*f {
			break
		}
		n++
	}
	return n
}

// TimeLimitNightsInRow counts the newest consecutive nights that ended PARTIAL time_limit. limited holds one
// entry per night, newest first: true = that night's last row stopped at the time limit.
func TimeLimitNightsInRow(limited []bool) int {
	n := 0
	for _, l := range limited {
		if !l {
			break
		}
		n++
	}
	return n
}

// ListLine joins items with "; " within budget runes. Items that do not fit are counted: "and N more".
func ListLine(items []string, budget int) string {
	var b strings.Builder
	shown := 0
	for i, it := range items {
		sep := ""
		if i > 0 {
			sep = "; "
		}
		rest := len(items) - i - 1
		tail := 0
		if rest > 0 {
			tail = utf8.RuneCountInString(fmt.Sprintf("; and %d more", rest))
		}
		if utf8.RuneCountInString(b.String())+utf8.RuneCountInString(sep+it)+tail > budget && shown > 0 {
			break
		}
		if utf8.RuneCountInString(sep+it) > budget {
			break
		}
		b.WriteString(sep + it)
		shown++
	}
	if more := len(items) - shown; more > 0 {
		if shown > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "and %d more", more)
	}
	return b.String()
}

// nightOf is the IST date of a run's scheduled time, the "night" of the run.
func nightOf(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2006-01-02")
}
