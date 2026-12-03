package guard

// AuditBasis is the newest transferred backup row of (target, fy) as the audit reads it (13 s6.1 step d).
type AuditBasis struct {
	Success bool // the row ended SUCCESS (status.Success)
}

// AuditOneWay reports whether the audit must pass --one-way (13 s6.1 step d). b == nil means no
// transferred backup row exists. Two-way only when the newest transferred row ended SUCCESS: only then
// did rclone sync apply every deletion. Any read error makes rclone skip all deletions, so a
// SKIPPED_FILES, PARTIAL or other row may leave extra files at the destination; everything else fails
// closed to one-way (a one-way audit never reports a deletion that was not applied as a gap).
func AuditOneWay(b *AuditBasis) bool {
	return b == nil || !b.Success
}
