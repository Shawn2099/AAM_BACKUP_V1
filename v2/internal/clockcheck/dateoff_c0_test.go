package clockcheck_test

import (
	"testing"
	"time"

	"aam/internal/clockcheck"
)

// #39 (CORE-2): an OFF clock (5 minutes to 1 hour off internet time) allows the year steps and the deadline
// step when the offset cannot change the IST date; SKEWED never does.
func TestC0OffClockGatesTable(t *testing.T) {
	cases := []struct {
		name               string
		res                clockcheck.Result
		wantFY, wantDeadln bool
	}{
		{"OK", clockcheck.Result{Kind: clockcheck.KindOK}, true, true},
		{"OFF same date", clockcheck.Result{Kind: clockcheck.KindOff, DateSafe: true}, true, true},
		{"OFF across midnight", clockcheck.Result{Kind: clockcheck.KindOff, DateSafe: false}, false, false},
		{"SKEWED", clockcheck.Result{Kind: clockcheck.KindSkewed}, false, false},
		{"SKEWED with DateSafe set", clockcheck.Result{Kind: clockcheck.KindSkewed, DateSafe: true}, false, false},
	}
	for _, tc := range cases {
		if got := tc.res.AllowsFYActions(); got != tc.wantFY {
			t.Errorf("%s: AllowsFYActions() = %v, want %v", tc.name, got, tc.wantFY)
		}
		if got := tc.res.AllowsDeadlineAction(); got != tc.wantDeadln {
			t.Errorf("%s: AllowsDeadlineAction() = %v, want %v", tc.name, got, tc.wantDeadln)
		}
	}
}

func TestC0OffsetKeepsDateTable(t *testing.T) {
	at := func(m time.Month, d, h, min int, y int) time.Time { return time.Date(y, m, d, h, min, 0, 0, ist) }
	cases := []struct {
		name   string
		now    time.Time
		offset time.Duration // clock minus internet time
		want   bool
	}{
		{"1 Jan 10:00, 20 min ahead", at(time.January, 1, 10, 0, 2027), 20 * time.Minute, true},
		{"1 Jan 10:00, 20 min behind", at(time.January, 1, 10, 0, 2027), -20 * time.Minute, true},
		{"1 Jan 00:10, 20 min ahead: internet is 31 Dec", at(time.January, 1, 0, 10, 2027), 20 * time.Minute, false},
		{"31 Dec 23:50, 20 min behind: internet is 1 Jan", at(time.December, 31, 23, 50, 2026), -20 * time.Minute, false},
		{"1 Apr 00:30, 30 min ahead: exactly midnight is the same date", at(time.April, 1, 0, 30, 2027), 30 * time.Minute, true},
		{"1 Apr 00:30, 31 min ahead: internet is 31 Mar", at(time.April, 1, 0, 30, 2027), 31 * time.Minute, false},
		// The IST date counts, not the UTC date: 05:00 IST is 23:30 UTC of the day before.
		{"5 Jun 05:40 IST, 20 min ahead", at(time.June, 5, 5, 40, 2027).UTC(), 20 * time.Minute, true},
	}
	for _, tc := range cases {
		if got := clockcheck.OffsetKeepsDate(tc.now, tc.offset); got != tc.want {
			t.Errorf("%s: OffsetKeepsDate = %v, want %v", tc.name, got, tc.want)
		}
	}
}
