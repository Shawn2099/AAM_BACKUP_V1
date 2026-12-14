package maint

// Year folder creation under every clock verdict (P56, P68, ARCHITECTURE s10, sim rows 51, 64, 76):
// the next year's folder is created even offline or with an unconfirmed clock, and is not created only
// when the clock is plainly wrong (SKEWED, or an offline clock far ahead of the newest run start).

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestYearFolders_CreationByClockVerdict(t *testing.T) {
	jan2 := mtAt(2027, 1, 2, 6, 0)
	both := []string{"FY26-27", "FY27-28"}
	cases := []struct {
		name  string
		clock mtClock
		// lastRun is when the newest backup run started; zero means no history.
		lastRun time.Time
		want    []string
		fault   string
	}{
		{"online_ok", mtClockOK, time.Time{}, both, ""},
		{"offline_no_history_unconfirmed", mtClockOffline, time.Time{}, both, ""},
		{"offline_with_recent_history", mtClockOffline, mtAt(2027, 1, 1, 23, 0), both, ""},
		{"online_skewed_plainly_wrong", mtClockSkewed, time.Time{}, nil, mtClk03},
		{"offline_far_ahead_of_history", mtClockOffline, mtAt(2026, 8, 1, 23, 0), nil, ""},
		// P188: the pause and its AAM-CLK-03 come from core/clockwatch. With no last good time stored
		// (this rig saves none), the newest run start is the clock floor (review 2026-12-04 s5, "smaller
		// gap", P231): a clock two months behind it pauses like one behind the last good time. Before
		// that fix this case ran with fault "" and only refused the year step.
		{"offline_behind_newest_run", mtClockOffline, mtAt(2027, 3, 1, 23, 0), nil, mtClk03},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mtNewRig(t, jan2, tc.clock)
			r.seedInstalled()
			if !tc.lastRun.IsZero() {
				r.goodRun(mtTarget, "FY26-27", tc.lastRun)
			}
			res := r.run(jan2)
			if res.Fault != tc.fault {
				t.Fatalf("fault %q, want %q (clock %+v)", res.Fault, tc.fault, res.Clock)
			}
			got := mtFolders(t, r.src)
			if tc.want == nil {
				if len(got) != 0 {
					t.Fatalf("folders %v created on a plainly wrong clock (%+v), want none", got, res.Clock)
				}
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("folders %v, want %v (clock %+v)", got, tc.want, res.Clock)
			}
		})
	}
}

// Sim row 64: a FILE named like next year's folder. Nothing is created over it, maintenance names the
// fault (AAM-FY-03), the file stays a file, and the rest of maintenance still ran (the deadline step).
func TestYearFolders_FileNamedLikeNextYearFolder(t *testing.T) {
	jan2 := mtAt(2027, 1, 2, 6, 0)
	r := mtNewRig(t, jan2, mtClockOK)
	r.seedInstalled()
	name := filepath.Join(r.src, "FY27-28")
	if err := os.WriteFile(name, []byte("a file, not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := r.run(jan2)
	if res.Status != "FAILED" || res.Fault != mtFY03 {
		t.Fatalf("status %q fault %q, want FAILED %s", res.Status, res.Fault, mtFY03)
	}
	fi, err := os.Stat(name)
	if err != nil || fi.IsDir() {
		t.Fatalf("FY27-28 is no longer a plain file (err %v)", err)
	}
	b, _ := os.ReadFile(name)
	if string(b) != "a file, not a folder" {
		t.Fatalf("file content changed: %q", b)
	}
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY26-27"}) {
		t.Fatalf("folders %v, want [FY26-27] (current year created, nothing over the file)", got)
	}
	if r.closedKey("system:-:-:" + mtFY03) {
		t.Fatalf("AAM-FY-03 closed although the folder could not be created")
	}
	steps := map[string]bool{}
	for _, s := range res.Steps {
		steps[s.Name] = s.OK
	}
	if ok, ran := steps[stepFYFolders]; !ran || ok {
		t.Fatalf("steps %v: want the folder step run and failed", res.Steps)
	}
	if _, ran := steps[stepFYDeadline]; !ran {
		t.Fatalf("steps %v: the deadline step must still run after the folder fault", res.Steps)
	}
}
