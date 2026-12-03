package verify

import "time"

// Full-check ages of P165.
const (
	// ManualCheckAge: a manual run of a manual-only destination does the full check when the last finished
	// check of that year is this old or older, or there is none.
	ManualCheckAge = 7 * 24 * time.Hour
	// CheckOverdueAge: the weekly report warns when a destination that is not off has had no finished check
	// for this long.
	CheckOverdueAge = 14 * 24 * time.Hour
)

// Reasons of ManualCheckDue (detail.full_check_due of a manual-only destination's run).
const (
	DueManualNoCheck = "manual_no_check_yet" // no finished check of this year is recorded
	DueManualStale   = "manual_check_7_days" // the last finished check is 7 or more days old
)

// CheckFinished reports whether a full check result compared the year to the end: verified, nothing to
// compare, repaired, or differences remain. Incomplete and could not check are not finished checks, and they do
// not count as the last full check for the P165 ages.
func CheckFinished(result string) bool {
	switch result {
	case FullVerified, FullNothingToCompare, FullRepaired, FullDifferences:
		return true
	}
	return false
}

// NewestFinishedCheck is the time of the newest record whose check ran and finished (CheckFinished), or nil.
// A record's time is its ScheduledFor (for a "Verify now" row the caller puts the row's end time there).
func NewestFinishedCheck(records []FullCheckRecord) *time.Time {
	var newest *time.Time
	for i := range records {
		r := records[i]
		if !r.Ran || !CheckFinished(r.Result) || r.ScheduledFor.IsZero() {
			continue
		}
		if newest == nil || r.ScheduledFor.After(*newest) {
			t := r.ScheduledFor
			newest = &t
		}
	}
	return newest
}

// ManualCheckDue reports whether a run of a manual-only destination does the full check of its year (P165):
// when no finished check is recorded, or the last one (lastCheck) is ManualCheckAge or older at now. The rule
// replaces the check night for a destination without a schedule; FullCheckWanted still decides whether the
// pass was good enough for the check.
func ManualCheckDue(now time.Time, lastCheck *time.Time) (bool, string) {
	if lastCheck == nil {
		return true, DueManualNoCheck
	}
	if now.Sub(*lastCheck) >= ManualCheckAge {
		return true, DueManualStale
	}
	return false, DueNone
}

// CheckOverdue reports whether the weekly report warns that a destination has not been checked (P165): its
// newest finished check (lastCheck) is CheckOverdueAge or older at now. With no check at all it warns only once
// the destination has been on for CheckOverdueAge (since, for example the install time), so a new install does
// not warn; an unknown since (zero) does not warn either.
func CheckOverdue(now time.Time, lastCheck *time.Time, since time.Time) bool {
	if lastCheck != nil {
		return now.Sub(*lastCheck) >= CheckOverdueAge
	}
	return !since.IsZero() && now.Sub(since) >= CheckOverdueAge
}
