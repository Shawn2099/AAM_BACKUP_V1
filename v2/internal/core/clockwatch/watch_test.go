package clockwatch_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/clockwatch"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/schedule"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

var t0 = time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)

// world is the fake machine: a wall clock (the env clock), a running time that only real time advances, and
// internet time = wall - offset (or none when offline).
type world struct {
	t       *testing.T
	env     *tempenv.Env
	mu      sync.Mutex
	mono    time.Duration
	offset  time.Duration
	offline bool
	certErr bool

	measures, roleReads, starts, resyncs int
	roleErr                              error
	dc                                   bool
	resyncFixes                          bool // a resync sets the offset to 0 (and steps the wall clock)
	resyncErr                            error

	raised   []notify.Event
	closes   int
	raiseErr error
}

func newWorld(t *testing.T) *world {
	env := tempenv.New(t, tempenv.Options{Now: t0})
	return &world{t: t, env: env}
}

// pass advances real time: wall and running time together.
func (w *world) pass(d time.Duration) {
	w.mu.Lock()
	w.mono += d
	w.mu.Unlock()
	w.env.Clock.Advance(d)
}

// jump steps the wall clock only (a correction or a fault); the running time does not move.
func (w *world) jump(d time.Duration) {
	w.env.Clock.Set(w.env.Clock.Now().Add(d))
	w.mu.Lock()
	w.offset += d
	w.mu.Unlock()
}

func (w *world) Measure(_ context.Context, _ time.Time) clockcheck.Measurement {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.measures++
	switch {
	case w.certErr:
		return clockcheck.Measurement{State: schedule.InternetCertDate, Err: "x509: certificate has expired or is not yet valid"}
	case w.offline:
		return clockcheck.Measurement{State: schedule.InternetUnreachable, Err: "offline"}
	}
	return clockcheck.Measurement{State: schedule.InternetMeasured, Offset: w.offset}
}

func (w *world) Raise(_ context.Context, ev notify.Event) error {
	if w.raiseErr != nil {
		return w.raiseErr
	}
	w.raised = append(w.raised, ev)
	return nil
}

func (w *world) CloseFor(_ context.Context, target, fy string, classes []string, _ string) ([]string, error) {
	if target != "" || fy != "" || len(classes) != 1 || classes[0] != "clock" {
		w.t.Errorf("CloseFor(%q, %q, %v)", target, fy, classes)
	}
	w.closes++
	return nil, nil
}

func (w *world) codes() []string {
	var out []string
	for _, e := range w.raised {
		out = append(out, e.Code)
	}
	return out
}

// watcher builds the watcher over the world. noRole leaves the role reader unset.
func (w *world) watcher(noRole bool) *clockwatch.Watcher {
	d := clockwatch.Deps{
		Store:   w.env.DB,
		Notify:  w,
		Measure: w,
		Now:     w.env.Clock.Now,
		Mono: func() time.Duration {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.mono
		},
		Sleep: func(_ context.Context, d time.Duration) error { w.pass(d); return nil },
		StartTimeService: func(context.Context) error {
			w.starts++
			return nil
		},
		Resync: func(context.Context) error {
			w.resyncs++
			if w.resyncErr != nil {
				return w.resyncErr
			}
			if w.resyncFixes {
				w.mu.Lock()
				off := w.offset
				w.mu.Unlock()
				w.jump(-off)
			}
			return nil
		},
	}
	if !noRole {
		d.IsDC = func(context.Context) (bool, error) {
			w.roleReads++
			return w.dc, w.roleErr
		}
	}
	return clockwatch.New(d)
}

func check(wt *clockwatch.Watcher, w *world) clockwatch.Outcome {
	return wt.CheckOutcome(context.Background(), w.env.Clock.Now(), time.Time{}, clockcheck.ForBackup)
}

func stateOf(t *testing.T, w *world) string {
	t.Helper()
	v, _, err := w.env.DB.GetSetting(context.Background(), store.KeyClockState)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// P166 (5): on an ordinary machine a clock 2 hours off is synced once; the resync fixes it, the clock is then
// right and nothing is mailed or paused. The resync stepped the clock: that is not a jump for the next tick.
func TestNonDCResyncFixesClock(t *testing.T) {
	w := newWorld(t)
	w.resyncFixes = true
	w.jump(2 * time.Hour)
	wt := w.watcher(false)
	out := check(wt, w)
	if !out.SyncTried || out.SyncFailed || w.starts != 1 || w.resyncs != 1 {
		t.Fatalf("sync: %+v starts=%d resyncs=%d", out, w.starts, w.resyncs)
	}
	if out.Result.Kind != clockcheck.KindOK || out.Step.Pause || len(w.raised) != 0 {
		t.Fatalf("after the resync: %+v raised %v", out.Result, w.codes())
	}
	if strings.Contains(stateOf(t, w), `"open":true`) {
		t.Fatalf("episode left open: %s", stateOf(t, w))
	}
	// Reset of the jump baseline after the resync: the next minute is quiet, no new check, no second resync.
	w.pass(time.Minute)
	before := w.measures
	if wt.Tick(context.Background()) || w.measures != before || w.resyncs != 1 {
		t.Fatalf("tick after a good sync: measures %d->%d resyncs %d", before, w.measures, w.resyncs)
	}
}

// P166 (6): still wrong after the resync: pause, one mail with the skew, and no second resync on later checks.
// The pause holds while the internet is gone, and ends with one close when internet time agrees.
func TestNonDCStillWrongPausesOnce(t *testing.T) {
	w := newWorld(t)
	w.jump(-3 * time.Hour)
	wt := w.watcher(false)
	out := check(wt, w)
	if out.Result.Kind != clockcheck.KindSkewed || !out.Step.Pause || w.resyncs != 1 {
		t.Fatalf("first check: %+v resyncs %d", out.Result, w.resyncs)
	}
	if len(w.raised) != 1 || w.raised[0].Code != faults.CodeCLK03 || !strings.Contains(w.raised[0].Vars["skew"], "3 h 0 min behind") {
		t.Fatalf("raised = %+v", w.raised)
	}
	for i := 0; i < 20; i++ {
		w.pass(time.Minute)
		if !wt.Tick(context.Background()) {
			t.Fatalf("tick %d: not paused", i)
		}
	}
	if w.resyncs != 1 || len(w.raised) != 1 {
		t.Fatalf("over 20 minutes: resyncs %d raised %v", w.resyncs, w.codes())
	}
	// Full checks while paused come every guard.ClockRecheck, not every minute.
	if w.measures > 2+20/int(guard.ClockRecheck/time.Minute)*1+1 {
		t.Errorf("measures = %d over 20 minutes, want about one per %v", w.measures, guard.ClockRecheck)
	}
	// The internet drops: still paused (no evidence the clock is right), no mail.
	w.offline = true
	w.pass(guard.ClockRecheck)
	if !wt.Tick(context.Background()) || len(w.raised) != 1 || w.closes != 0 {
		t.Fatalf("offline while paused: raised %v closes %d", w.codes(), w.closes)
	}
	// Someone fixes the clock and the internet is back: the pause ends, one close (the "clock is back" mail).
	w.offline = false
	w.jump(3 * time.Hour)
	w.pass(guard.ClockRecheck)
	if wt.Tick(context.Background()) {
		t.Fatal("still paused after the clock was fixed")
	}
	if w.closes != 1 || len(w.raised) != 1 || w.resyncs != 1 {
		t.Fatalf("resume: closes %d raised %v resyncs %d", w.closes, w.codes(), w.resyncs)
	}
	if wt.Paused(context.Background()) {
		t.Fatal("Paused after the end of the episode")
	}
}

// P171: on a domain controller, with an unreadable role, or with no role reader, nothing changes the time.
// 30 minutes off: one CLK-04 mail, backups go on (OFF). 2 hours off: paused with CLK-03.
func TestDCNeverChangesTime(t *testing.T) {
	for _, tc := range []struct {
		name    string
		noRole  bool
		dc      bool
		roleErr error
	}{
		{"domain controller", false, true, nil},
		{"role unreadable", false, false, errors.New("WMI down")},
		{"no role reader", true, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.dc, w.roleErr = tc.dc, tc.roleErr
			w.resyncFixes = true
			w.jump(30 * time.Minute)
			wt := w.watcher(tc.noRole)
			out := check(wt, w)
			if out.Result.Kind != clockcheck.KindOff || out.Step.Pause || out.Result.AllowsFYActions() {
				t.Fatalf("30 min off: %+v", out.Result)
			}
			if c := w.codes(); len(c) != 1 || c[0] != faults.CodeCLK04 {
				t.Fatalf("raised %v, want one %s", c, faults.CodeCLK04)
			}
			if ok, _ := guard.PurgeAllowed(string(out.Result.Kind)); ok {
				t.Fatal("purge allowed on a clock off internet time")
			}
			if g := guard.DecideClockGate(string(out.Result.Kind)); !g.Run {
				t.Fatalf("gate %+v, want the backup to run", g)
			}
			// Same episode, a second check: no second mail.
			w.pass(guard.ClockRecheck)
			check(wt, w)
			// Grows past 1 hour: pause, the CLK-03 mail.
			w.jump(2 * time.Hour)
			w.pass(guard.ClockRecheck)
			out = check(wt, w)
			if out.Result.Kind != clockcheck.KindSkewed || !wt.Paused(context.Background()) {
				t.Fatalf("2.5 h off: %+v", out.Result)
			}
			if c := w.codes(); len(c) != 2 || c[1] != faults.CodeCLK03 {
				t.Fatalf("raised %v, want CLK-04 then CLK-03", c)
			}
			// A jump while offline on a DC: runs, never syncs.
			w.offline = true
			w.jump(-2*time.Hour - 30*time.Minute)
			w.pass(time.Minute)
			wt.Tick(context.Background())
			if w.starts != 0 || w.resyncs != 0 {
				t.Fatalf("time service started %d, resynced %d on a domain controller", w.starts, w.resyncs)
			}
		})
	}
}

// P166 (2), (3): a jump against the running time is noticed by the next tick. Offline, a jump forward on an
// ordinary machine gets one resync try and then runs (a jump alone never pauses); the clock going back behind
// the last good time pauses (DC: no resync).
func TestTickJumpAndLastGood(t *testing.T) {
	w := newWorld(t)
	w.offline = true
	wt := w.watcher(false)
	if wt.Tick(context.Background()) {
		t.Fatal("first tick paused")
	}
	w.pass(time.Minute)
	wt.Tick(context.Background()) // saves last good, sets the baseline
	if !strings.Contains(stateOf(t, w), "last_good") {
		t.Fatalf("no last good saved: %s", stateOf(t, w))
	}
	measures := w.measures
	w.jump(time.Hour)
	w.pass(time.Minute)
	if wt.Tick(context.Background()) {
		t.Fatal("a jump forward offline paused")
	}
	if w.measures == measures || w.resyncs != 1 {
		t.Fatalf("jump: measures %d->%d resyncs %d, want a check and one resync", measures, w.measures, w.resyncs)
	}
	// Quiet minutes: the jump is accepted, no new check.
	w.pass(time.Minute)
	wt.Tick(context.Background())
	w.pass(time.Minute)
	m := w.measures
	wt.Tick(context.Background())
	if w.measures != m {
		t.Fatal("quiet tick checked internet time")
	}
	// The clock falls 2 days back (dead battery style, here a step): behind last good, offline. A domain
	// controller pauses at once without a resync.
	w.dc = true
	wt2 := w.watcher(false)
	w.jump(-48 * time.Hour)
	w.pass(time.Minute)
	if !wt2.Tick(context.Background()) {
		t.Fatal("behind last good did not pause")
	}
	if c := w.codes(); len(c) != 1 || c[0] != faults.CodeCLK03 || !strings.Contains(w.raised[0].Vars["skew"], "earlier than the last time") {
		t.Fatalf("raised %+v", w.raised)
	}
	if w.resyncs != 1 {
		t.Fatalf("a domain controller resynced: %d", w.resyncs)
	}
	// Fixed by hand, still offline: the clock is no longer behind, the episode ends (positive evidence).
	w.jump(48 * time.Hour)
	w.pass(guard.ClockRecheck)
	if wt2.Tick(context.Background()) {
		t.Fatal("still paused after the clock was set right")
	}
	if w.closes != 1 {
		t.Fatalf("closes = %d", w.closes)
	}
}

// P121: a certificate-date error is a clock far off: pause with the certificate wording.
func TestCertDatePauses(t *testing.T) {
	w := newWorld(t)
	w.certErr = true
	w.dc = true
	wt := w.watcher(false)
	out := check(wt, w)
	if out.Result.Kind != clockcheck.KindSkewed || out.Result.Verdict != string(schedule.ReasonCertDate) {
		t.Fatalf("%+v", out.Result)
	}
	if len(w.raised) != 1 || !strings.Contains(w.raised[0].Vars["skew"], "certificate") {
		t.Fatalf("raised %+v", w.raised)
	}
}

// A raise that fails is tried again by the next check; once it went out it is not repeated.
func TestRaiseRetriedAfterFailure(t *testing.T) {
	w := newWorld(t)
	w.dc = true
	w.jump(2 * time.Hour)
	w.raiseErr = errors.New("db busy")
	wt := w.watcher(false)
	check(wt, w)
	if len(w.raised) != 0 {
		t.Fatal("raised despite the error")
	}
	w.raiseErr = nil
	w.pass(guard.ClockRecheck)
	check(wt, w)
	w.pass(guard.ClockRecheck)
	check(wt, w)
	if c := w.codes(); len(c) != 1 || c[0] != faults.CodeCLK03 {
		t.Fatalf("raised %v, want one CLK-03 after the retry", c)
	}
}

// Without internet time and nothing wrong the result is UNVERIFIED, which runs backups (P166 (7)); the older
// history rules still feed the year steps.
func TestOfflineUnverifiedRuns(t *testing.T) {
	w := newWorld(t)
	w.offline = true
	wt := w.watcher(false)
	r := wt.Check(context.Background(), t0, t0.Add(-9*24*time.Hour), clockcheck.ForFY)
	if r.Kind != clockcheck.KindUnverified || !r.ForwardSuspect || r.AllowsFYActions() {
		t.Fatalf("%+v, want UNVERIFIED and forward suspect", r)
	}
	if g := guard.DecideClockGate(string(r.Kind)); !g.Run {
		t.Fatalf("gate %+v", g)
	}
	r = wt.Check(context.Background(), t0, t0.Add(time.Hour), clockcheck.ForFY)
	if r.Kind != clockcheck.KindUnverified || !r.HistoryBehind || r.AllowsFYActions() {
		t.Fatalf("%+v, want history behind and no year steps", r)
	}
	if len(w.raised) != 0 || w.resyncs != 0 {
		t.Fatalf("offline nothing wrong: raised %v resyncs %d", w.codes(), w.resyncs)
	}
}

// An unreadable clock state is never "assume fine": the tick reports paused, the run check pauses, and nothing
// is written, raised or closed, so the stored episode is not erased.
func TestUnreadableStateFailsClosed(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if err := w.env.DB.SetSetting(ctx, store.KeyClockState, "{broken"); err != nil {
		t.Fatal(err)
	}
	wt := w.watcher(false)
	if !wt.Tick(ctx) {
		t.Fatal("tick on an unreadable state reported not paused")
	}
	if r := check(wt, w).Result; r.Kind != clockcheck.KindSkewed {
		t.Fatalf("check on an unreadable state = %+v, want SKEWED (paused)", r)
	}
	if got := stateOf(t, w); got != "{broken" {
		t.Fatalf("state overwritten: %q", got)
	}
	if len(w.raised) != 0 || w.closes != 0 {
		t.Fatalf("raised %v closes %d on an unreadable state", w.codes(), w.closes)
	}
}
