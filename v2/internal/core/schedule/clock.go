package schedule

import "time"

// Clock verdict, version 1 (P188: one read-only rule on every server, domain controller or not; it narrows P166
// and P171). The program never changes the time: no Windows Time service start, no `w32tm /resync`. Pure: the
// caller gathers the facts (system clock, saved last known good time, wall-versus-monotonic drift since the
// previous check, internet time) and applies the verdict. Nothing here reads a clock.
//
// Verdict table, checked in this order (first match wins):
//
//	condition                                          | verdict
//	---------------------------------------------------+-------------------------------------------------------
//	certificate-date error (P121)                      | WRONG cert_date: pause and mail
//	internet offset > 1 h                              | WRONG internet_far_off: pause and mail
//	internet within 5 min                              | OK (behind last good adds note last_good_ahead)
//	internet 5 min to 1 h off, behind last good        | WRONG behind_last_good: pause and mail
//	internet 5 min to 1 h off                          | OK, note internet_off: runs, no mail, not confirmed
//	no internet, behind last good by > 5 min           | WRONG behind_last_good: pause and mail
//	no internet, jump > 5 min since the last check     | OK, note jump_unconfirmed (a jump alone never pauses)
//	no internet, nothing wrong                         | OK
//
// "No internet" covers both unreachable and error: neither is evidence about the clock. A certificate-date
// error is evidence: the time server's certificate is not valid at the machine's date, so the clock is far off.
// Offsets are absolute values; the limits are strict (exactly 5 min or exactly 1 h is still within). A zero last
// good time (first run) is never "behind". WRONG always pauses and mails; mailing once per episode (P164) is
// NextClockStep's.

// ClockTolerance is the agreement allowed between the clock and internet time, and between the clock and the
// saved last known good time or the expected advance since the previous check (P166 (4)).
const ClockTolerance = 5 * time.Minute

// PauseOffset is how far the clock may be off internet time before backups pause (P171, P188).
const PauseOffset = time.Hour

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
	// Drift is the wall clock advance minus the monotonic advance since the previous check (positive: the
	// clock jumped forward). Zero on the first check.
	Drift          time.Duration
	Internet       InternetState
	InternetOffset time.Duration // clock minus internet time; used only when Internet is InternetMeasured
}

// ClockKind is the verdict kind.
type ClockKind string

const (
	ClockOK    ClockKind = "OK"
	ClockWrong ClockKind = "WRONG" // backups pause and the clock mail is due
)

// ClockReason names why the clock is judged wrong.
type ClockReason string

const (
	ReasonNone           ClockReason = ""
	ReasonBehindLastGood ClockReason = "behind_last_good"
	ReasonInternetFarOff ClockReason = "internet_far_off" // more than PauseOffset off internet time
	ReasonCertDate       ClockReason = "cert_date"        // the time server's certificate is not valid at the clock's date
)

// ClockNote is information on an OK verdict; it never pauses or mails.
type ClockNote string

const (
	NoteNone ClockNote = ""
	// NoteLastGoodAhead: internet time confirms the clock, but the saved last good time is later than it by
	// more than ClockTolerance. The saved value was written under a wrong clock; the caller replaces it.
	NoteLastGoodAhead ClockNote = "last_good_ahead"
	// NoteInternetOff: more than ClockTolerance but at most PauseOffset off internet time. Backups run with no
	// mail (P188); the clock is not confirmed (no purge, no last good saved). Year steps run when the offset
	// cannot change the IST date (clockcheck.Result.DateSafe, #39).
	NoteInternetOff ClockNote = "internet_off"
	// NoteJumpUnconfirmed: the clock jumped and internet time could not confirm it. Not behind last good, so it
	// runs (P166 (6)).
	NoteJumpUnconfirmed ClockNote = "jump_unconfirmed"
)

// ClockVerdict is the result of DecideClock.
type ClockVerdict struct {
	Kind   ClockKind
	Reason ClockReason // set on WRONG
	Note   ClockNote   // set on OK
}

// Pause reports whether the verdict pauses backups (and the scheduler queues nothing, P160).
func (v ClockVerdict) Pause() bool { return v.Kind == ClockWrong }

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// DecideClock applies the verdict table above to f.
func DecideClock(f ClockFacts) ClockVerdict {
	wrong := func(r ClockReason) ClockVerdict { return ClockVerdict{Kind: ClockWrong, Reason: r} }
	switch f.Internet {
	case InternetCertDate:
		return wrong(ReasonCertDate)
	case InternetMeasured:
		off := absDur(f.InternetOffset)
		switch {
		case off > PauseOffset:
			return wrong(ReasonInternetFarOff)
		case off <= ClockTolerance:
			if behindLastGood(f) {
				return ClockVerdict{Kind: ClockOK, Note: NoteLastGoodAhead}
			}
			return ClockVerdict{Kind: ClockOK}
		case behindLastGood(f):
			// Internet time does not vouch for the clock here, so behind last good still pauses.
			return wrong(ReasonBehindLastGood)
		}
		return ClockVerdict{Kind: ClockOK, Note: NoteInternetOff}
	}
	if behindLastGood(f) {
		return wrong(ReasonBehindLastGood)
	}
	if absDur(f.Drift) > ClockTolerance {
		return ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}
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

// Clock episode lifecycle (P164 one mail per episode, P188). Pure: the caller loads the stored episode, gathers
// the facts, takes the verdict, then applies the step and stores Next.
//
// An episode opens on the first WRONG verdict and raises the clock incident once. It ends only on positive
// evidence that the clock is right:
//   - internet time measured and the verdict OK (within 1 hour and not behind last good), or
//   - the episode was opened by "behind last good" and, without internet time, the clock is no longer behind.
//
// Otherwise an OK verdict (for example the internet dropped while the clock was far off) keeps the episode and
// its pause as they were (Held). When the episode ends, the clock incidents are closed (the resolve mail).
//
// The saved last good time is set to Now only on an OK verdict that is not a held episode, not an unconfirmed
// jump and not off internet time, and only when Now is later than the saved value, or when internet time showed
// the saved value is ahead (NoteLastGoodAhead: it was written under a wrong clock, so it is replaced).
//
// The caller re-baselines its drift measurement after every check.

// ClockEpisode is the stored state of the current clock episode. The zero value is "no episode".
type ClockEpisode struct {
	Open   bool        `json:"open"`
	Since  time.Time   `json:"since"`
	Reason ClockReason `json:"reason,omitempty"`
	Mailed bool        `json:"mailed"` // the clock incident was raised
}

// ClockStep is what the caller does after one check.
type ClockStep struct {
	Next         ClockEpisode
	Pause        bool // backups pause and the scheduler queues nothing (P160)
	Held         bool // OK verdict without the evidence that ends the episode: it stays as it was
	Raise        bool // raise the clock incident (AAM-CLK-03)
	Close        bool // close the clock incidents (episode ended, or internet time confirmed the clock)
	SaveLastGood bool // store Facts.Now as the last known good time
}

// NextClockStep applies verdict v, taken on facts f, to the stored episode prev.
func NextClockStep(prev ClockEpisode, f ClockFacts, v ClockVerdict) ClockStep {
	if v.Kind == ClockWrong {
		n := prev
		if !n.Open {
			n = ClockEpisode{Open: true, Since: f.Now}
		}
		n.Reason = v.Reason
		st := ClockStep{Next: n, Pause: true}
		if !prev.Mailed {
			st.Raise, st.Next.Mailed = true, true
		}
		return st
	}
	if prev.Open && !endsEpisode(prev, f) {
		return ClockStep{Next: prev, Pause: true, Held: true}
	}
	st := ClockStep{Close: prev.Open || f.Internet == InternetMeasured}
	if v.Note != NoteJumpUnconfirmed && v.Note != NoteInternetOff &&
		(f.LastGood.IsZero() || f.Now.After(f.LastGood) || v.Note == NoteLastGoodAhead) {
		st.SaveLastGood = true
	}
	return st
}

// endsEpisode reports whether f is positive evidence that the clock is right again (see above). It is called
// only for an OK verdict.
func endsEpisode(prev ClockEpisode, f ClockFacts) bool {
	if f.Internet == InternetMeasured {
		return true
	}
	return prev.Reason == ReasonBehindLastGood && f.Internet != InternetCertDate
}
