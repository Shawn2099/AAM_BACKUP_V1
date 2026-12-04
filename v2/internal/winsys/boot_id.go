package winsys

import "time"

// bootTimeAt derives the boot timestamp from the current time and the system
// uptime, rounded to the nearest minute (R3-11). Sub-minute jitter between
// processes almost always gives the same value for one boot; a value that falls
// near a half-minute boundary, or a clock step over about 30 s, can still differ.
func bootTimeAt(now time.Time, uptime time.Duration) time.Time {
	return now.Add(-uptime).Round(time.Minute)
}

// formatBootID renders a boot time as the stored boot_id string. boot_id is
// informational (runs.boot_id, heartbeat, trace names); no code compares it to
// take a destructive action.
func formatBootID(bt time.Time) string { return bt.Format(time.RFC3339) }
