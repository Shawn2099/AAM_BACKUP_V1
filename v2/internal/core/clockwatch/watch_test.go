package clockwatch_test

import (
	"context"
	"encoding/json"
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

	measures int
	raised   []notify.Event
	closes   int
	raiseErr error
}

func newWorld(t *testing.T) *world {
	return &world{t: t, env: tempenv.New(t, tempenv.Options{Now: t0})}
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

func (w *world) Measure(context.Context, time.Time) clockcheck.Measurement {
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

func (w *world) watcher() *clockwatch.Watcher {
	return clockwatch.New(clockwatch.Deps{
		Store:   w.env.DB,
		Notify:  w,
		Measure: w,
		Now:     w.env.Clock.Now,
		Mono: func() time.Duration {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.mono
		},
	})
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

// P188: more than 1 hour off internet time pauses with one mail carrying the skew; later checks mail nothing,
// also while the internet is gone (the pause holds); when internet time agrees the pause ends with one close.
func TestFarOffPausesOnceAndResumes(t *testing.T) {
	w := newWorld(t)
	w.jump(-3 * time.Hour)
	wt := w.watcher()
	out := check(wt, w)
	if out.Result.Kind != clockcheck.KindSkewed || !out.Step.Pause {
		t.Fatalf("first check: %+v", out.Result)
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
	if len(w.raised) != 1 {
		t.Fatalf("over 20 minutes: raised %v", w.codes())
	}
	// Full checks while paused come every guard.ClockRecheck, not every minute.
	if want := 1 + 20/int(guard.ClockRecheck/time.Minute); w.measures > want {
		t.Errorf("measures = %d over 20 minutes, want at most %d", w.measures, want)
	}
	// The internet drops: still paused (no evidence the clock is right), no mail.
	w.offline = true
	w.pass(guard.ClockRecheck)
	if !wt.Tick(context.Background()) || len(w.raised) != 1 || w.closes != 0 {
		t.Fatalf("offline while paused: raised %v closes %d", w.codes(), w.closes)
	}
	// Someone fixes the clock and the internet is back: the pause ends, one close (the resolve mail).
	w.offline = false
	w.jump(3 * time.Hour)
	w.pass(guard.ClockRecheck)
	if wt.Tick(context.Background()) {
		t.Fatal("still paused after the clock was fixed")
	}
	if w.closes != 1 || len(w.raised) != 1 || wt.Paused(context.Background()) {
		t.Fatalf("resume: closes %d raised %v", w.closes, w.codes())
	}
}

// P188: 5 to 59 minutes off internet time: no mail, backups run (OFF), but it is not a confirmed clock (no purge)
// and the last good time is not moved to the off clock. Year steps run when the IST date is right (#39).
func TestOffBelowOneHourRunsWithoutMail(t *testing.T) {
	for _, d := range []time.Duration{6 * time.Minute, 30 * time.Minute, -59 * time.Minute} {
		w := newWorld(t)
		w.jump(d)
		wt := w.watcher()
		out := check(wt, w)
		if out.Result.Kind != clockcheck.KindOff || out.Step.Pause || len(w.raised) != 0 {
			t.Fatalf("%v off: %+v raised %v", d, out.Result, w.codes())
		}
		if g := guard.DecideClockGate(string(out.Result.Kind)); !g.Run {
			t.Fatalf("%v off: gate %+v, want the backup to run", d, g)
		}
		if ok, _ := guard.PurgeAllowed(string(out.Result.Kind)); ok {
			t.Fatalf("%v off: purge allowed", d)
		}
		// #39: the year steps run when the offset cannot change the IST date (here 04:30 IST, so it never does).
		if !out.Result.DateSafe || !out.Result.AllowsFYActions() || !out.Result.AllowsDeadlineAction() {
			t.Fatalf("%v off: year steps refused on the same IST date: %+v", d, out.Result)
		}
		if strings.Contains(stateOf(t, w), "\"last_good\":\"2026") {
			t.Fatalf("%v off: last good saved from an unconfirmed clock: %s", d, stateOf(t, w))
		}
	}
}

// P166 (2), (3), P188: the clock going back behind the last good time pauses with one mail, also offline; a jump
// alone (forward, offline) never pauses; a hand fix offline ends a "behind last good" pause.
func TestTickJumpAndLastGood(t *testing.T) {
	w := newWorld(t)
	w.offline = true
	wt := w.watcher()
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
	if w.measures == measures {
		t.Fatal("a jump did not start a full check")
	}
	w.pass(time.Minute)
	wt.Tick(context.Background())
	w.pass(time.Minute)
	m := w.measures
	wt.Tick(context.Background())
	if w.measures != m {
		t.Fatal("quiet tick checked internet time")
	}
	// The clock falls 2 days back: behind last good, offline: pause and one mail.
	w.jump(-48 * time.Hour)
	w.pass(time.Minute)
	if !wt.Tick(context.Background()) {
		t.Fatal("behind last good did not pause")
	}
	w.pass(guard.ClockRecheck)
	wt.Tick(context.Background())
	if c := w.codes(); len(c) != 1 || c[0] != faults.CodeCLK03 || !strings.Contains(w.raised[0].Vars["skew"], "earlier than the last time") {
		t.Fatalf("raised %+v", w.raised)
	}
	// Fixed by hand, still offline: the clock is no longer behind, the episode ends (positive evidence).
	w.jump(48 * time.Hour)
	w.pass(guard.ClockRecheck)
	if wt.Tick(context.Background()) {
		t.Fatal("still paused after the clock was set right")
	}
	if w.closes != 1 || len(w.raised) != 1 {
		t.Fatalf("closes = %d raised %v", w.closes, w.codes())
	}
}

// P121: a certificate-date error is a clock far off: pause with the certificate wording.
func TestCertDatePauses(t *testing.T) {
	w := newWorld(t)
	w.certErr = true
	wt := w.watcher()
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
	w.jump(2 * time.Hour)
	w.raiseErr = errors.New("db busy")
	wt := w.watcher()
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
	wt := w.watcher()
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
	if len(w.raised) != 0 {
		t.Fatalf("offline nothing wrong: raised %v", w.codes())
	}
}

// A clock state that cannot be read from the store is never "assume fine": the tick reports paused, the run
// check pauses, and nothing is written, raised or closed, so the stored episode is not erased.
func TestUnreadableStateFailsClosed(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	wt := w.watcher()
	_ = w.env.DB.Close() // every read now fails
	if !wt.Tick(ctx) {
		t.Fatal("tick on an unreadable state reported not paused")
	}
	if r := check(wt, w).Result; r.Kind != clockcheck.KindSkewed {
		t.Fatalf("check on an unreadable state = %+v, want SKEWED (paused)", r)
	}
	if len(w.raised) != 0 || w.closes != 0 {
		t.Fatalf("raised %v closes %d on an unreadable state", w.codes(), w.closes)
	}
}

// R2-6: a stored clock_state that does not parse is reset to the zero state, so backups are not paused for
// ever; the next tick writes a valid state.
func TestR2_6_CorruptStateResets(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if err := w.env.DB.SetSetting(ctx, store.KeyClockState, "{broken"); err != nil {
		t.Fatal(err)
	}
	wt := w.watcher()
	if wt.Tick(ctx) {
		t.Fatal("tick on a corrupt state still pauses")
	}
	if got := stateOf(t, w); got == "{broken" || !strings.Contains(got, "last_good") {
		t.Fatalf("state not replaced by a valid one: %q", got)
	}
	if r := check(wt, w).Result; r.Kind == clockcheck.KindSkewed {
		t.Fatalf("run check still pauses after the reset: %+v", r)
	}
	if len(w.raised) != 0 {
		t.Fatalf("raised %v", w.codes())
	}
}

// R2-2: an unconfirmed forward jump must not become the saved last good time one tick later. After the clock is
// corrected offline, the clock is behind the jumped time but not behind the real last good time: no pause.
func TestR2_2_UnconfirmedJumpNotSavedAsLastGood(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.offline = true
	wt := w.watcher()
	wt.Tick(ctx)
	w.pass(time.Minute)
	wt.Tick(ctx) // last good = real time
	good := stateOf(t, w)
	w.jump(6 * 24 * time.Hour)
	w.pass(time.Minute)
	if wt.Tick(ctx) {
		t.Fatal("unconfirmed jump paused")
	}
	for i := 0; i < 3; i++ {
		w.pass(time.Minute)
		wt.Tick(ctx)
	}
	if got := stateOf(t, w); !strings.Contains(got, `"last_good":`) || lastGoodOf(t, got) != lastGoodOf(t, good) {
		t.Fatalf("last good moved to the jumped time: before %s, after %s", good, got)
	}
	// A run-start check (offline, drift now re-based) must not store the jumped time either.
	if r := check(wt, w).Result; r.Kind == clockcheck.KindSkewed {
		t.Fatalf("run check paused: %+v", r)
	}
	if got := stateOf(t, w); lastGoodOf(t, got) != lastGoodOf(t, good) {
		t.Fatalf("run-start check moved last good to the jumped time: %s", got)
	}
	// Corrected offline: not behind the real last good time, so nothing pauses.
	w.jump(-6 * 24 * time.Hour)
	w.pass(time.Minute)
	if wt.Tick(ctx) {
		t.Fatal("paused after an offline correction of an unconfirmed jump")
	}
	if len(w.raised) != 0 {
		t.Fatalf("raised %v", w.codes())
	}
}

func lastGoodOf(t *testing.T, state string) string {
	t.Helper()
	var st struct {
		LastGood string `json:"last_good"`
	}
	if err := json.Unmarshal([]byte(state), &st); err != nil {
		t.Fatal(err)
	}
	return st.LastGood
}
