package verify_test

import (
	"testing"
	"time"

	"aam/internal/core/verify"
)

// Review R1-5 and R1-13: the quick check passes only when every copied file was compared (or is gone from the
// source since the copy), at least one file was compared, and the diff file was read; a "changed during the run"
// excuse needs a source time between the sync start and the check.
func TestDecideDailyReview1(t *testing.T) {
	start := time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC)
	now := start.Add(time.Hour)
	eq := func(p ...string) []verify.Entry {
		var out []verify.Entry
		for _, x := range p {
			out = append(out, verify.Entry{Sym: '=', Path: x})
		}
		return out
	}
	cases := []struct {
		name   string
		in     verify.DailyInput
		pass   bool
		reason string
	}{
		{"exit 0, 0 of 2 compared", verify.DailyInput{Exit: 0, DiffParsed: true, Listed: []string{"a.txt", "b.txt"}}, false, "could_not_check"},
		{"exit 0, 1 of 2 compared", verify.DailyInput{Exit: 0, DiffParsed: true, Listed: []string{"a.txt", "b.txt"}, Entries: eq("a.txt")}, false, "could_not_check"},
		{"exit 0, diff unreadable", verify.DailyInput{Exit: 0, DiffParsed: false, Listed: []string{"a.txt"}}, false, "could_not_check"},
		{"exit 0, all compared", verify.DailyInput{Exit: 0, DiffParsed: true, Listed: []string{"a.txt", `Sub\B.txt`}, Entries: eq("a.txt", "sub/b.txt")}, true, ""},
		{"exit 0, one vanished since the copy", verify.DailyInput{Exit: 0, DiffParsed: true, Listed: []string{"a.txt", "b.txt"}, Entries: eq("a.txt"),
			Vanished: map[string]bool{"b.txt": true}}, true, ""},
		{"exit 0, every file vanished: nothing compared", verify.DailyInput{Exit: 0, DiffParsed: true, Listed: []string{"a.txt"},
			Vanished: map[string]bool{"a.txt": true}}, false, "could_not_check"},
		{"exit 1, uncovered listed file", verify.DailyInput{Exit: 1, DiffParsed: true, SyncStartedAt: start, Now: now, Listed: []string{"a.txt", "b.txt"},
			Entries:     []verify.Entry{{Sym: '*', Path: "a.txt"}},
			SourceTimes: map[string]verify.TimeInfo{"a.txt": {T: start.Add(time.Minute), Known: true}}}, false, "could_not_check"},
		{"exit 1, changed during the run", verify.DailyInput{Exit: 1, DiffParsed: true, SyncStartedAt: start, Now: now, Listed: []string{"a.txt", "b.txt"},
			Entries:     []verify.Entry{{Sym: '*', Path: "a.txt"}, {Sym: '=', Path: "b.txt"}},
			SourceTimes: map[string]verify.TimeInfo{"a.txt": {T: start.Add(time.Minute), Known: true}}}, true, ""},
		// R1-13: a source time a year ahead (a PC with a wrong clock) is not "changed during the run".
		{"exit 1, future source time", verify.DailyInput{Exit: 1, DiffParsed: true, SyncStartedAt: start, Now: now, Listed: []string{"a.txt"},
			Entries:     []verify.Entry{{Sym: '*', Path: "a.txt"}},
			SourceTimes: map[string]verify.TimeInfo{"a.txt": {T: start.AddDate(1, 0, 0), Known: true}}}, false, "differences"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := verify.DecideDaily(c.in)
			if v.Pass != c.pass || v.Reason != c.reason {
				t.Fatalf("got %+v, want pass=%v reason=%q", v, c.pass, c.reason)
			}
		})
	}
}
