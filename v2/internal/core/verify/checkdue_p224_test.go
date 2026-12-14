package verify

import (
	"testing"
	"time"
)

// P224, P226: a check night that left no record keeps the check owed until a run does it, but only when the
// destination and year already had a backup row on or before that night. The cases in checkdue_test.go leave
// FirstRow zero, so they keep their answers (no catch-up). 2026-12-05 is a Saturday, 12-06 a Sunday.
func TestFullCheckDueMissedNightCatchUp(t *testing.T) {
	done := func(at time.Time, result string) FullCheckRecord {
		return FullCheckRecord{ScheduledFor: at, Ran: true, Result: result}
	}
	incomplete := func(at time.Time) FullCheckRecord {
		return FullCheckRecord{ScheduledFor: at, Ran: true, Result: FullIncomplete}
	}
	old := dec(1, 22) // a row from the week before the check night
	cases := []struct {
		name   string
		target string
		at     time.Time
		hist   []FullCheckRecord
		first  time.Time
		want   bool
		reason string
	}{
		{"nas monday after an off weekend", "nas", dec(7, 22), nil, old, true, DueMissedNight},
		{"cloud monday after an off weekend", "cloud", dec(7, 23), nil, old, true, DueMissedNight},
		{"nas sunday, saturday left no record", "nas", dec(6, 22), nil, old, true, DueMissedNight},
		{"nas friday, a week without a check", "nas", dec(11, 22), nil, old, true, DueMissedNight},
		{"first backup ever has nothing to catch up", "nas", dec(7, 22), nil, dec(7, 22), false, DueNone},
		{"first row after the check night has nothing to catch up", "nas", dec(8, 22), nil, dec(7, 22), false, DueNone},
		{"first row on the check night itself counts", "nas", dec(7, 22), nil, dec(5, 22), true, DueMissedNight},
		{"unknown history (zero first row) never catches up", "nas", dec(7, 22), nil, time.Time{}, false, DueNone},
		{"catch-up done on monday, tuesday not owed", "nas", dec(8, 22), []FullCheckRecord{done(dec(7, 22), FullVerified)}, old, false, DueNone},
		{"catch-up incomplete on monday, tuesday retries", "nas", dec(8, 22), []FullCheckRecord{incomplete(dec(7, 22))}, old, true, DueRetryIncomplete},
		{"monday ended before the check step, tuesday owed again", "nas", dec(8, 22), nil, old, true, DueMissedNight},
		{"catch-up does not cancel the next regular night", "nas", dec(12, 22), []FullCheckRecord{done(dec(7, 22), FullVerified)}, old, true, DueCheckNight},
		{"unknown target never", "other", dec(7, 22), nil, old, false, DueNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reason := FullCheckDue(FullCheckDueInput{Target: c.target, ScheduledFor: c.at, History: c.hist, FirstRow: c.first})
			if got != c.want || reason != c.reason {
				t.Fatalf("FullCheckDue = %v %q, want %v %q", got, reason, c.want, c.reason)
			}
		})
	}
}
