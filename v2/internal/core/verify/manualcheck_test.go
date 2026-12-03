package verify

import (
	"testing"
	"time"
)

func TestCheckFinished(t *testing.T) {
	cases := map[string]bool{
		FullVerified: true, FullNothingToCompare: true, FullRepaired: true, FullDifferences: true,
		FullIncomplete: false, FullCouldNotCheck: false, "": false, "other": false,
	}
	for result, want := range cases {
		if got := CheckFinished(result); got != want {
			t.Errorf("CheckFinished(%q) = %v, want %v", result, got, want)
		}
	}
}

func TestNewestFinishedCheck(t *testing.T) {
	rec := func(at time.Time, ran bool, result string) FullCheckRecord {
		return FullCheckRecord{ScheduledFor: at, Ran: ran, Result: result}
	}
	cases := []struct {
		name string
		in   []FullCheckRecord
		want *time.Time
	}{
		{"none", nil, nil},
		{"only incomplete and could not check", []FullCheckRecord{rec(dec(5, 22), true, FullIncomplete), rec(dec(6, 22), true, FullCouldNotCheck)}, nil},
		{"waited does not count", []FullCheckRecord{rec(dec(5, 22), false, "")}, nil},
		{"newest finished wins over a newer incomplete", []FullCheckRecord{
			rec(dec(8, 22), true, FullIncomplete), rec(dec(3, 22), true, FullVerified), rec(dec(6, 22), true, FullDifferences)}, ptrTime(dec(6, 22))},
		{"zero time ignored", []FullCheckRecord{rec(time.Time{}, true, FullVerified)}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := NewestFinishedCheck(c.in)
			if (got == nil) != (c.want == nil) || (got != nil && !got.Equal(*c.want)) {
				t.Fatalf("NewestFinishedCheck = %v, want %v", got, c.want)
			}
		})
	}
}

func TestManualCheckDue(t *testing.T) {
	now := dec(10, 12)
	cases := []struct {
		name   string
		last   *time.Time
		want   bool
		reason string
	}{
		{"never checked", nil, true, DueManualNoCheck},
		{"checked 1 day ago", ptrTime(now.Add(-24 * time.Hour)), false, DueNone},
		{"checked just under 7 days ago", ptrTime(now.Add(-ManualCheckAge + time.Minute)), false, DueNone},
		{"checked exactly 7 days ago", ptrTime(now.Add(-ManualCheckAge)), true, DueManualStale},
		{"checked 30 days ago", ptrTime(now.Add(-30 * 24 * time.Hour)), true, DueManualStale},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reason := ManualCheckDue(now, c.last)
			if got != c.want || reason != c.reason {
				t.Fatalf("ManualCheckDue = %v %q, want %v %q", got, reason, c.want, c.reason)
			}
		})
	}
}

func TestCheckOverdue(t *testing.T) {
	now := dec(20, 8)
	cases := []struct {
		name  string
		last  *time.Time
		since time.Time
		want  bool
	}{
		{"checked 13 days ago", ptrTime(now.Add(-13 * 24 * time.Hour)), now.Add(-100 * 24 * time.Hour), false},
		{"checked exactly 14 days ago", ptrTime(now.Add(-CheckOverdueAge)), now.Add(-100 * 24 * time.Hour), true},
		{"checked 20 days ago", ptrTime(now.Add(-20 * 24 * time.Hour)), time.Time{}, true},
		{"never checked, installed 3 days ago", nil, now.Add(-3 * 24 * time.Hour), false},
		{"never checked, installed 14 days ago", nil, now.Add(-CheckOverdueAge), true},
		{"never checked, since unknown", nil, time.Time{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckOverdue(now, c.last, c.since); got != c.want {
				t.Fatalf("CheckOverdue = %v, want %v", got, c.want)
			}
		})
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
