package guard

// Run-level rules of the backup pipeline (ARCHITECTURE s4 [d6], s7, s11). They decide; the runner gathers the
// facts and applies the result.

import "time"

// Source volume serial verdicts (P119, P147).
const (
	SerialFirst   = "first"   // nothing recorded yet: record the serial seen now
	SerialSame    = "same"    // the recorded serial
	SerialChanged = "changed" // another volume (or a replaced disk): report, never block
	SerialUnknown = "unknown" // the serial could not be read now: report, never block
)

// SourceSerial compares the serial seen at run time with the recorded one. It never blocks (P147): a changed
// serial is reported by one critical mail and a dashboard notice, and the run goes on. What still blocks a wrong
// disk is the empty-source and missing-year rules.
func SourceSerial(recorded string, haveRecorded bool, current string) string {
	switch {
	case current == "":
		return SerialUnknown
	case !haveRecorded || recorded == "":
		return SerialFirst
	case recorded == current:
		return SerialSame
	}
	return SerialChanged
}

// Clock results as clockcheck names them (L0 cannot import clockcheck).
const (
	ClockOK         = "OK"
	ClockSkewed     = "SKEWED"
	ClockUnverified = "UNVERIFIED"
)

// ClockConfirmedReuse is how long a confirmed clock check is reused (ARCHITECTURE s11 [d6]).
const ClockConfirmedReuse = 10 * time.Minute

// ClockRecheck is the wait between clock checks while backups are paused. ARCHITECTURE s11 says "every few
// minutes"; 5 minutes is the build's choice.
const ClockRecheck = 5 * time.Minute

// ClockGate is what a backup run does with its clock check (ARCHITECTURE s11, P29, P55, P72).
type ClockGate struct {
	Run        bool   // the clock is confirmed: the run goes on
	Paused     bool   // no backup: the rows wait in the queue for the next check
	Reason     string // "" when Run; "clock_wrong" or "clock_cannot_check"
	RaiseWrong bool   // a verified wrong clock: the critical clock incident (AAM-CLK-03) is raised
}

// DecideClockGate maps a clock result to the gate. Only a confirmed clock ("OK") runs a backup, NAS included
// (P55, P72). A wrong clock pauses with a critical mail (P29); a clock that cannot be checked pauses and is shown
// on the dashboard (mail when the internet is back is notify's). An unknown or empty kind is "cannot check":
// a missing measurement is never "assume fine".
func DecideClockGate(kind string) ClockGate {
	switch kind {
	case ClockOK:
		return ClockGate{Run: true}
	case ClockSkewed:
		return ClockGate{Paused: true, Reason: "clock_wrong", RaiseWrong: true}
	}
	return ClockGate{Paused: true, Reason: "clock_cannot_check"}
}

// ReuseConfirmed reports whether the last stored clock result may stand in for a new check at now: it was
// confirmed ("OK") less than ClockConfirmedReuse ago (ARCHITECTURE s11 [d6]). A stored time in the future
// (the clock went back) or a zero time is never reused.
func ReuseConfirmed(lastKind string, lastAt, now time.Time) bool {
	if lastKind != ClockOK || lastAt.IsZero() || now.Before(lastAt) {
		return false
	}
	return now.Sub(lastAt) < ClockConfirmedReuse
}

// ClockPause is the stored pause state (settings clock_pause): the dashboard shows "paused since" from it.
type ClockPause struct {
	Paused    bool       `json:"paused"`
	Since     time.Time  `json:"since"`                // the first check that did not confirm the clock
	Kind      string     `json:"kind"`                 // the last result: SKEWED or UNVERIFIED (OK once ended)
	Reason    string     `json:"reason,omitempty"`     // ClockGate.Reason of the last check
	LastCheck time.Time  `json:"last_check"`           // the last check
	RecheckAt *time.Time `json:"recheck_at,omitempty"` // when the waiting rows are tried again
	EndedAt   *time.Time `json:"ended_at,omitempty"`   // the confirmed check that ended the pause
}

// NextClockPause is the pause state after a check of kind at now. prev is the stored state (nil when none).
// A pause starts at the first check that does not confirm the clock and keeps its start through later
// unconfirmed checks, whatever their kind; it ends at the first confirmed check, keeping Since so the end can be
// reported. next is nil when there was no pause and the clock is confirmed (nothing to store).
func NextClockPause(prev *ClockPause, kind string, now, recheckAt time.Time) (next *ClockPause, started, ended bool) {
	g := DecideClockGate(kind)
	wasPaused := prev != nil && prev.Paused
	if g.Run {
		if !wasPaused {
			return nil, false, false
		}
		end := now
		return &ClockPause{Since: prev.Since, Kind: kind, LastCheck: now, EndedAt: &end}, false, true
	}
	rc := recheckAt
	n := &ClockPause{Paused: true, Since: now, Kind: kind, Reason: g.Reason, LastCheck: now, RecheckAt: &rc}
	if wasPaused && !prev.Since.IsZero() && !prev.Since.After(now) {
		n.Since = prev.Since
		return n, false, false
	}
	return n, true, false
}

// PauseRecheckAt is when the rows of a paused run are tried again: ClockRecheck after now, but not after the
// run's deadline, so a run still paused at its deadline is picked once more and ends MISSED there (ARCHITECTURE
// s3 [d6]). A deadline already past gives now.
func PauseRecheckAt(now time.Time, deadline *time.Time) time.Time {
	at := now.Add(ClockRecheck)
	if deadline != nil && deadline.Before(at) {
		at = *deadline
		if at.Before(now) {
			at = now
		}
	}
	return at
}

// PurgeAllowed reports whether old versions may be purged after a run (ARCHITECTURE s7, s11): only on a
// confirmed clock ("OK"). A clock that is wrong or could not be checked purges nothing, because a date jumped
// forward would purge every old version. reason is "" when allowed, else "clock_<kind>" or "clock_not_checked".
func PurgeAllowed(clockKind string) (bool, string) {
	switch clockKind {
	case "OK":
		return true, ""
	case "":
		return false, "clock_not_checked"
	}
	return false, "clock_" + clockKind
}
