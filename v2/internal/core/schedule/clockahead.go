package schedule

import "time"

// Run records dated in the future (ARCHITECTURE s11, TIME-5, SC-45, R3). When the server clock jumps forward
// and is then corrected, the rows the scheduler wrote under the jumped clock carry scheduled_for values in the
// future. The scheduler compares each job's latest due time with its newest row and skips a due time that
// already has a row, so those rows would stop every later night until real time caught up with them. The rules
// below make the scheduler ignore them: a row dated later than now plus FutureTolerance is "clock ahead"; it is
// marked once (detail.clock_ahead) and from then on never counts as the newest row nor as the row of a due
// time. A waiting (QUEUED) one is ended without running: it was queued for a night that has not come, and in FY
// mode its passes carry the years of the wrong date. Nothing is deleted.

// FutureTolerance is how far in the future a row may be dated and still count. It must be at least the clock
// check's skew limit (clockcheck.clockSkewLimit, 10 minutes): rows written under a clock the check accepted
// are never touched. A row a little ahead (a clock some minutes fast, then synced) is still that same night's
// row: it keeps counting and runs as usual.
const FutureTolerance = time.Hour

// FutureLimit is the latest scheduled_for that still counts at now.
func FutureLimit(now time.Time) time.Time {
	return now.Add(FutureTolerance)
}

// FutureDated reports whether t (a scheduled_for, or a stored floor such as installed_at or
// schedule_changed_at) is later than now plus FutureTolerance, so it can only have been written while the
// clock was ahead.
func FutureDated(t, now time.Time) bool {
	return t.After(FutureLimit(now))
}

// ClockAheadAction is what the scheduler does with one row dated in the future.
type ClockAheadAction string

const (
	// ClockAheadEnd: a waiting row is ended (MISSED or, for jobs without MISSED, ABANDONED, reason clock_ahead)
	// and marked. It is not run and no mail is sent: the clock mail already explains the pause.
	ClockAheadEnd ClockAheadAction = "end"
	// ClockAheadMark: a finished row keeps its status and is only marked, so it stops counting.
	ClockAheadMark ClockAheadAction = "mark"
	// ClockAheadLeave: a running row belongs to the runner; it is marked by a later tick once it has ended.
	ClockAheadLeave ClockAheadAction = "leave"
)

// ClockAheadFor returns the action for a future-dated row of status runStatus.
func ClockAheadFor(runStatus string) ClockAheadAction {
	switch runStatus {
	case "QUEUED":
		return ClockAheadEnd
	case "RUNNING":
		return ClockAheadLeave
	default:
		return ClockAheadMark
	}
}

// EffectiveFloor is the floor the scheduler uses at now for the occurrence due. A stored floor dated in the
// future (installed_at or schedule_changed_at written while the clock was ahead) cannot be true. Using it would
// hold back every night until real time reached it, and clamping it to now would skip tonight's occurrence when
// the tick comes just after its time. So it is replaced by the instant just before due: the latest due
// occurrence is queued, and no gap is counted, so no MISSED row or mail comes from a floor that was never real.
func EffectiveFloor(floor, due, now time.Time) time.Time {
	if FutureDated(floor, now) {
		return due.Add(-time.Second)
	}
	return floor
}
