package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/target"
)

// K2 (2.1 B7) through the real runner: a scheduled run's deadline is cut at the configured window's end
// (window.end), not at a fixed 06:00, and a run that starts after that end is MISSED/budget.
func TestK2_RunnerDeadlineFollowsConfiguredWindow(t *testing.T) {
	ist := buildinfo.IST()
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, ist) }
	cases := []struct {
		name       string
		start, end string
		scheduled  time.Time
		budget     time.Duration
		runAt      time.Time
		want       time.Time // zero: MISSED/budget
	}{
		{"window 22:00-05:00: a late start is cut at 05:00", "22:00", "05:00", at(3, 22, 0), 8 * time.Hour, at(4, 4, 0), at(4, 5, 0)},
		{"window 22:00-05:00: a start at 05:30 is past the stop", "22:00", "05:00", at(3, 22, 0), 8 * time.Hour, at(4, 5, 30), time.Time{}},
		{"window 23:00-04:00: cut at 04:00", "23:00", "04:00", at(3, 23, 0), 7 * time.Hour, at(4, 3, 0), at(4, 4, 0)},
		{"default window: the same late start runs to 06:00", "23:00", "06:00", at(3, 22, 0), 8 * time.Hour, at(4, 5, 30), at(4, 6, 0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, targets: []target.Target{nasTarget()}})
			g.cfg.NightWindow.Start, g.cfg.NightWindow.End = c.start, c.end
			rows := g.occurrenceWith("nas", "scheduled", c.scheduled, c.scheduled.Add(c.budget))
			g.env.Clock.Set(c.runAt)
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
