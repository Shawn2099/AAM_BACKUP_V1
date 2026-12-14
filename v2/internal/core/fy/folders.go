package fy

import "time"

// NextActive reports whether the next FY is activated at now (05 s6.3, step 6 condition):
// now is not before ActivationTime of the current FY. Out-of-bounds overlap values, whole_drive
// and bad modes never activate a next FY, so they return false (D-072).
func NextActive(cfg Config, now time.Time) bool {
	if cfg.Mode != ModeFY {
		return false
	}
	ov := cfg.OverlapActivateOn
	if !ov.valid() || (ov.Month >= time.April && ov.Month <= time.September) {
		return false
	}
	return !now.Before(ActivationTime(Of(now), ov))
}

// FoldersToCreate returns the FY folders the source should contain at now (05 s6.4): nothing for
// whole_drive or a bad mode; in fy mode the current FY, plus the next FY once NextActive is true.
// The previous FY is never listed.
func FoldersToCreate(cfg Config, now time.Time) []FY {
	if cfg.Mode != ModeFY {
		return nil
	}
	cur := Of(now)
	out := []FY{cur}
	if NextActive(cfg, now) {
		out = append(out, cur.Next())
	}
	return out
}
