package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
)

// #41 (CORE-1), through the real backup run: before the clock gate nothing is stored and no row is ended. A wrong
// clock at the start of a run (a dead CMOS battery, or a clock a year ahead) pauses it; once the clock is right the
// run goes on with the night's time left, and no row ends MISSED/budget.
func TestC1WrongClockAtStartKeepsTheNight(t *testing.T) {
	cases := []struct {
		name  string
		clock time.Time // the server's wrong clock at the first pick
	}{
		{"clock_at_2020", time.Date(2020, time.January, 1, 0, 5, 0, 0, buildinfo.IST())},
		{"clock_a_year_ahead", bdT0.AddDate(1, 0, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chk := fcChecker(t, bdT0) // internet time: the real time, bdT0
			g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, targets: []target.Target{nasTarget()}, clock: chk})
			deadline := bdT0.Add(7 * time.Hour)
			rows := g.occurrence("nas", &deadline)

			g.env.Clock.Set(tc.clock)
			g.run(context.Background(), rows[0])
			got := g.row(rows[0].ID)
			if got.Status != "QUEUED" || got.NotBefore == nil {
				t.Fatalf("on the wrong clock: row = %s/%s, want QUEUED and paused", got.Status, deref(got.StatusReason))
			}
			if got.DeadlineAt == nil || !got.DeadlineAt.Equal(deadline) {
				t.Fatalf("deadline stored on the wrong clock: %v, want the queued %v", got.DeadlineAt, deadline)
			}

			// The clock is corrected: the next pick passes the gate and runs.
			now := bdT0.Add(10 * time.Minute)
			g.env.Clock.Set(now)
			*chk = *fcChecker(t, now)
			g.run(context.Background(), g.row(rows[0].ID))
			g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
			if tc.clock.Before(bdT0) {
				// The trace records are read in time order; a clock that went back from a year ahead reorders them.
				checkTrace(t, g.traceRecs())
			}
		})
	}
}

// #66 (CORE-8, P255 (2)): a manual Run now is not cut at the 06:00 stop; its deadline is the press plus its budget.
// A scheduled row keeps the stop.
func TestC1ManualRunNotCutAtStop(t *testing.T) {
	ist := buildinfo.IST()
	cases := []struct {
		name    string
		trigger string
		at      time.Time
		budget  time.Duration
		want    time.Time
	}{
		{"manual_05:30_4h", "manual", time.Date(2026, 12, 7, 5, 30, 0, 0, ist), 4 * time.Hour, time.Date(2026, 12, 7, 9, 30, 0, 0, ist)},
		{"manual_12:00_4h", "manual", time.Date(2026, 12, 7, 12, 0, 0, 0, ist), 4 * time.Hour, time.Date(2026, 12, 7, 16, 0, 0, 0, ist)},
		{"manual_23:30_8h", "manual", time.Date(2026, 12, 7, 23, 30, 0, 0, ist), 8 * time.Hour, time.Date(2026, 12, 8, 7, 30, 0, 0, ist)},
		{"scheduled_05:30_4h", "scheduled", time.Date(2026, 12, 7, 5, 30, 0, 0, ist), 4 * time.Hour, time.Date(2026, 12, 7, 6, 0, 0, 0, ist)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, targets: []target.Target{nasTarget()}})
			g.env.Clock.Set(tc.at)
			dl := tc.at.Add(tc.budget)
			ctx := context.Background()
			var res runner.OccurrenceResult
			if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
				var err error
				res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: "nas", ScheduledFor: tc.at,
					Trigger: tc.trigger, Passes: []runner.PassSpec{{FY: "FY26-27", Order: 0}}, DeadlineAt: &dl, EnqueuedAt: tc.at})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			g.run(ctx, g.row(res.RowIDs[0]))
			got := g.row(res.RowIDs[0])
			if got.DeadlineAt == nil || !got.DeadlineAt.Equal(tc.want) {
				t.Fatalf("deadline = %v, want %v", got.DeadlineAt, tc.want)
			}
			g.wantStatus(res.RowIDs[0], "SUCCESS", "*", "")
		})
	}
}
