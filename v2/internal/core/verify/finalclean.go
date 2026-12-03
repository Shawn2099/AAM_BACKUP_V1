package verify

import "time"

// DueFinalBackup is detail.full_check_due of a pass whose full check ran because it is the old year's final
// backup (P84), not because of the weekly rule.
const DueFinalBackup = "final_backup"

// FinalCompareClean reports whether a finished backup pass carries the full-comparison fact the old year's
// final backup needs (P14, P84): its stored detail.full_check ran to the end with no difference left
// (FullCheckRecord.Clean: verified, repaired with a clean second check, or nothing to compare). A pass that
// ended nothing_to_do also counts: the guards measured the year folder empty at both ends, which is what a
// full comparison would report as nothing to compare. Any other pass, a detail without a full check, or one
// that does not parse, is not clean: the year is not retired on it.
func FinalCompareClean(statusReason, detailJSON string) bool {
	if statusReason == "nothing_to_do" {
		return true
	}
	rec, ok := ParseFullCheckRecord(time.Time{}, detailJSON)
	return ok && rec.Clean()
}
