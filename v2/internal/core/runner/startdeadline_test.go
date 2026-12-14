package runner_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
)

// occurrenceWith queues an occurrence with its own scheduled time, trigger and deadline.
func (g *pipeRig) occurrenceWith(targetName, trigger string, scheduled, deadline time.Time) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	var passes []runner.PassSpec
	if g.cfg.Source.Mode == "fy" {
		for i, y := range strings.Fields(strings.Join(yearsOf(g.src), " ")) {
			passes = append(passes, runner.PassSpec{FY: y, Order: i + 1})
		}
	} else {
		passes = []runner.PassSpec{{FY: "", Order: 0}}
	}
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: scheduled,
			Trigger: trigger, Passes: passes, DeadlineAt: &deadline, EnqueuedAt: scheduled})
		return err
	}); err != nil {
		g.t.Fatalf("WriteOccurrence: %v", err)
	}
	var rows []store.Run
	for _, id := range res.RowIDs {
		rows = append(rows, g.row(id))
	}
	return rows
}

// P215 through the real path (the runner): the budget given when the row was queued is counted from the run's
// actual start, never past the 06:00 stop that follows its scheduled time; a manual run counts the stop from
// its own start; a run that starts after the stop is MISSED/budget.
func TestStartDeadlineCountsFromActualStart(t *testing.T) {
	ist := buildinfo.IST()
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, ist) }
	cases := []struct {
		name      string
		trigger   string
		scheduled time.Time
		budget    time.Duration
		start     time.Time
		want      time.Time // zero: MISSED/budget
	}{
		{"cloud starts late after a long NAS run: budget from its start", "scheduled", at(3, 23, 0), 3 * time.Hour, at(4, 1, 0), at(4, 4, 0)},
		{"late start is cut at the 06:00 stop", "scheduled", at(3, 23, 0), 7 * time.Hour, at(4, 5, 0), at(4, 6, 0)},
		{"start after the stop (catch-up of last night) is missed", "scheduled", at(3, 23, 0), 7 * time.Hour, at(4, 6, 30), time.Time{}},
		{"scheduled NAS after a manual run held the worker to 03:00 still runs (R2-9)", "scheduled", at(3, 23, 0), 8 * time.Hour, at(4, 3, 0), at(4, 6, 0)},
		{"manual run before 23:00 counts from its start", "manual", at(3, 20, 0), 8 * time.Hour, at(3, 21, 0), at(4, 5, 0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nas := nasTarget()
			g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, targets: []target.Target{nas}})
			rows := g.occurrenceWith("nas", c.trigger, c.scheduled, c.scheduled.Add(c.budget))
			g.env.Clock.Set(c.start)
			g.run(context.Background(), rows[0])
			got := g.row(rows[0].ID)
			if c.want.IsZero() {
				g.wantStatus(rows[0].ID, "MISSED", "budget", "*")
				return
			}
			if got.DeadlineAt == nil || !got.DeadlineAt.Equal(c.want) {
				t.Fatalf("deadline_at = %v, want %v", got.DeadlineAt, c.want)
			}
			if got.Status == "MISSED" {
				t.Fatalf("run was MISSED: %s", got.DetailJSON)
			}
		})
	}
}
