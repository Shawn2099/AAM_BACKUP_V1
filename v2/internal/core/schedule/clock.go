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
//	internet offset > 1 h, or certificate date  | TrySync                | Wrong pause+mail    | Wrong pause+mail
//	internet offset > 5 min, behind last good   | TrySync                | Wrong pause+mail    | Wrong pause+mail
//	internet offset > 5 min                     | TrySync                | Wrong pause+mail    | Wrong mail only
//	internet within 5 min (wins over last good; | OK                     | OK                  | OK
//	  behind it adds note last_good_ahead)      |                        |                     |
//	no internet, behind last good by > 5 min    | TrySync                | Wrong pause+mail    | Wrong pause+mail
//	no internet, jump > 5 min since last tick   | TrySync                | OK (P166(6): a jump | OK (nothing may be
//	                                            |                        |  alone never pauses)|  done; note jump)
//	no internet, nothing wrong                  | OK                     | OK                  | OK
//
// A certificate-date error (InternetCertDate) is evidence: the HTTPS certificate of the time server is not valid
// at the machine's date, so the clock is far off (P121, ARCHITECTURE s11 [d6]); it counts as more than 1 h off.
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
	// InternetCertDate: the time server's certificate is expired or not yet valid at the machine's date. No
	// offset is known; the clock is judged far off (P121).
	InternetCertDate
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
	ReasonCertDate       ClockReason = "cert_date" // the time server's certificate is not valid at the clock's date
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

	if f.Internet == InternetCertDate {
		if f.DomainController {
			return ClockVerdict{Kind: ClockWrong, Reason: ReasonCertDate, Pause: true, Mail: true}
		}
		return doubt(ReasonCertDate)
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

// Clock episode lifecycle (P164 one mail per episode, P166, P171). Pure: the caller loads the stored episode,
// gathers the facts, takes the verdict, then applies the step and stores Next.
//
// An episode opens on the first TRY_SYNC or WRONG verdict and holds the sync attempt, so a condition that
// lasts over many checks causes at most one resync (SyncTried stays set until the episode ends). Each incident
// is raised once per episode: RaiseOff for the "off, backups go on" mail (domain controller, P171) and
// RaisePause for the "paused" mail; a later step down from pause to off sends nothing.
//
// An episode that reached WRONG ends only on positive evidence:
//   - internet time agrees with the clock (an OK verdict with Internet measured), or
//   - the episode was opened by "behind last good" and the clock is no longer behind (OK without internet).
//
// Otherwise an OK verdict without internet (for example the internet dropped while the clock was off) keeps the
// episode and its pause as they were (Held). An episode that only doubted (TRY_SYNC, never WRONG) ends on any
// OK verdict. When the episode ends, the clock incidents are closed.
//
// The saved last good time is set to Now only on an OK verdict that is not a held episode and not an
// unconfirmed jump, and only when Now is later than the saved value, or when internet time showed the saved
// value is ahead (NoteLastGoodAhead: it was written under a wrong clock, so it is replaced).
//
// The caller also re-baselines its drift measurement after every check and after every resync (the resync may
// step the clock; that step is not a jump).

// ClockEpisode is the stored state of the current clock episode. The zero value is "no episode".
type ClockEpisode struct {
	Open        bool        `json:"open"`
	Since       time.Time   `json:"since"`
	Reason      ClockReason `json:"reason,omitempty"`
	Wrong       bool        `json:"wrong"` // a WRONG verdict was reached in this episode
	Pause       bool        `json:"pause"` // backups are paused (the last WRONG verdict paused)
	SyncTried   bool        `json:"sync_tried"`
	SyncOK      bool        `json:"sync_ok"`
	MailedOff   bool        `json:"mailed_off"`   // the "off, backups go on" incident was raised
	MailedPause bool        `json:"mailed_pause"` // the "paused" incident was raised
}

// ClockStep is what the caller does after one check.
type ClockStep struct {
	Next         ClockEpisode
	Pause        bool // backups pause and the scheduler queues nothing (P160, P166 (7))
	Held         bool // OK verdict without the evidence that ends a WRONG episode: the episode stays as it was
	RaiseOff     bool // raise the "clock off, backups go on" incident (domain controller, P171)
	RaisePause   bool // raise the "backups paused, clock wrong" incident
	Close        bool // close the clock incidents (episode ended, or internet time confirmed the clock)
	SaveLastGood bool // store Facts.Now as the last known good time
}

// NextClockStep applies verdict v, taken on facts f, to the stored episode prev.
func NextClockStep(prev ClockEpisode, f ClockFacts, v ClockVerdict) ClockStep {
	open := func() ClockEpisode {
		n := prev
		if !n.Open {
			n = ClockEpisode{Open: true, Since: f.Now}
		}
		return n
	}
	switch v.Kind {
	case ClockWrong:
		n := open()
		n.Reason, n.Wrong, n.Pause = v.Reason, true, v.Pause
		if f.SyncTried {
			n.SyncTried, n.SyncOK = true, f.SyncOK
		}
		st := ClockStep{Next: n, Pause: v.Pause}
		if v.Pause && !prev.MailedPause {
			st.RaisePause, st.Next.MailedPause = true, true
		}
		if !v.Pause && !prev.MailedOff && !prev.MailedPause {
			st.RaiseOff, st.Next.MailedOff = true, true
		}
		return st
	case ClockTrySync:
		n := open()
		if !n.Wrong {
			n.Reason = v.Reason
		}
		return ClockStep{Next: n, Pause: n.Pause}
	}
	// OK.
	if prev.Open && prev.Wrong && !endsWrongEpisode(prev, f) {
		return ClockStep{Next: prev, Pause: prev.Pause, Held: true}
	}
	st := ClockStep{Close: prev.Wrong || f.Internet == InternetMeasured}
	if v.Note != NoteJumpUnconfirmed &&
		(f.LastGood.IsZero() || f.Now.After(f.LastGood) || v.Note == NoteLastGoodAhead) {
		st.SaveLastGood = true
	}
	return st
}

// endsWrongEpisode reports whether f is positive evidence that the clock is right again (see above). It is
// called only for an OK verdict.
func endsWrongEpisode(prev ClockEpisode, f ClockFacts) bool {
	if f.Internet == InternetMeasured {
		return true
	}
	return prev.Reason == ReasonBehindLastGood && f.Internet != InternetCertDate
}
