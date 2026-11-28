package watchdog

import "time"

// OverdueTarget holds the inputs to Overdue.
type OverdueTarget struct {
	Name         string
	LastGood     time.Time
	InstalledAt  time.Time
	Period       time.Duration
	MaxHours     time.Duration
	FirstUpload  bool
	OpenIncident bool
}

// Overdue reports whether target is overdue at now.
func Overdue(t OverdueTarget, now time.Time, grace time.Duration) (bool, time.Time) {
	if t.OpenIncident {
		return false, time.Time{}
	}
	base := t.LastGood
	if base.IsZero() {
		base = t.InstalledAt
	}
	if base.IsZero() {
		return false, time.Time{}
	}
	period := t.Period
	if period <= 0 {
		period = 24 * time.Hour
	}
	limit := period + t.MaxHours + grace
	dueSince := base.Add(limit)
	if !now.Before(dueSince) {
		return true, dueSince
	}
	return false, time.Time{}
}
