package guard_test

import (
	"testing"

	"aam/internal/core/guard"
)

// P78, P115, P116, P191, P192: the year-folder rules of Decide, after the walk.
func TestDecideYearFolder(t *testing.T) {
	measured := func(w guard.Walk) guard.Measurement {
		return guard.Measurement{Target: passTarget(), DestFiles: i64(10), Walk: &w}
	}
	missing := guard.Walk{Missing: true}
	present := guard.Walk{FirstFile: "a.txt"}
	rootGone := guard.Walk{Missing: true, ParentMissing: true}
	for _, tc := range []struct {
		name     string
		walk     guard.Walk
		order    int
		mode     string
		backedUp bool
		several  bool
		mayCreat bool
		need     string
		outcome  string
		code     string
	}{
		{"backed-up current year missing: stop (P78)", missing, 0, "fy", true, false, true, "", "fail", "AAM-FY-05"},
		{"backed-up next year missing: stop, never recreated (P78)", missing, 2, "fy", true, false, true, "", "fail", "AAM-FY-05"},
		{"backed-up previous year missing: stop (SIMULATION row 62)", missing, 1, "fy", true, false, false, "", "fail", "AAM-FY-05"},
		{"never backed-up next year missing: created again, no stop (P116)", missing, 2, "fy", false, false, true, "create_folder", "", ""},
		{"never backed-up previous year missing: source not found", missing, 1, "fy", false, false, true, "", "fail", "AAM-SRC-01"},
		{"source root missing stays AAM-SRC-01", rootGone, 0, "fy", true, false, true, "", "fail", "AAM-SRC-01"},
		{"two folders for one year: stop (P192)", present, 0, "fy", false, true, true, "", "fail", "AAM-FY-06"},
		{"two folders for a backed-up year: stop (P192)", present, 1, "fy", true, true, false, "", "fail", "AAM-FY-06"},
		{"backed-up year present: proceeds", present, 0, "fy", true, false, true, "", "proceed", ""},
		{"whole drive ignores the year rules", missing, 0, "whole_drive", true, true, true, "", "fail", "AAM-SRC-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := guard.Inputs{Target: "cloud", Mode: tc.mode, PassOrder: tc.order, FY: "FY26-27", MayCreate: tc.mayCreat,
				BackedUp: tc.backedUp, SeveralFolders: tc.several}
			res := guard.Decide(measured(tc.walk), in)
			if res.Need != tc.need || res.Outcome != tc.outcome || res.Code != tc.code {
				t.Fatalf("Decide = need %q outcome %q code %q, want %q %q %q", res.Need, res.Outcome, res.Code, tc.need, tc.outcome, tc.code)
			}
		})
	}
}
