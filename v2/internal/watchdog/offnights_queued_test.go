package watchdog

import (
	"testing"
	"time"

	"aam/internal/core/status"
)

// PR #112: a night's scheduled row that is still QUEUED when the morning check runs is judged by the same rule as
// the MISSED budget row it becomes once the runner picks it up (P225): queued after the night's stop, it is a night
// not run; queued in time, it is an attempt (it waits behind another job, or runs out of time: P201). The real
// service does not wake the runner when it queues, so the morning check can land between the tick's QUEUED row and
// the runner's MISSED budget row; the answer must not depend on which of the two it sees.
func TestOffNightsQueuedRowFollowsBudgetRule(t *testing.T) {
	night := func(d int) time.Time { return ist(2026, 12, d, 23, 0) } // night of d December
	installed := ist(2026, 11, 20, 10, 0)
	goodRow := func(d int) RunRow {
		return RunRow{FY: "FY26-27", Status: good(), StartedAt: night(d).Add(5 * time.Minute), ScheduledFor: night(d), EnqueuedAt: night(d)}
	}
	// row is the night's not-started scheduled row in the given status, queued at enq, with deadline dl.
	row := func(st status.Status, d int, enq time.Time, dl *time.Time) RunRow {
		r := RunRow{FY: "FY26-27", Status: string(st), ScheduledFor: night(d), EnqueuedAt: enq, DeadlineAt: dl}
		if st == status.Missed {
			r.Reason = "budget"
		}
		return r
	}
	at := func(t time.Time) *time.Time { return &t }
	boot := ist(2026, 12, 7, 9, 3) // Monday 09:03: the server was off since Friday evening

	cases := []struct {
		name   string
		now    time.Time
		rows   func(st status.Status) []RunRow // the night's row in the form under test
		alive  bool
		nights []int // the nights listed (December days); nil: none
	}{
		{name: "weekend off, last night's row queued at the 09:03 boot: three nights not run", now: ist(2026, 12, 7, 9, 5), alive: true,
			rows: func(st status.Status) []RunRow {
				return []RunRow{goodRow(3), row(st, 6, boot, at(night(6).Add(7*time.Hour)))}
			},
			nights: []int{4, 5, 6}},
		{name: "two nights off, row queued at boot, deadline not yet over: still nights not run", now: ist(2026, 12, 4, 9, 5), alive: true,
			rows: func(st status.Status) []RunRow {
				return []RunRow{goodRow(1), row(st, 3, ist(2026, 12, 4, 9, 3), at(ist(2026, 12, 4, 12, 0)))}
			},
			nights: []int{2, 3}},
		{name: "queued in time, waiting behind a heavy job past its deadline: attempted (P201)", now: ist(2026, 12, 4, 7, 5), alive: true,
			rows: func(st status.Status) []RunRow {
				return []RunRow{row(st, 2, night(2), at(ist(2026, 12, 3, 6, 0))), row(st, 3, night(3), at(ist(2026, 12, 4, 6, 0)))}
			}},
		{name: "queued in time, still inside its window: attempted", now: ist(2026, 12, 4, 3, 0), alive: true,
			rows: func(st status.Status) []RunRow {
				return []RunRow{goodRow(2), row(st, 3, night(3), at(ist(2026, 12, 4, 6, 0)))}
			}},
		{name: "queued just before the stop: attempted", now: ist(2026, 12, 4, 7, 5), alive: true,
			rows: func(st status.Status) []RunRow {
				return []RunRow{row(st, 2, night(2), nil), row(st, 3, ist(2026, 12, 4, 5, 59), nil)}
			}},
		{name: "enqueue time unknown (an old row): attempted, as before", now: ist(2026, 12, 4, 9, 5), alive: true,
			rows: func(st status.Status) []RunRow {
				return []RunRow{goodRow(1), row(st, 2, time.Time{}, nil), row(st, 3, time.Time{}, nil)}
			}},
	}
	for _, c := range cases {
		for _, st := range []status.Status{status.Queued, status.Missed} {
			t.Run(c.name+"/"+string(st), func(t *testing.T) {
				in := DestInput{Name: "nas", Schedule: "daily 23:00", Rows: c.rows(st), DeadlineGrace: 30 * time.Minute}
				off := OffNights(in, c.now, installed, c.alive)
				var got []int
				for _, n := range off {
					got = append(got, n.Day())
				}
				if len(got) != len(c.nights) {
					t.Fatalf("nights = %v, want %v", got, c.nights)
				}
				for i := range got {
					if got[i] != c.nights[i] {
						t.Fatalf("nights = %v, want %v", got, c.nights)
					}
				}
				if len(c.nights) >= OffNightsMail {
					in.PrevPass = ist(2026, 12, 1, 16, 55)
					if r := EvaluateDest(in, c.now, installed, c.alive); !r.Missed || len(r.OffNights) != len(c.nights) {
						t.Fatalf("verdict: missed = %v, nights = %v (%s); want the %d nights mailed", r.Missed, r.OffNights, r.Why, len(c.nights))
					}
				}
			})
		}
	}
}

// One night with its row queued at the 09:03 boot: the morning verdict is the same for the QUEUED row and for the
// MISSED budget row it becomes when the server was off at the due time (no mail, P226 c). Not covered: a watchdog
// pass after the due time (PrevPass later than the night) sends the single night to the per-year check, where a
// MISSED budget row is progress whenever it was queued (EvaluateDest) but a QUEUED row only while in budget; that
// difference predates #112 and is left for a decision.
func TestOffNightsQueuedOneNightVerdictParity(t *testing.T) {
	night := func(d int) time.Time { return ist(2026, 12, d, 23, 0) }
	installed := ist(2026, 11, 20, 10, 0)
	now, boot := ist(2026, 12, 3, 9, 5), ist(2026, 12, 3, 9, 3)
	for _, prev := range []time.Time{ist(2026, 12, 2, 16, 55)} {
		var verdicts []DestResult
		for _, st := range []status.Status{status.Queued, status.Missed} {
			r := RunRow{FY: "FY26-27", Status: string(st), ScheduledFor: night(2), EnqueuedAt: boot}
			dl := night(2).Add(7 * time.Hour)
			r.DeadlineAt = &dl
			if st == status.Missed {
				r.Reason = "budget"
			}
			rows := []RunRow{{FY: "FY26-27", Status: good(), StartedAt: night(1).Add(5 * time.Minute), ScheduledFor: night(1), EnqueuedAt: night(1)}, r}
			in := DestInput{Name: "nas", Schedule: "daily 23:00", Rows: rows, PrevPass: prev, DeadlineGrace: 30 * time.Minute}
			verdicts = append(verdicts, EvaluateDest(in, now, installed, true))
		}
		q, m := verdicts[0], verdicts[1]
		if q.Missed != m.Missed || len(q.OffNights) != len(m.OffNights) {
			t.Errorf("prev pass %v: QUEUED verdict missed=%v (%s), MISSED budget verdict missed=%v (%s)", prev, q.Missed, q.Why, m.Missed, m.Why)
		}
	}
}

// A QUEUED row on a service that is not alive is not an attempt, whenever it was queued (unchanged).
func TestOffNightsQueuedDeadServiceUnchanged(t *testing.T) {
	night := func(d int) time.Time { return ist(2026, 12, d, 23, 0) }
	rows := []RunRow{
		{FY: "FY26-27", Status: good(), StartedAt: night(1).Add(5 * time.Minute), ScheduledFor: night(1), EnqueuedAt: night(1)},
		{FY: "FY26-27", Status: string(status.Queued), ScheduledFor: night(2), EnqueuedAt: night(2)},
		{FY: "FY26-27", Status: string(status.Queued), ScheduledFor: night(3), EnqueuedAt: night(3)},
	}
	off := OffNights(DestInput{Name: "nas", Schedule: "daily 23:00", Rows: rows}, ist(2026, 12, 4, 7, 5), ist(2026, 11, 20, 10, 0), false)
	if len(off) != 2 {
		t.Fatalf("off nights = %v, want 2", off)
	}
}
