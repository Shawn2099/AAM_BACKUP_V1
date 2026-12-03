package schedule

import (
	"testing"
	"time"
)

// TestNextClockStepTable covers the episode lifecycle (P164 one mail per episode, P166, P171).
func TestNextClockStepTable(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	since := now.Add(-time.Hour)
	measured := ClockFacts{Now: now, Internet: InternetMeasured}
	offline := ClockFacts{Now: now, Internet: InternetUnreachable}
	certDate := ClockFacts{Now: now, Internet: InternetCertDate}
	withLG := func(f ClockFacts, lg time.Time) ClockFacts { f.LastGood = lg; return f }
	tried := func(f ClockFacts, ok bool) ClockFacts { f.SyncTried, f.SyncOK = true, ok; return f }

	okV := ClockVerdict{Kind: ClockOK}
	pauseV := func(r ClockReason) ClockVerdict {
		return ClockVerdict{Kind: ClockWrong, Reason: r, Pause: true, Mail: true}
	}
	offV := ClockVerdict{Kind: ClockWrong, Reason: ReasonInternetOff, Mail: true}
	tryV := func(r ClockReason) ClockVerdict { return ClockVerdict{Kind: ClockTrySync, Reason: r} }

	pausedEp := func(r ClockReason) ClockEpisode {
		return ClockEpisode{Open: true, Since: since, Reason: r, Wrong: true, Pause: true, SyncTried: true, MailedPause: true}
	}
	offEp := ClockEpisode{Open: true, Since: since, Reason: ReasonInternetOff, Wrong: true, MailedOff: true}
	doubtEp := ClockEpisode{Open: true, Since: since, Reason: ReasonJump, SyncTried: true, SyncOK: true}

	cases := []struct {
		name string
		prev ClockEpisode
		f    ClockFacts
		v    ClockVerdict
		want ClockStep
	}{
		{"quiet OK saves last good", ClockEpisode{}, offline, okV, ClockStep{SaveLastGood: true}},
		{"quiet OK with internet closes stale incidents", ClockEpisode{}, measured, okV, ClockStep{Close: true, SaveLastGood: true}},
		{"OK at an earlier clock than last good keeps it", ClockEpisode{}, withLG(offline, now.Add(time.Minute)), okV, ClockStep{}},
		{"OK at exactly last good keeps it", ClockEpisode{}, withLG(offline, now), okV, ClockStep{}},
		{"last good ahead is replaced", ClockEpisode{}, withLG(measured, now.Add(time.Hour)),
			ClockVerdict{Kind: ClockOK, Note: NoteLastGoodAhead}, ClockStep{Close: true, SaveLastGood: true}},
		{"unconfirmed jump does not save last good", ClockEpisode{}, offline,
			ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}, ClockStep{}},
		{"first doubt opens an episode", ClockEpisode{}, offline, tryV(ReasonJump),
			ClockStep{Next: ClockEpisode{Open: true, Since: now, Reason: ReasonJump}}},
		{"first pause mails once", ClockEpisode{}, tried(measured, true), pauseV(ReasonInternetFarOff),
			ClockStep{Next: ClockEpisode{Open: true, Since: now, Reason: ReasonInternetFarOff, Wrong: true, Pause: true,
				SyncTried: true, SyncOK: true, MailedPause: true}, Pause: true, RaisePause: true}},
		{"pause continues without a second mail", pausedEp(ReasonInternetFarOff), tried(measured, true), pauseV(ReasonInternetFarOff),
			ClockStep{Next: ClockEpisode{Open: true, Since: since, Reason: ReasonInternetFarOff, Wrong: true, Pause: true,
				SyncTried: true, SyncOK: true, MailedPause: true}, Pause: true}},
		{"DC off mails once, no pause", ClockEpisode{}, measured, offV,
			ClockStep{Next: ClockEpisode{Open: true, Since: now, Reason: ReasonInternetOff, Wrong: true, MailedOff: true}, RaiseOff: true}},
		{"DC off continues silently", offEp, measured, offV, ClockStep{Next: offEp}},
		{"DC off escalates to pause: the pause mail", offEp, measured, pauseV(ReasonInternetFarOff),
			ClockStep{Next: ClockEpisode{Open: true, Since: since, Reason: ReasonInternetFarOff, Wrong: true, Pause: true,
				MailedOff: true, MailedPause: true}, Pause: true, RaisePause: true}},
		{"DC pause steps down to off: no mail",
			ClockEpisode{Open: true, Since: since, Reason: ReasonInternetFarOff, Wrong: true, Pause: true, MailedPause: true},
			measured, offV,
			ClockStep{Next: ClockEpisode{Open: true, Since: since, Reason: ReasonInternetOff, Wrong: true, MailedPause: true}}},
		{"paused, internet agrees: ends and closes", pausedEp(ReasonInternetFarOff), measured, okV,
			ClockStep{Close: true, SaveLastGood: true}},
		{"paused, internet drops: held", pausedEp(ReasonInternetFarOff), offline, okV,
			ClockStep{Next: pausedEp(ReasonInternetFarOff), Pause: true, Held: true}},
		{"DC off, internet drops: held without pause", offEp, offline, okV, ClockStep{Next: offEp, Held: true}},
		{"behind last good, fixed by hand offline: ends", pausedEp(ReasonBehindLastGood), offline, okV,
			ClockStep{Close: true, SaveLastGood: true}},
		{"cert date pause, internet error: held", pausedEp(ReasonCertDate), ClockFacts{Now: now, Internet: InternetError}, okV,
			ClockStep{Next: pausedEp(ReasonCertDate), Pause: true, Held: true}},
		{"cert date pause continues", pausedEp(ReasonCertDate), tried(certDate, true), pauseV(ReasonCertDate),
			ClockStep{Next: ClockEpisode{Open: true, Since: since, Reason: ReasonCertDate, Wrong: true, Pause: true,
				SyncTried: true, SyncOK: true, MailedPause: true}, Pause: true}},
		{"doubt ends on any OK", doubtEp, offline, ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}, ClockStep{}},
		{"doubt ends on OK with internet", doubtEp, measured, okV, ClockStep{Close: true, SaveLastGood: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NextClockStep(c.prev, c.f, c.v); got != c.want {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// TestClockEpisodeOneSyncOneMail runs a lasting condition through many checks, feeding each step's episode into
// the next check as the caller does: at most one resync and one pause mail per episode, also across a flap of
// the internet, and a new episode may sync again.
func TestClockEpisodeOneSyncOneMail(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	for _, dc := range []bool{false, true} {
		var ep ClockEpisode
		syncs, mails := 0, 0
		for i := 0; i < 50; i++ {
			f := ClockFacts{Now: now.Add(time.Duration(i) * time.Minute), Internet: InternetMeasured, InternetOffset: 3 * time.Hour,
				DomainController: dc, SyncTried: ep.SyncTried, SyncOK: ep.SyncOK}
			v := DecideClock(f)
			if v.Kind == ClockTrySync {
				syncs++
				f.SyncTried, f.SyncOK = true, true
				v = DecideClock(f)
			}
			st := NextClockStep(ep, f, v)
			if st.RaisePause || st.RaiseOff {
				mails++
			}
			if !st.Pause {
				t.Fatalf("dc=%v check %d: not paused: %+v", dc, i, st)
			}
			ep = st.Next
		}
		wantSyncs := 1
		if dc {
			wantSyncs = 0
		}
		if syncs != wantSyncs || mails != 1 {
			t.Errorf("dc=%v: syncs=%d mails=%d, want %d and 1", dc, syncs, mails, wantSyncs)
		}
		// Flap: the internet drops, then the clock is still off when it returns: no new mail, no new sync.
		f := ClockFacts{Now: now.Add(time.Hour), Internet: InternetUnreachable, DomainController: dc, SyncTried: ep.SyncTried}
		st := NextClockStep(ep, f, DecideClock(f))
		if !st.Held || !st.Pause || st.Close {
			t.Fatalf("dc=%v: internet drop: %+v", dc, st)
		}
		ep = st.Next
		f = ClockFacts{Now: now.Add(2 * time.Hour), Internet: InternetMeasured, InternetOffset: 3 * time.Hour,
			DomainController: dc, SyncTried: ep.SyncTried, SyncOK: ep.SyncOK}
		v := DecideClock(f)
		if v.Kind == ClockTrySync {
			t.Fatalf("dc=%v: second sync in one episode", dc)
		}
		st = NextClockStep(ep, f, v)
		if st.RaisePause || st.RaiseOff {
			t.Errorf("dc=%v: second mail after a flap: %+v", dc, st)
		}
		// The clock is right: the episode ends, the incidents close, and the sync flag is gone.
		f = ClockFacts{Now: now.Add(3 * time.Hour), Internet: InternetMeasured, DomainController: dc, SyncTried: st.Next.SyncTried}
		st = NextClockStep(st.Next, f, DecideClock(f))
		if !st.Close || st.Pause || st.Next.Open || st.Next.SyncTried {
			t.Errorf("dc=%v: end of episode: %+v", dc, st)
		}
	}
}
