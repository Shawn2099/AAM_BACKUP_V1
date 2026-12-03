package schedule

import "time"

// Clock verdict (P166 for ordinary machines, P171 for domain controllers). Pure: the caller gathers the facts
// (system clock, saved last known good time, wall-versus-monotonic drift since the previous tick, internet
// time, domain controller role, resync attempt) and applies the verdict. Nothing here reads a clock.
//
// Verdict table, checked in this order (first match wins):
//
//	condition                                   | non-DC, sync not tried | non-DC, sync tried  | DC (never syncs)
//	--------------------------------------------+------------------------+---------------------+---------------------
//	internet offset > 1 h                       | TrySync                | Wrong pause+mail    | Wrong pause+mail
//	internet offset > 5 min, behind last good   | TrySync                | Wrong pause+mail    | Wrong pause+mail
//	internet offset > 5 min                     | TrySync                | Wrong pause+mail    | Wrong mail only
//	internet within 5 min (wins over last good; | OK                     | OK                  | OK
//	  behind it adds note last_good_ahead)      |                        |                     |
//	no internet, behind last good by > 5 min    | TrySync                | Wrong pause+mail    | Wrong pause+mail
//	no internet, jump > 5 min since last tick   | TrySync                | OK (P166(6): a jump | OK (nothing may be
//	                                            |                        |  alone never pauses)|  done; note jump)
//	no internet, nothing wrong                  | OK                     | OK                  | OK
//
// "No internet" covers both unreachable and error: neither is evidence about the clock. Offsets are taken as
// absolute values; the limits are strict (exactly 5 min or exactly 1 h is still within). A zero last good
// time (first run) is never "behind". OK and TrySync never pause or mail; a pause always mails (P29). Mailing
// once per episode (P164) is the caller's job.

// ClockTolerance is the agreement allowed between the clock and internet time, and between the clock and the
// saved last known good time or the expected advance since the previous tick (P166 (4)).
const ClockTolerance = 5 * time.Minute

// DCPauseOffset is how far a domain controller's clock may be off internet time before backups pause (P171).
// Below it, but above ClockTolerance, the DC only mails.
const DCPauseOffset = time.Hour

// InternetState is the outcome of the internet time check.
type InternetState int

const (
	// InternetUnreachable: no answer (offline, blocked, timed out).
	InternetUnreachable InternetState = iota
	// InternetError: an answer that could not be used (bad status, no Date header, parse error).
	InternetError
	// InternetMeasured: Offset holds the clock minus internet time.
	InternetMeasured
)

// ClockFacts are the inputs of DecideClock.
type ClockFacts struct {
	Now      time.Time // the system clock at this check
	LastGood time.Time // saved last known good time; zero when none is saved yet
	// Drift is the wall clock advance minus the monotonic advance since the previous tick (positive: the
	// clock jumped forward). Zero on the first tick.
	Drift          time.Duration
	Internet       InternetState
	InternetOffset time.Duration // clock minus internet time; used only when Internet is InternetMeasured
	// DomainController: Win32_ComputerSystem.DomainRole 4 or 5. The caller must set it to true when the role
	// could not be read: on an unknown role the program must not change the time (P171).
	DomainController bool
	SyncTried        bool // a resync was already tried in this episode (non-DC only)
	SyncOK           bool // that resync command reported success; meaningful only when SyncTried
}

// ClockKind is the verdict kind.
type ClockKind string

const (
	ClockOK      ClockKind = "OK"
	ClockTrySync ClockKind = "TRY_SYNC" // non-DC only: start W32Time if needed, w32tm /resync, then check again
	ClockWrong   ClockKind = "WRONG"
)

// ClockReason names why the clock is doubted or judged wrong.
type ClockReason string

const (
	ReasonNone           ClockReason = ""
	ReasonBehindLastGood ClockReason = "behind_last_good"
	ReasonInternetOff    ClockReason = "internet_off"     // more than ClockTolerance off internet time
	ReasonInternetFarOff ClockReason = "internet_far_off" // more than DCPauseOffset off internet time
	ReasonJump           ClockReason = "jump"
)

// ClockNote is information for the log on an OK verdict; it never pauses or mails.
type ClockNote string

const (
	NoteNone ClockNote = ""
	// NoteLastGoodAhead: internet time confirms the clock, but the saved last good time is later than it by
	// more than ClockTolerance. The saved value was written under a wrong clock; the caller replaces it.
	NoteLastGoodAhead ClockNote = "last_good_ahead"
	// NoteJumpUnconfirmed: the clock jumped and internet time could not confirm it (after a sync attempt on a
	// non-DC, or on a DC that may not sync). Not behind last good, so it runs (P166 (6), P171).
	NoteJumpUnconfirmed ClockNote = "jump_unconfirmed"
	// NoteSyncFailed: on a WRONG verdict, the resync command itself failed.
	NoteSyncFailed ClockNote = "sync_failed"
)

// ClockVerdict is the result of DecideClock.
type ClockVerdict struct {
	Kind   ClockKind
	Reason ClockReason
	Note   ClockNote
	Pause  bool // the scheduler queues nothing and runs nothing while true (P160)
	Mail   bool // the condition warrants the clock mail
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// DecideClock applies the verdict table above to f.
func DecideClock(f ClockFacts) ClockVerdict {
	// doubt is what an ordinary machine does with a suspicious clock: try a sync first, and only when it was
	// already tried is the clock wrong (pause and mail).
	doubt := func(r ClockReason) ClockVerdict {
		if !f.SyncTried {
			return ClockVerdict{Kind: ClockTrySync, Reason: r}
		}
		v := ClockVerdict{Kind: ClockWrong, Reason: r, Pause: true, Mail: true}
		if !f.SyncOK {
			v.Note = NoteSyncFailed
		}
		return v
	}

	if f.Internet == InternetMeasured {
		off := absDur(f.InternetOffset)
		if off <= ClockTolerance {
			v := ClockVerdict{Kind: ClockOK}
			if behindLastGood(f) {
				v.Note = NoteLastGoodAhead
			}
			return v
		}
		if f.DomainController {
			if off > DCPauseOffset {
				return ClockVerdict{Kind: ClockWrong, Reason: ReasonInternetFarOff, Pause: true, Mail: true}
			}
			// Internet time does not vouch for the clock here, so behind last good still pauses (P171).
			if behindLastGood(f) {
				return ClockVerdict{Kind: ClockWrong, Reason: ReasonBehindLastGood, Pause: true, Mail: true}
			}
			return ClockVerdict{Kind: ClockWrong, Reason: ReasonInternetOff, Mail: true}
		}
		if off > DCPauseOffset {
			return doubt(ReasonInternetFarOff)
		}
		return doubt(ReasonInternetOff)
	}

	// No usable internet time from here on.
	if behindLastGood(f) {
		if f.DomainController {
			return ClockVerdict{Kind: ClockWrong, Reason: ReasonBehindLastGood, Pause: true, Mail: true}
		}
		return doubt(ReasonBehindLastGood)
	}
	if absDur(f.Drift) > ClockTolerance {
		if f.DomainController || f.SyncTried {
			return ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}
		}
		return ClockVerdict{Kind: ClockTrySync, Reason: ReasonJump}
	}
	return ClockVerdict{Kind: ClockOK}
}

// behindLastGood reports whether the clock is earlier than the saved last good time by more than
// ClockTolerance. A zero last good time (none saved) is never behind.
func behindLastGood(f ClockFacts) bool {
	if f.LastGood.IsZero() {
		return false
	}
	return f.LastGood.Sub(f.Now) > ClockTolerance
}
