//go:build livebox

package livebox

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// GO-RET-01 uses the product's purge rule exactly: 90 days old stays, 91 days old is past retention, at any
// time of day.
func TestRunLogsPastRetention(t *testing.T) {
	ist := buildinfo.IST()
	at := func(y int, m time.Month, d, hh, mm int) time.Time { return time.Date(y, m, d, hh, mm, 0, 0, ist) }
	cases := []struct {
		name   string
		oldest string
		now    time.Time
		want   bool
	}{
		{"same day", "2027-03-20", at(2027, 3, 20, 12, 0), false},
		{"90 days old at midnight", "2027-01-01", at(2027, 4, 1, 0, 0), false},
		{"90 days old late in the day (the old false finding)", "2027-01-01", at(2027, 4, 1, 23, 59), false},
		{"91 days old at midnight", "2027-01-01", at(2027, 4, 2, 0, 0), true},
		{"91 days old at noon", "2027-01-01", at(2027, 4, 2, 12, 0), true},
		{"UTC instant that is the 91st IST day", "2027-01-01", at(2027, 4, 2, 1, 0).UTC(), true},
		{"UTC instant still the 90th IST day", "2027-01-01", at(2027, 4, 1, 23, 0).UTC(), false},
		{"not a date", "README", at(2027, 4, 2, 12, 0), false},
	}
	for _, c := range cases {
		if got := RunLogsPastRetention(c.oldest, c.now, 90); got != c.want {
			t.Errorf("%s: RunLogsPastRetention(%q, %s) = %v, want %v", c.name, c.oldest, c.now.Format(time.RFC3339), got, c.want)
		}
	}
}
