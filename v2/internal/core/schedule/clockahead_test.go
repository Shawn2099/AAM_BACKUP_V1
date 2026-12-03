package schedule

import (
	"testing"
	"time"
)

func TestFutureDated(t *testing.T) {
	now := istTime(2026, 11, 28, 22, 0, 0, 0)
	cases := []struct {
		name string
		t    time.Time
		want bool
	}{
		{"past", now.Add(-24 * time.Hour), false},
		{"now", now, false},
		{"within the clock check's skew limit", now.Add(10 * time.Minute), false},
		{"a fast clock synced back, same night", now.Add(59 * time.Minute), false},
		{"exactly at the tolerance", now.Add(FutureTolerance), false},
		{"just past the tolerance", now.Add(FutureTolerance + time.Second), true},
		{"a day ahead", now.Add(24 * time.Hour), true},
		{"two years ahead", now.AddDate(2, 0, 0), true},
	}
	for _, c := range cases {
		if got := FutureDated(c.t, now); got != c.want {
			t.Errorf("%s: FutureDated = %v, want %v", c.name, got, c.want)
		}
	}
	if FutureTolerance < 10*time.Minute {
		t.Fatalf("FutureTolerance %v is below the clock check's 10-minute skew limit", FutureTolerance)
	}
	if !FutureLimit(now).Equal(now.Add(FutureTolerance)) {
		t.Fatal("FutureLimit")
	}
}

func TestClockAheadFor(t *testing.T) {
	cases := map[string]ClockAheadAction{
		"QUEUED":           ClockAheadEnd,
		"RUNNING":          ClockAheadLeave,
		"MISSED":           ClockAheadMark,
		"SUCCESS":          ClockAheadMark,
		"FAILED":           ClockAheadMark,
		"ABANDONED":        ClockAheadMark,
		"CHECK_FAILED":     ClockAheadMark,
		"AUDIT_FAILED":     ClockAheadMark,
		"PENDING_BACKUP":   ClockAheadMark,
		"SKIPPED_FILES":    ClockAheadMark,
		"AUDIT_INCOMPLETE": ClockAheadMark,
	}
	for st, want := range cases {
		if got := ClockAheadFor(st); got != want {
			t.Errorf("ClockAheadFor(%s) = %s, want %s", st, got, want)
		}
	}
}

func TestEffectiveFloor(t *testing.T) {
	now := istTime(2026, 11, 29, 18, 5, 0, 0)
	due := istTime(2026, 11, 29, 18, 0, 0, 0)
	spec := mustParse(t, "daily 18:00")
	cases := []struct {
		name   string
		floor  time.Time
		want   time.Time
		queued bool // due.After(floor)
	}{
		{"past floor kept", istTime(2026, 11, 20, 10, 0, 0, 0), istTime(2026, 11, 20, 10, 0, 0, 0), true},
		{"floor just after due kept (new job, no catch-up)", istTime(2026, 11, 29, 18, 3, 0, 0), istTime(2026, 11, 29, 18, 3, 0, 0), false},
		{"floor within tolerance kept", now.Add(30 * time.Minute), now.Add(30 * time.Minute), false},
		{"floor days ahead replaced", istTime(2026, 12, 1, 22, 0, 0, 0), due.Add(-time.Second), true},
		{"floor years ahead replaced", istTime(2029, 4, 2, 22, 0, 0, 0), due.Add(-time.Second), true},
	}
	for _, c := range cases {
		got := EffectiveFloor(c.floor, due, now)
		if !got.Equal(c.want) {
			t.Errorf("%s: EffectiveFloor = %v, want %v", c.name, got, c.want)
		}
		if due.After(got) != c.queued {
			t.Errorf("%s: due queued = %v, want %v", c.name, due.After(got), c.queued)
		}
		if c.queued {
			if _, n := Between(spec, got, due); FutureDated(c.floor, now) && n != 0 {
				t.Errorf("%s: a replaced floor counts %d missed occurrences, want 0", c.name, n)
			}
		}
	}
}
