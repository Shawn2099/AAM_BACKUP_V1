package schedule

import (
	"testing"
	"time"
)

// TestNextClockStepTable covers the episode lifecycle (P164 one mail per episode, P188).
func TestNextClockStepTable(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	since := now.Add(-time.Hour)
	measured := ClockFacts{Now: now, Internet: InternetMeasured}
	offline := ClockFacts{Now: now, Internet: InternetUnreachable}
	withLG := func(f ClockFacts, lg time.Time) ClockFacts { f.LastGood = lg; return f }

	okV := ClockVerdict{Kind: ClockOK}
	wrongV := func(r ClockReason) ClockVerdict { return ClockVerdict{Kind: ClockWrong, Reason: r} }
	paused := func(r ClockReason) ClockEpisode {
		return ClockEpisode{Open: true, Since: since, Reason: r, Mailed: true}
	}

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
		{"last good ahead is replaced", ClockEpisode{}, withLG(measured, now.Add(time.Hour)),
			ClockVerdict{Kind: ClockOK, Note: NoteLastGoodAhead}, ClockStep{Close: true, SaveLastGood: true}},
		{"unconfirmed jump does not save last good", ClockEpisode{}, offline,
			ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}, ClockStep{}},
		{"5 to 59 min off: runs, no mail, no last good", ClockEpisode{}, measured,
			ClockVerdict{Kind: ClockOK, Note: NoteInternetOff}, ClockStep{Close: true}},
		{"behind last good: pause and mail once", ClockEpisode{}, offline, wrongV(ReasonBehindLastGood),
			ClockStep{Next: ClockEpisode{Open: true, Since: now, Reason: ReasonBehindLastGood, Mailed: true}, Pause: true, Raise: true}},
		{"more than 1 h off: pause and mail once", ClockEpisode{}, measured, wrongV(ReasonInternetFarOff),
			ClockStep{Next: ClockEpisode{Open: true, Since: now, Reason: ReasonInternetFarOff, Mailed: true}, Pause: true, Raise: true}},
		{"pause continues without a second mail", paused(ReasonInternetFarOff), measured, wrongV(ReasonInternetFarOff),
			ClockStep{Next: paused(ReasonInternetFarOff), Pause: true}},
		{"reason changes, no second mail", paused(ReasonInternetFarOff), offline, wrongV(ReasonBehindLastGood),
			ClockStep{Next: paused(ReasonBehindLastGood), Pause: true}},
		{"internet agrees: ends and closes", paused(ReasonInternetFarOff), measured, okV, ClockStep{Close: true, SaveLastGood: true}},
		{"back within 1 h: ends, no last good", paused(ReasonInternetFarOff), measured,
			ClockVerdict{Kind: ClockOK, Note: NoteInternetOff}, ClockStep{Close: true}},
		{"internet drops: held", paused(ReasonInternetFarOff), offline, okV,
			ClockStep{Next: paused(ReasonInternetFarOff), Pause: true, Held: true}},
		{"behind last good, fixed by hand offline: ends", paused(ReasonBehindLastGood), offline, okV,
			ClockStep{Close: true, SaveLastGood: true}},
		{"cert date, internet error: held", paused(ReasonCertDate), ClockFacts{Now: now, Internet: InternetError}, okV,
			ClockStep{Next: paused(ReasonCertDate), Pause: true, Held: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NextClockStep(c.prev, c.f, c.v); got != c.want {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// TestClockEpisodeOneMail runs a lasting far-off clock through many checks, feeding each step's episode into the
// next as the caller does: one mail per episode, also across a flap of the internet; the episode ends when
// internet time agrees.
func TestClockEpisodeOneMail(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	var ep ClockEpisode
	mails := 0
	step := func(f ClockFacts) ClockStep {
		st := NextClockStep(ep, f, DecideClock(f))
		if st.Raise {
			mails++
		}
		ep = st.Next
		return st
	}
	for i := 0; i < 50; i++ {
		if st := step(ClockFacts{Now: now.Add(time.Duration(i) * time.Minute), Internet: InternetMeasured, InternetOffset: 3 * time.Hour}); !st.Pause {
			t.Fatalf("check %d: not paused: %+v", i, st)
		}
	}
	if st := step(ClockFacts{Now: now.Add(time.Hour), Internet: InternetUnreachable}); !st.Held || !st.Pause || st.Close {
		t.Fatalf("internet drop: %+v", st)
	}
	step(ClockFacts{Now: now.Add(2 * time.Hour), Internet: InternetMeasured, InternetOffset: 3 * time.Hour})
	if mails != 1 {
		t.Fatalf("mails = %d, want 1", mails)
	}
	if st := step(ClockFacts{Now: now.Add(3 * time.Hour), Internet: InternetMeasured}); !st.Close || st.Pause || ep.Open {
		t.Fatalf("end of episode: %+v", st)
	}
}
