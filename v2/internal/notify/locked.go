package notify

import (
	"crypto/sha1"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// LockedEscalationRuns is the number of consecutive newest backup rows that must all list a path as
// locked for rule (a) of 03 s18.12 (03 s9 constants table: 7).
const LockedEscalationRuns = 7

// lockedMinBaselineRows is the number of rows started at or after baseline_since that rule (b) needs.
const lockedMinBaselineRows = 2

// LockedRow is one backup row of (target, fy), newest first (14 s6.8).
type LockedRow struct {
	RunID     int64
	StartedAt time.Time
	Good      bool
	Paths     map[string]string // lower-case path -> original spelling
}

// LockedPath is one escalated path. Path is the original spelling from the newest row; Days is N.
type LockedPath struct {
	Path string
	Days int
}

// LockedEscalations applies 14 s6.8 steps 1-3 (03 s18.12). baselineSince nil disables rule (b).
// Good is not read: a row with a non-good terminal status still counts for rule (a).
// A path that meets both rules gives one result.
func LockedEscalations(rows []LockedRow, baselineSince *time.Time) []LockedPath {
	if len(rows) == 0 {
		return nil
	}

	// Step 1: candidates are the paths of the newest row, in sorted order for a stable result.
	lowers := make([]string, 0, len(rows[0].Paths))
	for lower := range rows[0].Paths {
		lowers = append(lowers, lower)
	}
	sort.Strings(lowers)

	var out []LockedPath
	for _, lower := range lowers {
		days := lockedConsecutive(rows, lower)
		// Step 2: rule (a) is P in each of the newest LockedEscalationRuns rows; rule (b) is "never
		// copied at all" since baseline_since.
		if days < LockedEscalationRuns && !lockedBaselineHolds(rows, lower, baselineSince) {
			continue
		}
		// Step 3: N is the number of consecutive newest rows containing P.
		out = append(out, LockedPath{Path: rows[0].Paths[lower], Days: days})
	}
	return out
}

// lockedConsecutive counts the consecutive rows from the newest one that list lower.
func lockedConsecutive(rows []LockedRow, lower string) int {
	n := 0
	for _, r := range rows {
		if _, ok := r.Paths[lower]; !ok {
			break
		}
		n++
	}
	return n
}

// lockedBaselineHolds is rule (b): at least lockedMinBaselineRows rows started at or after the
// baseline, and lower is listed in every one of them.
func lockedBaselineHolds(rows []LockedRow, lower string, baselineSince *time.Time) bool {
	if baselineSince == nil {
		return false
	}
	since := 0
	for _, r := range rows {
		if r.StartedAt.Before(*baselineSince) {
			continue
		}
		since++
		if _, ok := r.Paths[lower]; !ok {
			return false
		}
	}
	return since >= lockedMinBaselineRows
}

// lockedHash12 is the key part of an AAM-LCK-01 incident for path P (14 s6.8 step 4): the first 12 hex
// digits of sha1(lower(P)).
func lockedHash12(path string) string {
	sum := sha1.Sum([]byte(strings.ToLower(path)))
	return hex.EncodeToString(sum[:])[:12]
}

// lockedFileCopied is the closing rule of 14 s6.8: an open locked incident for path closes with
// file_copied when a good backup row does not list the path. rowPaths is that row's locked set keyed
// by lower-case path.
func lockedFileCopied(path string, rowPaths map[string]string) bool {
	_, still := rowPaths[strings.ToLower(path)]
	return !still
}
