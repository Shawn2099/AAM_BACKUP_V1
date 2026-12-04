package schedule

import (
	"encoding/json"
	"time"
)

// Stored clock state and the read-site tolerance for stamps dated in the future (PB2, TIME-5, P231). Pure.
//
// A stamp written while the clock was ahead (a forward jump trusted offline, P166 (1), (7)) is later than the
// true time once the clock is corrected. Used as "the last attempt", "the last mail" or "held until", it would
// hold back a mail, a reminder or a resolve for as long as the jump. The rule, the one the scheduler already
// uses for floors (EffectiveFloor) and the watchdog for its service times: a stamp later than now plus
// FutureTolerance cannot be true and never blocks. Each site then heals itself, because the next attempt or
// mail writes a true stamp.
//
// The rule must not apply while the clock is behind: every true stamp then looks future, and ignoring them
// would let a failed reminder or resolve mail be retried every minute. So it applies only when the stored
// clock state is known, no clock episode is open, and the clock is not behind the saved last good time (the
// last part covers a boot with the clock back, before the first check has opened the episode).

// ClockState is settings clock_state: the saved last known good time and the clock episode. core/clockwatch
// writes it; notify and the watchdog read it.
type ClockState struct {
	LastGood time.Time    `json:"last_good"`
	Episode  ClockEpisode `json:"episode"`
}

// ParseClockState parses a stored clock_state value. An empty value is the zero state (nothing stored yet).
func ParseClockState(raw string) (ClockState, error) {
	var st ClockState
	if raw == "" {
		return st, nil
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return ClockState{}, err
	}
	return st, nil
}

// EpisodeOpen reports whether backups are paused by an open clock episode.
func (s ClockState) EpisodeOpen() bool { return s.Episode.Open }

// ToleratesFutureStamps reports whether, at now, a stamp dated in the future may be ignored (see above): no
// episode is open and the clock is not behind the saved last good time by more than ClockTolerance. A zero
// last good time is never "behind".
func (s ClockState) ToleratesFutureStamps(now time.Time) bool {
	if s.Episode.Open {
		return false
	}
	return s.LastGood.IsZero() || s.LastGood.Sub(now) <= ClockTolerance
}

// IgnoreFutureStamp reports whether stored stamp t is ignored at now: tolerate is true (ToleratesFutureStamps)
// and t is later than now plus FutureTolerance (FutureDated). A zero t is never ignored (there is nothing to
// ignore; the caller treats it as absent already).
func IgnoreFutureStamp(t, now time.Time, tolerate bool) bool {
	return tolerate && !t.IsZero() && FutureDated(t, now)
}
