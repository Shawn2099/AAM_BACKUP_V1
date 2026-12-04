package watchdog

import (
	"strings"
	"testing"
	"time"

	"aam/internal/core/status"
)

// P225, P226 c: the morning check decides about missed nights from the due times and the rows, not from which
// of the tick and the watchdog ran first after a 09:00 boot.
func TestP225_OffNightsAndVerdict(t *testing.T) {
	daily := "daily 23:00"
	night := func(d int) time.Time { return ist(2026, 12, d, 23, 0) } // night of d December
	installed := ist(2026, 11, 20, 10, 0)
	goodRow := func(d int) RunRow {
		return RunRow{FY: "FY26-27", Status: good(), StartedAt: night(d).Add(5 * time.Minute), ScheduledFor: night(d), EnqueuedAt: night(d)}
	}
	// What the tick writes at the 09:00 boot: the night's occurrence ends MISSED budget, queued after the stop.
	lateBudget := func(d int, boot time.Time) RunRow {
		return RunRow{FY: "FY26-27", Status: string(status.Missed), Reason: "budget", ScheduledFor: night(d), EnqueuedAt: boot}
	}
	// A night that ran out of time: queued at its due time, so it is a night that was attempted (P201).
	inTimeBudget := func(d int) RunRow {
		return RunRow{FY: "FY26-27", Status: string(status.Missed), Reason: "budget", ScheduledFor: night(d), EnqueuedAt: night(d)}
	}
	gap := func(d, n int) RunRow {
		return RunRow{Status: string(status.Missed), Reason: "gap", ScheduledFor: night(d), EnqueuedAt: night(d + n)}
	}
	boot := func(d int) time.Time { return ist(2026, 12, d, 9, 3) }

	cases := []struct {
		name     string
		now      time.Time
		rows     []RunRow
		prevPass time.Time
		floor    time.Time
		alive    bool
		missed   bool
		nights   []int // the nights listed (December days); nil: none
	}{
		{name: "one night off, no rows: no mail", now: ist(2026, 12, 3, 9, 5), rows: []RunRow{goodRow(1)}, prevPass: ist(2026, 12, 2, 16, 55)},
		{name: "one night off, tick already wrote its late budget row: same answer", now: ist(2026, 12, 3, 9, 5),
			rows: []RunRow{goodRow(1), lateBudget(2, boot(3))}, prevPass: ist(2026, 12, 2, 16, 55)},
		{name: "one night, server was on (a pass after the due time): mailed as before", now: ist(2026, 12, 3, 9, 5),
			rows: []RunRow{goodRow(1)}, prevPass: ist(2026, 12, 2, 23, 30), missed: true},
		{name: "one night, no previous pass known: mailed as before", now: ist(2026, 12, 3, 9, 5), rows: []RunRow{goodRow(1)}, missed: true},
		{name: "two nights off, no rows: one mail", now: ist(2026, 12, 4, 9, 5), rows: []RunRow{goodRow(1)},
			prevPass: ist(2026, 12, 2, 16, 55), missed: true, nights: []int{2, 3}},
		{name: "two nights off, tick wrote the last night's late budget row: same mail", now: ist(2026, 12, 4, 9, 5),
			rows: []RunRow{goodRow(1), lateBudget(3, boot(4))}, prevPass: ist(2026, 12, 2, 16, 55), missed: true, nights: []int{2, 3}},
		{name: "weekend Friday to Monday, with the gap row and the late budget row", now: ist(2026, 12, 7, 9, 5),
			rows: []RunRow{goodRow(3), gap(4, 1), lateBudget(6, boot(7))}, prevPass: ist(2026, 12, 4, 16, 55), missed: true, nights: []int{4, 5, 6}},
		{name: "weekend, no rows at all", now: ist(2026, 12, 7, 9, 5), rows: []RunRow{goodRow(3)}, prevPass: ist(2026, 12, 4, 16, 55),
			missed: true, nights: []int{4, 5, 6}},
		{name: "a missed night followed by a good night: nothing", now: ist(2026, 12, 4, 7, 5),
			rows: []RunRow{goodRow(1), goodRow(3)}, prevPass: ist(2026, 12, 3, 23, 30)},
		{name: "good last night after a long off period: nothing", now: ist(2026, 12, 8, 7, 5),
			rows: []RunRow{goodRow(1), goodRow(7)}, prevPass: ist(2026, 12, 7, 23, 30)},
		{name: "cloud night that ran out of time behind the NAS (queued in time): attempted, P201 holds", now: ist(2026, 12, 4, 7, 5),
			rows: []RunRow{goodRow(1), inTimeBudget(3)}, prevPass: ist(2026, 12, 3, 23, 30)},
		{name: "two nights that ran out of time are not off nights", now: ist(2026, 12, 4, 7, 5),
			rows: []RunRow{inTimeBudget(2), inTimeBudget(3)}, prevPass: ist(2026, 12, 3, 23, 30)},
		{name: "a started FAILED night is an attempt: today's verdict", now: ist(2026, 12, 4, 7, 5),
			rows: []RunRow{goodRow(1), {FY: "FY26-27", Status: string(status.Failed), StartedAt: night(3).Add(5 * time.Minute), ScheduledFor: night(3), EnqueuedAt: night(3)}},
			prevPass: ist(2026, 12, 3, 23, 30), missed: true},
		{name: "an older off night behind an attempted one is not listed", now: ist(2026, 12, 4, 7, 5),
			rows: []RunRow{goodRow(3)}, prevPass: ist(2026, 12, 3, 23, 30)},
		{name: "the walk stops at the floor (installed or schedule changed)", now: ist(2026, 12, 7, 9, 5), rows: nil,
			prevPass: ist(2026, 12, 4, 16, 55), floor: night(5).Add(-time.Hour), missed: true, nights: []int{5, 6}},
		{name: "floor leaves one night: no mail when the server was off", now: ist(2026, 12, 7, 9, 5), rows: nil,
			prevPass: ist(2026, 12, 4, 16, 55), floor: night(6).Add(-time.Hour)},
		{name: "running with a fresh heartbeat is an attempt", now: ist(2026, 12, 4, 9, 5),
			rows: []RunRow{{FY: "FY26-27", Status: string(status.Running), StartedAt: night(3).Add(time.Minute), ScheduledFor: night(3), EnqueuedAt: night(3)}},
			prevPass: ist(2026, 12, 3, 23, 30), alive: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := DestInput{Name: "nas", Schedule: daily, Rows: c.rows, Floor: c.floor, PrevPass: c.prevPass}
			r := EvaluateDest(in, c.now, installed, c.alive)
			if r.Missed != c.missed {
				t.Fatalf("missed = %v (%s), want %v", r.Missed, r.Why, c.missed)
			}
			var got []int
			for _, n := range r.OffNights {
				got = append(got, n.Day())
			}
			if len(got) != len(c.nights) {
				t.Fatalf("nights = %v, want %v (%s)", got, c.nights, r.Why)
			}
			for i := range got {
				if got[i] != c.nights[i] {
					t.Fatalf("nights = %v, want %v", got, c.nights)
				}
			}
		})
	}
}

// The walk looks back at most OffNightsWalk nights.
func TestP225_WalkIsBounded(t *testing.T) {
	now := ist(2026, 12, 20, 9, 5)
	off := OffNights(DestInput{Name: "nas", Schedule: "daily 23:00"}, now, ist(2026, 1, 1, 0, 0), false)
	if len(off) != OffNightsWalk {
		t.Fatalf("off nights = %d, want %d", len(off), OffNightsWalk)
	}
	if off[len(off)-1] != ist(2026, 12, 19, 23, 0) {
		t.Fatalf("newest night = %v", off[len(off)-1])
	}
}

// The nights go inside the existing last_good phrase; no new template variable.
func TestP225_MissedVarsListsNights(t *testing.T) {
	due := ist(2026, 12, 6, 23, 0)
	nights := []time.Time{ist(2026, 12, 4, 23, 0), ist(2026, 12, 5, 23, 0), due}
	v := MissedVars([]DestResult{{Name: "nas", Due: due, Missed: true, OffNights: nights}})
	for _, want := range []string{"Fri 4 Dec", "Sat 5 Dec", "Sun 6 Dec", "nights not run"} {
		if !strings.Contains(v["last_good"], want) {
			t.Fatalf("last_good = %q, missing %q", v["last_good"], want)
		}
	}
	if len(v) != 2 {
		t.Fatalf("vars = %v, want only target and last_good", v)
	}
}
