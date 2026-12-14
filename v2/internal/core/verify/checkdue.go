package verify

import (
	"encoding/json"
	"time"
)

// FullCheckRecord is what one earlier scheduled backup pass of a destination and year recorded about its full
// check (detail.full_check, written by the runner on check nights only).
type FullCheckRecord struct {
	ScheduledFor time.Time `json:"-"`
	Ran          bool      `json:"ran"`
	Result       string    `json:"result"`         // a Full* result when Ran
	Why          string    `json:"why"`            // FullCheckWanted's reason when it did not run ("backup_not_good")
	Repaired     int       `json:"repaired_paths"` // paths copied again by the repair
	Remaining    int       `json:"remaining"`      // differences left after the repair (or all, when no repair ran)
}

// Clean reports whether the check ran to the end and left no difference: verified, repaired (the second check
// is clean) or nothing to compare (the year folder is empty at both ends). Incomplete, differences and could not
// check are not clean, and neither is a check that did not run.
func (r FullCheckRecord) Clean() bool {
	if !r.Ran {
		return false
	}
	switch r.Result {
	case FullVerified, FullRepaired, FullNothingToCompare:
		return true
	}
	return false
}

// ParseFullCheckRecord reads detail.full_check from a row's detail JSON. ok is false when the row has none
// (not a check night, a manual run, or a pass that ended before the check step) or the detail does not parse.
func ParseFullCheckRecord(scheduledFor time.Time, detailJSON string) (FullCheckRecord, bool) {
	var d struct {
		FullCheck *FullCheckRecord `json:"full_check"`
	}
	if detailJSON == "" || json.Unmarshal([]byte(detailJSON), &d) != nil || d.FullCheck == nil {
		return FullCheckRecord{}, false
	}
	rec := *d.FullCheck
	rec.ScheduledFor = scheduledFor
	return rec, true
}

// Reasons of FullCheckDue.
const (
	DueCheckNight      = "check_night"           // the regular weekly check night of the destination
	DueRetryIncomplete = "retry_incomplete"      // the last check since the check night did not finish (P120)
	DueRetryWaited     = "retry_backup_not_good" // the check waited because the backup was not good (s12 [d6])
	DueMissedNight     = "check_missed"          // the check night left no record (server off, MISSED, clock pause; P224)
	DueNone            = "not_check_night"
)

// FullCheckDueInput are the facts of FullCheckDue.
type FullCheckDueInput struct {
	Target       string
	ScheduledFor time.Time // tonight's scheduled time
	// History are the full-check records of earlier scheduled backup passes of this destination and year, newest
	// row first (id DESC, as store.BackupRowsNewestFirst returns them): the latest scheduled_for wins, and on equal
	// scheduled_for the earlier entry does. Records of tonight's own night are ignored.
	History []FullCheckRecord
	// FirstRow is the oldest scheduled_for among the earlier backup rows of this destination and year that
	// History was read from (zero when there is none). The catch-up of a missed check night (P224) applies only
	// when the destination and year had a backup row on or before that night: a first backup, a new install or a
	// new year folder had no check to miss.
	FirstRow time.Time
	// IsCheckNight is the regular weekly rule; nil means IsCheckNight.
	IsCheckNight func(target string, scheduledFor time.Time) bool
}

// FullCheckDue reports whether the full check of a destination and year runs tonight (P88, P120, P224). It runs
// on the regular check night, whatever an earlier catch-up did (P226 b). On a later night it runs while the check
// is still owed since the last regular check night: the newest record says it did not finish (incomplete) or
// waited because the backup was not good, or there is no record at all since that night (the night was missed,
// the server was off, the clock was paused, or the backup ended before the check step) and the destination and
// year already had a backup row on or before that night (FirstRow; P224). Any finished result (verified, nothing
// to compare, repaired, differences, could not check) ends the retries until the next check night.
func FullCheckDue(in FullCheckDueInput) (bool, string) {
	isNight := in.IsCheckNight
	if isNight == nil {
		isNight = IsCheckNight
	}
	if isNight(in.Target, in.ScheduledFor) {
		return true, DueCheckNight
	}
	tonight := NightDate(in.ScheduledFor)
	last := ""
	for k := 1; k <= 7; k++ {
		t := in.ScheduledFor.Add(-time.Duration(k) * 24 * time.Hour)
		if isNight(in.Target, t) {
			last = NightDate(t)
			break
		}
	}
	if last == "" {
		return false, DueNone
	}
	var newest *FullCheckRecord
	for i := range in.History {
		h := &in.History[i]
		n := NightDate(h.ScheduledFor)
		if n < last || n >= tonight {
			continue
		}
		if newest == nil || h.ScheduledFor.After(newest.ScheduledFor) {
			newest = h
		}
	}
	switch {
	case newest == nil:
		if !in.FirstRow.IsZero() && NightDate(in.FirstRow) <= last {
			return true, DueMissedNight
		}
		return false, DueNone
	case newest.Ran && newest.Result == FullIncomplete:
		return true, DueRetryIncomplete
	case !newest.Ran && newest.Why == "backup_not_good":
		return true, DueRetryWaited
	}
	return false, DueNone
}
