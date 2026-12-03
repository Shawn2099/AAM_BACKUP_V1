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
	tried := func(ok bool) func(*ClockFacts) {
		return func(f *ClockFacts) { f.SyncTried, f.SyncOK = true, ok }
	}
	ok := ClockVerdict{Kind: ClockOK}
	try := func(r ClockReason) ClockVerdict { return ClockVerdict{Kind: ClockTrySync, Reason: r} }
	wrong := func(r ClockReason, n ClockNote) ClockVerdict {
		return ClockVerdict{Kind: ClockWrong, Reason: r, Note: n, Pause: true, Mail: true}
	}
	mailOnly := func(r ClockReason) ClockVerdict { return ClockVerdict{Kind: ClockWrong, Reason: r, Mail: true} }

	cases := []struct {
		name  string
		facts ClockFacts
		nonDC ClockVerdict
		dc    ClockVerdict
	}{
		{"internet agrees", measured(30 * time.Second), ok, ok},
		{"internet exactly 5 min ahead", measured(5 * min), ok, ok},
		{"internet exactly 5 min behind", measured(-5 * min), ok, ok},
		{"internet 6 min ahead", measured(6 * min), try(ReasonInternetOff), mailOnly(ReasonInternetOff)},
		{"internet 6 min behind", measured(-6 * min), try(ReasonInternetOff), mailOnly(ReasonInternetOff)},
		{"internet exactly 1 h off", measured(time.Hour), try(ReasonInternetOff), mailOnly(ReasonInternetOff)},
		{"internet 61 min behind", measured(-61 * min), try(ReasonInternetFarOff), wrong(ReasonInternetFarOff, "")},
		{"internet 20 h ahead", measured(20 * time.Hour), try(ReasonInternetFarOff), wrong(ReasonInternetFarOff, "")},
		{"internet 6 min off after good sync", with(measured(6*min), tried(true)), wrong(ReasonInternetOff, ""), mailOnly(ReasonInternetOff)},
		{"internet 6 min off after failed sync", with(measured(6*min), tried(false)), wrong(ReasonInternetOff, NoteSyncFailed), mailOnly(ReasonInternetOff)},
		{"internet 2 h off after sync", with(measured(2*time.Hour), tried(true)), wrong(ReasonInternetFarOff, ""), wrong(ReasonInternetFarOff, "")},
		{"internet agrees after sync", with(measured(time.Second), tried(true)), ok, ok},
		{"internet agrees, jump", with(measured(0), jump(3*time.Hour)), ok, ok},
		{"internet agrees, behind last good", with(measured(0), behind),
			ClockVerdict{Kind: ClockOK, Note: NoteLastGoodAhead}, ClockVerdict{Kind: ClockOK, Note: NoteLastGoodAhead}},
		{"internet 30 min off and behind last good", with(measured(-30*min), behind), try(ReasonInternetOff), wrong(ReasonBehindLastGood, "")},
		{"internet off wins over behind last good", with(measured(90*min), behind), try(ReasonInternetFarOff), wrong(ReasonInternetFarOff, "")},
		{"offline, nothing wrong", offline(InternetUnreachable), ok, ok},
		{"internet error, nothing wrong", offline(InternetError), ok, ok},
		{"offline, no last good saved", with(offline(InternetUnreachable), func(f *ClockFacts) { f.LastGood = time.Time{} }), ok, ok},
		{"offline, last good later by exactly 5 min", with(offline(InternetUnreachable), func(f *ClockFacts) { f.LastGood = now.Add(5 * min) }), ok, ok},
		{"offline, last good earlier", with(offline(InternetUnreachable), func(f *ClockFacts) { f.LastGood = now.Add(-48 * time.Hour) }), ok, ok},
		{"offline, behind last good", with(offline(InternetUnreachable), behind), try(ReasonBehindLastGood), wrong(ReasonBehindLastGood, "")},
		{"internet error, behind last good", with(offline(InternetError), behind), try(ReasonBehindLastGood), wrong(ReasonBehindLastGood, "")},
		{"offline, behind last good after good sync", with(with(offline(InternetUnreachable), behind), tried(true)), wrong(ReasonBehindLastGood, ""), wrong(ReasonBehindLastGood, "")},
		{"offline, behind last good after failed sync", with(with(offline(InternetUnreachable), behind), tried(false)), wrong(ReasonBehindLastGood, NoteSyncFailed), wrong(ReasonBehindLastGood, "")},
		{"offline, behind last good and jump", with(with(offline(InternetUnreachable), behind), jump(-time.Hour)), try(ReasonBehindLastGood), wrong(ReasonBehindLastGood, "")},
		{"offline, jump forward", with(offline(InternetUnreachable), jump(6*min)), try(ReasonJump), ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}},
		{"offline, jump backward", with(offline(InternetUnreachable), jump(-6*min)), try(ReasonJump), ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}},
		{"offline, jump exactly 5 min", with(offline(InternetUnreachable), jump(5*min)), ok, ok},
		{"offline, jump after sync", with(with(offline(InternetUnreachable), jump(time.Hour)), tried(false)),
			ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}, ClockVerdict{Kind: ClockOK, Note: NoteJumpUnconfirmed}},
		{"offline, nothing wrong after sync", with(offline(InternetUnreachable), tried(false)), ok, ok},
		// P121: a certificate-date error is evidence of a clock far off, not "cannot check".
		{"certificate date error", offline(InternetCertDate), try(ReasonCertDate), wrong(ReasonCertDate, "")},
		{"certificate date error after good sync", with(offline(InternetCertDate), tried(true)), wrong(ReasonCertDate, ""), wrong(ReasonCertDate, "")},
		{"certificate date error after failed sync", with(offline(InternetCertDate), tried(false)), wrong(ReasonCertDate, NoteSyncFailed), wrong(ReasonCertDate, "")},
		{"certificate date error wins over last good and jump", with(with(offline(InternetCertDate), behind), jump(time.Hour)), try(ReasonCertDate), wrong(ReasonCertDate, "")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.facts
			f.DomainController = false
			if got := DecideClock(f); got != c.nonDC {
				t.Errorf("non-DC: got %+v, want %+v", got, c.nonDC)
			}
			f.DomainController = true
			if got := DecideClock(f); got != c.dc {
				t.Errorf("DC: got %+v, want %+v", got, c.dc)
			}
		})
	}
}

// TestDecideClockInvariants walks every combination of facts and checks the rules that hold everywhere.
func TestDecideClockInvariants(t *testing.T) {
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	lastGoods := []time.Time{{}, now.Add(-time.Hour), now.Add(5 * time.Minute), now.Add(5*time.Minute + time.Second), now.Add(30 * 24 * time.Hour)}
	drifts := []time.Duration{0, 5 * time.Minute, -5*time.Minute - time.Second, 2 * time.Hour}
	states := []InternetState{InternetUnreachable, InternetError, InternetMeasured}
	offsets := []time.Duration{0, -5 * time.Minute, 5*time.Minute + time.Second, -time.Hour, time.Hour + time.Second, 48 * time.Hour}
	bools := []bool{false, true}
	n := 0
	for _, lg := range lastGoods {
		for _, d := range drifts {
			for _, s := range states {
				for _, off := range offsets {
					for _, dc := range bools {
						for _, tried := range bools {
							for _, syncOK := range bools {
								f := ClockFacts{Now: now, LastGood: lg, Drift: d, Internet: s, InternetOffset: off,
									DomainController: dc, SyncTried: tried, SyncOK: syncOK}
								v := DecideClock(f)
								n++
								switch {
								case dc && v.Kind == ClockTrySync:
									t.Errorf("DC got TrySync: %+v", f)
								case tried && v.Kind == ClockTrySync:
									t.Errorf("TrySync after a sync was tried: %+v", f)
								case v.Kind != ClockWrong && (v.Pause || v.Mail):
									t.Errorf("%s carries pause or mail: %+v -> %+v", v.Kind, f, v)
								case v.Pause && !v.Mail:
									t.Errorf("pause without mail: %+v -> %+v", f, v)
								case v.Kind == ClockWrong && v.Reason == ReasonNone:
									t.Errorf("WRONG without reason: %+v", f)
								case v.Kind == ClockTrySync && v.Reason == ReasonNone:
									t.Errorf("TRY_SYNC without reason: %+v", f)
								case v.Kind == ClockOK && v.Reason != ReasonNone:
									t.Errorf("OK with reason: %+v -> %+v", f, v)
								case s != InternetMeasured && v.Kind == ClockWrong && v.Reason != ReasonBehindLastGood:
									t.Errorf("offline WRONG for %s: %+v", v.Reason, f)
								case dc && lg.Sub(now) > ClockTolerance && !(s == InternetMeasured && absDur(off) <= ClockTolerance) && !v.Pause:
									t.Errorf("DC behind last good without internet confirmation did not pause: %+v -> %+v", f, v)
								case !dc && v.Kind == ClockWrong && !v.Pause:
									t.Errorf("non-DC WRONG without pause: %+v", f)
								}
								// The same facts with internet error and unreachable decide alike.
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
			}
		}
	}
	if n == 0 {
		t.Fatal("no combinations walked")
	}
}

// A DC whose clock is ahead but below its pause limit keeps writing rows; those rows must still count after
// the clock is corrected, so the DC pause limit may not exceed the clock-ahead tolerance.
func TestDCPauseOffsetWithinFutureTolerance(t *testing.T) {
	if DCPauseOffset > FutureTolerance {
		t.Fatalf("DCPauseOffset %v > FutureTolerance %v", DCPauseOffset, FutureTolerance)
	}
	if ClockTolerance >= DCPauseOffset {
		t.Fatalf("ClockTolerance %v >= DCPauseOffset %v", ClockTolerance, DCPauseOffset)
	}
}
