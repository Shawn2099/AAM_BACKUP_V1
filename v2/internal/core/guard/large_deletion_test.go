package guard

import "testing"

func TestDeletionLimitAndOver(t *testing.T) {
	def := DeletionLimits{MaxFiles: 500, PercentHundredths: 1000, FloorFiles: 20}
	for _, tc := range []struct {
		name          string
		dest, deleted int64
		l             DeletionLimits
		limit         int64
		over          bool
	}{
		{"floor on a small destination", 50, 20, def, 20, false},
		{"floor, one more", 50, 21, def, 20, true},
		{"empty destination", 0, 20, def, 20, false},
		{"unknown destination", -5, 21, def, 20, true},
		{"10 percent", 1000, 100, def, 100, false},
		{"10 percent, one more", 1000, 101, def, 100, true},
		{"percent rounds down", 999, 99, def, 99, false},
		{"cap at 500", 100000, 500, def, 500, false},
		{"cap, one more", 100000, 501, def, 500, true},
		{"floor above cap: cap wins", 10, 6, DeletionLimits{MaxFiles: 5, PercentHundredths: 1000, FloorFiles: 20}, 5, true},
		{"no cap", 100000, 9000, DeletionLimits{PercentHundredths: 1000, FloorFiles: 20}, 10000, false},
		{"no percent", 100000, 21, DeletionLimits{MaxFiles: 500, FloorFiles: 20}, 20, true},
		{"nothing deleted", 100, 0, def, 20, false},
		{"huge numbers do not overflow", 1 << 62, 501, def, 500, true},
		{"fractional percent 12.5", 800, 100, DeletionLimits{MaxFiles: 500, PercentHundredths: 1250, FloorFiles: 20}, 100, false},
	} {
		if got := DeletionLimit(tc.dest, tc.l); got != tc.limit {
			t.Errorf("%s: limit = %d, want %d", tc.name, got, tc.limit)
		}
		if got := OverDeletionLimit(tc.deleted, tc.dest, tc.l); got != tc.over {
			t.Errorf("%s: over = %v, want %v", tc.name, got, tc.over)
		}
	}
}
