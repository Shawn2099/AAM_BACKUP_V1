package watchdog

import (
	"testing"
	"time"

	"aam/internal/core/schedule"
	"aam/internal/core/status"
)

func k2Window(sh, sm, eh, em int) schedule.NightWindow {
	return schedule.NightWindow{StartHour: sh, StartMin: sm, EndHour: eh, EndMin: em}
}

// K2 (2.1 B7): the morning check is one hour after the window's end; the zero window is the default.
func TestK2_MorningMinuteAndDue(t *testing.T) {
	cases := []struct {
		name string
		w    schedule.NightWindow
		now  time.Time
		want bool
	}{
		{"default: 06:59 not yet", schedule.DefaultWindow(), ist(2026, 12, 3, 6, 59), false},
		{"default: 07:00 due", schedule.DefaultWindow(), ist(2026, 12, 3, 7, 0), true},
		{"zero window means the default: 06:59 not yet", schedule.NightWindow{}, ist(2026, 12, 3, 6, 59), false},
		{"zero window means the default: 07:00 due", schedule.NightWindow{}, ist(2026, 12, 3, 7, 0), true},
		{"end 05:00: 05:59 not yet", k2Window(22, 0, 5, 0), ist(2026, 12, 3, 5, 59), false},
		{"end 05:00: 06:00 due", k2Window(22, 0, 5, 0), ist(2026, 12, 3, 6, 0), true},
		{"end 06:30: 07:29 not yet", k2Window(23, 0, 6, 30), ist(2026, 12, 3, 7, 29), false},
		{"end 06:30: 07:30 due", k2Window(23, 0, 6, 30), ist(2026, 12, 3, 7, 30), true},
		{"end 07:00: 07:59 not yet", k2Window(23, 0, 7, 0), ist(2026, 12, 3, 7, 59), false},
		{"end 07:00: 08:00 due", k2Window(23, 0, 7, 0), ist(2026, 12, 3, 8, 0), true},
		{"end 03:00: 04:00 due", k2Window(18, 0, 3, 0), ist(2026, 12, 3, 4, 0), true},
	}
	for _, c := range cases {
		if got := MorningDue(c.now, "2026-12-02", c.w); got != c.want {
			t.Errorf("%s: MorningDue = %v, want %v", c.name, got, c.want)
		}
	}
	if got := MorningMinute(k2Window(23, 0, 7, 0)); got != 8*60 {
		t.Errorf("MorningMinute(end 07:00) = %d, want %d", got, 8*60)
	}
	if got := MorningMinute(schedule.DefaultWindow()); got != MorningHour*60 {
		t.Errorf("MorningMinute(default) = %d, want MorningHour %d", got, MorningHour*60)
	}
}

// K2 (2.1 B7): without a writable state the direct mail slot follows the morning check.
func TestK2_FallbackSlotFollowsWindow(t *testing.T) {
	w := k2Window(22, 0, 5, 0) // morning check 06:00
	cases := []struct {
		now  time.Time
		want bool
	}{
		{ist(2026, 12, 3, 5, 59), false},
		{ist(2026, 12, 3, 6, 0), true},
		{ist(2026, 12, 3, 6, 14), true},
		{ist(2026, 12, 3, 6, 15), false},
		{ist(2026, 12, 3, 7, 5), false}, // the default slot is not used
	}
	for _, c := range cases {
		if got := FallbackAllowed(AlertDBUnreadable, c.now, NewState(), false, w); got != c.want {
			t.Errorf("%v: FallbackAllowed = %v, want %v", c.now, got, c.want)
		}
	}
}

// K2 (2.1 B7): OffNights tells a MISSED budget row queued in time from one queued after the night's stop by the
// configured window. Queued at 05:30: in time for the default window (stop 06:00), late for 22:00-05:00.
func TestK2_OffNightsUseConfiguredWindow(t *testing.T) {
	due := ist(2026, 12, 2, 22, 0)
	installed := ist(2026, 11, 20, 10, 0)
	now := ist(2026, 12, 3, 9, 5)
	row := RunRow{FY: "FY26-27", Status: string(status.Missed), Reason: "budget", ScheduledFor: due, EnqueuedAt: ist(2026, 12, 3, 5, 30)}
	for _, c := range []struct {
		name    string
		w       schedule.NightWindow
		wantOff int
	}{
		{"window 22:00-05:00: queued after the stop, the night was off", k2Window(22, 0, 5, 0), 1},
		{"default window: queued in time, the night was attempted", schedule.DefaultWindow(), 0},
		{"zero window is the default", schedule.NightWindow{}, 0},
	} {
		lastGood := RunRow{FY: "FY26-27", Status: good(), StartedAt: ist(2026, 12, 1, 22, 5), ScheduledFor: ist(2026, 12, 1, 22, 0), EnqueuedAt: ist(2026, 12, 1, 22, 0)}
		d := DestInput{Name: "cloud", Schedule: "daily 22:00", Rows: []RunRow{lastGood, row}, Window: c.w}
		if got := OffNights(d, now, installed, false); len(got) != c.wantOff {
			t.Errorf("%s: OffNights = %v, want %d nights", c.name, got, c.wantOff)
		}
	}
}
