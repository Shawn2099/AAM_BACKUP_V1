package winsys_test

import (
	"testing"

	"aam/internal/winsys"
)

// TestP219_DifferentBoot: the startup sweep calls a RUNNING row "reboot" only when its boot_id parses and is more
// than the tolerance from the current one. boot_id is rounded to the minute, so a minute of drift is the same
// boot; an unreadable value is never a reboot (the row stays a crash).
func TestP219_DifferentBoot(t *testing.T) {
	const cur = "2026-12-04T09:00:00+05:30"
	cases := []struct {
		name, old string
		want      bool
	}{
		{"same", "2026-12-04T09:00:00+05:30", false},
		{"one minute earlier (rounding)", "2026-12-04T08:59:00+05:30", false},
		{"one minute later (rounding)", "2026-12-04T09:01:00+05:30", false},
		{"two minutes earlier", "2026-12-04T08:58:00+05:30", false},
		{"three minutes earlier", "2026-12-04T08:57:00+05:30", true},
		{"a day earlier", "2026-12-03T09:00:00+05:30", true},
		{"same instant, other zone", "2026-12-04T03:30:00Z", false},
		{"empty", "", false},
		{"not a time", "boot", false},
	}
	for _, c := range cases {
		if got := winsys.DifferentBoot(c.old, cur); got != c.want {
			t.Errorf("%s: DifferentBoot(%q, %q) = %v, want %v", c.name, c.old, cur, got, c.want)
		}
	}
}
