package schedule

import (
	"testing"
	"time"
)

func TestDecideClockTable(t *testing.T) {
	now := time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC)
	min := time.Minute
	measured := func(off time.Duration) ClockFacts {
		return ClockFacts{Now: now, Internet: InternetMeasured, InternetOffset: off}
	}
	offline := func(s InternetState) ClockFacts { return ClockFacts{Now: now, Internet: s} }
	with := func(f ClockFacts, mod func(*ClockFacts)) ClockFacts { mod(&f); return f }
	behind := func(f *ClockFacts) { f.LastGood = now.Add(6 * min) }
	jump := func(d time.Duration) func(*ClockFacts) { return func(f *ClockFacts) { f.Drift = d } }
	ok := ClockVerdict{Kind: ClockOK}
	note := func(n ClockNote) ClockVerdict { return ClockVerdict{Kind: ClockOK, Note: n} }
	wrong := func(r ClockReason) ClockVerdict { return ClockVerdict{Kind: ClockWrong, Reason: r} }

	cases := []struct {
		name  string
		facts ClockFacts
		want  ClockVerdict
	}{
		{"internet agrees", measured(30 * time.Second), ok},
		{"internet exactly 5 min ahead", measured(5 * min), ok},
		{"internet exactly 5 min behind", measured(-5 * min), ok},
		{"internet 6 min ahead: runs, no mail (P188)", measured(6 * min), note(NoteInternetOff)},
		{"internet 59 min behind: runs, no mail", measured(-59 * min), note(NoteInternetOff)},
		{"internet exactly 1 h off: runs", measured(time.Hour), note(NoteInternetOff)},
		{"internet 61 min behind: pause", measured(-61 * min), wrong(ReasonInternetFarOff)},
		{"internet 20 h ahead: pause", measured(20 * time.Hour), wrong(ReasonInternetFarOff)},
		{"internet agrees, jump", with(measured(0), jump(3*time.Hour)), ok},
		{"internet agrees, behind last good", with(measured(0), behind), note(NoteLastGoodAhead)},
		{"internet 30 min off and behind last good", with(measured(-30*min), behind), wrong(ReasonBehindLastGood)},
		{"internet far off wins over behind last good", with(measured(90*min), behind), wrong(ReasonInternetFarOff)},
		{"offline, nothing wrong", offline(InternetUnreachable), ok},
		{"internet error, nothing wrong", offline(InternetError), ok},
		{"offline, last good later by exactly 5 min", with(offline(InternetUnreachable), func(f *ClockFacts) { f.LastGood = now.Add(5 * min) }), ok},
		{"offline, last good earlier", with(offline(InternetUnreachable), func(f *ClockFacts) { f.LastGood = now.Add(-48 * time.Hour) }), ok},
		{"offline, behind last good", with(offline(InternetUnreachable), behind), wrong(ReasonBehindLastGood)},
		{"internet error, behind last good", with(offline(InternetError), behind), wrong(ReasonBehindLastGood)},
		{"offline, behind last good and jump", with(with(offline(InternetUnreachable), behind), jump(-time.Hour)), wrong(ReasonBehindLastGood)},
		{"offline, jump forward", with(offline(InternetUnreachable), jump(6*min)), note(NoteJumpUnconfirmed)},
		{"offline, jump backward", with(offline(InternetUnreachable), jump(-6*min)), note(NoteJumpUnconfirmed)},
		{"offline, jump exactly 5 min", with(offline(InternetUnreachable), jump(5*min)), ok},
		// P121: a certificate-date error is evidence of a clock far off, not "cannot check".
		{"certificate date error", offline(InternetCertDate), wrong(ReasonCertDate)},
		{"certificate date error wins over last good and jump", with(with(offline(InternetCertDate), behind), jump(time.Hour)), wrong(ReasonCertDate)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DecideClock(c.facts); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestDecideClockInvariants walks combinations of facts and checks the rules that hold everywhere.
func TestDecideClockInvariants(t *testing.T) {
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	lastGoods := []time.Time{{}, now.Add(-time.Hour), now.Add(5 * time.Minute), now.Add(5*time.Minute + time.Second), now.Add(30 * 24 * time.Hour)}
	drifts := []time.Duration{0, 5 * time.Minute, -5*time.Minute - time.Second, 2 * time.Hour}
	states := []InternetState{InternetUnreachable, InternetError, InternetMeasured, InternetCertDate}
	offsets := []time.Duration{0, -5 * time.Minute, 5*time.Minute + time.Second, -time.Hour, time.Hour + time.Second, 48 * time.Hour}
	n := 0
	for _, lg := range lastGoods {
		for _, d := range drifts {
			for _, s := range states {
				for _, off := range offsets {
					f := ClockFacts{Now: now, LastGood: lg, Drift: d, Internet: s, InternetOffset: off}
					v := DecideClock(f)
					n++
					far := s == InternetCertDate || (s == InternetMeasured && absDur(off) > PauseOffset)
					confirmed := s == InternetMeasured && absDur(off) <= ClockTolerance
					behind := lg.Sub(now) > ClockTolerance
					switch {
					case v.Kind == ClockWrong && v.Reason == ReasonNone:
						t.Errorf("WRONG without reason: %+v", f)
					case v.Kind == ClockOK && v.Reason != ReasonNone:
						t.Errorf("OK with reason: %+v -> %+v", f, v)
					case far && v.Kind != ClockWrong:
						t.Errorf("far off did not pause: %+v -> %+v", f, v)
					case behind && !confirmed && v.Kind != ClockWrong:
						t.Errorf("behind last good without internet confirmation did not pause: %+v -> %+v", f, v)
					case !far && !(behind && !confirmed) && v.Kind == ClockWrong:
						t.Errorf("paused without cause: %+v -> %+v", f, v)
					}
					if s == InternetError {
						g := f
						g.Internet = InternetUnreachable
						if w := DecideClock(g); w != v {
							t.Errorf("error %+v != unreachable %+v for %+v", v, w, f)
						}
					}
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no combinations walked")
	}
}

// A clock ahead but below the pause limit keeps writing rows; those rows must still count after the clock is
// corrected, so the pause limit may not exceed the clock-ahead tolerance.
func TestPauseOffsetWithinFutureTolerance(t *testing.T) {
	if PauseOffset > FutureTolerance {
		t.Fatalf("PauseOffset %v > FutureTolerance %v", PauseOffset, FutureTolerance)
	}
	if ClockTolerance >= PauseOffset {
		t.Fatalf("ClockTolerance %v >= PauseOffset %v", ClockTolerance, PauseOffset)
	}
}
