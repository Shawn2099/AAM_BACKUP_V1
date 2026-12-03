package fy

import "time"

// FinalCompareRequired reports whether a backup pass must be followed by the full comparison of its year
// because it is a candidate for the old year's final backup (P14, P84, ARCHITECTURE s10): in FY mode, a pass
// of the previous year at now (pass order 1, planned only while that year is still open for the destination,
// and passFY naming that year) that ended SUCCESS. It holds whatever the night or the trigger, so a "Run now"
// or a night that is not the weekly check night cannot retire the year on the quick check alone. A pass that
// did not end SUCCESS cannot retire the year (R5), so it does not spend hours comparing (s10 [d6]); the weekly
// check-night rule still applies to it. Current-year and next-year passes keep the weekly rule.
func FinalCompareRequired(mode string, passOrder int, passFY string, now time.Time, passStatus string) bool {
	return mode == ModeFY && passOrder == PassOrderPrevious && passFY != "" &&
		passFY == Of(now).Prev().Name() && passStatus == "SUCCESS"
}

// OnEmptyFinal applies a final backup of the previous FY that found the year folder empty at both ends
// (P185): an empty old year is unusual and is never retired automatically. Like a final backup that did
// not succeed by the deadline, the year is held at once, and the caller raises the hold mail; the user
// decides with the existing "7 more days" (OnExtend) or "accept and retire" (OnRetire). A run that started
// before ActiveSince does not count (E-07); only an active year is held.
func OnEmptyFinal(e Effective, target string, runStartedAt time.Time) (Effective, Change) {
	if e.State != StateActive || runStartedAt.Before(e.ActiveSince) {
		return e, Change{}
	}
	e.State = StateHeld
	return e, Change{
		Writes: []Setting{{Key: stateKey(target, e.FY), Value: string(StateHeld)}},
		Held:   true,
	}
}
