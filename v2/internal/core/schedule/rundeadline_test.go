package schedule_test

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/schedule"
)

// P215: the budget counts from the actual start and never passes the 06:00 stop that follows the reference time.
func TestRunDeadline(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, buildinfo.IST()) }
	w := schedule.DefaultWindow()
	cases := []struct {
		name       string
		ref, start time.Time
		budget     time.Duration
		want       time.Time
	}{
		{"on time, 7h cloud", at(3, 23, 0), at(3, 23, 0), 7 * time.Hour, at(4, 6, 0)},
		{"NAS 8h is cut at the stop", at(3, 23, 0), at(3, 23, 0), 8 * time.Hour, at(4, 6, 0)},
		{"short budget counts from a late start", at(3, 23, 0), at(4, 2, 0), 3 * time.Hour, at(4, 5, 0)},
		{"late cloud start after a long NAS run is cut at the stop", at(3, 23, 0), at(4, 4, 30), 7 * time.Hour, at(4, 6, 0)},
		{"start after the stop leaves no time (catch-up of last night)", at(3, 23, 0), at(4, 10, 0), 7 * time.Hour, at(4, 6, 0)},
		{"manual run by day counts from its start", at(4, 10, 0), at(4, 10, 0), 7 * time.Hour, at(4, 17, 0)},
		{"manual run before 23:00 ends at the stop", at(3, 22, 30), at(3, 22, 30), 8 * time.Hour, at(4, 6, 0)},
		{"after midnight, same night", at(4, 1, 0), at(4, 1, 0), 7 * time.Hour, at(4, 6, 0)},
	}
	for _, c := range cases {
		if got := schedule.RunDeadline(w, c.ref, c.start, c.budget); !got.Equal(c.want) {
			t.Errorf("%s: got %s, want %s", c.name, got.Format("02 15:04"), c.want.Format("02 15:04"))
		}
	}
}
