package winsys

import "time"

// bootTimeAt derives the boot timestamp from the current time and the system
// uptime, rounded to the nearest minute (R3-11). Wall-clock jitter between
// processes, or a small clock step, no longer changes the value for one boot.
func bootTimeAt(now time.Time, uptime time.Duration) time.Time {
	return now.Add(-uptime).Round(time.Minute)
}

// formatBootID renders a boot time as the stored boot_id string. boot_id is
// informational (runs.boot_id, heartbeat, trace names); no code compares it to
// take a destructive action.
func formatBootID(bt time.Time) string { return bt.Format(time.RFC3339) }
