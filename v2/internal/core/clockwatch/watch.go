// Package clockwatch applies the clock verdict (P166 for ordinary machines, P171 for domain controllers). It
// gathers the facts (system clock, saved last known good time, jump against the running time, internet time,
// domain controller role), takes schedule.DecideClock, tries a Windows time resync when the verdict asks and the
// machine is not a domain controller, then applies schedule.NextClockStep: it stores the episode and the last
// good time, and raises or closes the clock incidents through notify (one mail per episode, P164).
//
// One Watcher is shared by the scheduler (Tick, about every minute: P166 (3)), the runner (Check at the start of
// every run) and maintenance (Check). Its state that must outlive the process is in settings clock_state, so
// several processes (service, `aam run`) agree on the episode; the jump baseline is per process.
//
// Domain controller rule (P171): the Windows Time service is never started and `w32tm /resync` is never run when
// the role says domain controller, when the role could not be read, or when no role reader is wired.
package clockwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/schedule"
	"aam/internal/notify"
	"aam/internal/store"
)

// DefaultSyncSettle is the wait between `w32tm /resync /nowait` and the second internet time check. No
// document fixes it; it is the build's choice (reported as an open point).
const DefaultSyncSettle = 15 * time.Second

// dcCacheFor is how long a domain role that was read is reused. A failed read is never cached.
const dcCacheFor = 24 * time.Hour

// lastGoodEvery is how often a quiet tick stores the last known good time.
const lastGoodEvery = time.Minute

// Notifier is the part of notify the watcher uses: the single path to mail.
type Notifier interface {
	Raise(ctx context.Context, ev notify.Event) error
	CloseFor(ctx context.Context, target, fy string, classes []string, note string) ([]string, error)
}

// Measurer measures the clock against internet time (clockcheck.Checker).
type Measurer interface {
	Measure(ctx context.Context, now time.Time) clockcheck.Measurement
}

// Deps is the watcher's wiring.
type Deps struct {
	Store   *store.DB
	Notify  Notifier // nil: no mail
	Measure Measurer // nil: internet time is never reachable
	// IsDC reads Win32_ComputerSystem.DomainRole (winsys.IsDomainController). Nil, or an error, counts as a
	// domain controller (P171: an unknown role never changes the time).
	IsDC func(ctx context.Context) (bool, error)
	// StartTimeService and Resync are the two time actions (winsys.TimeQuery); called only when IsDC said
	// "not a domain controller". Nil: the action is not available (a resync then counts as failed).
	StartTimeService func(ctx context.Context) error
	Resync           func(ctx context.Context) error
	Now              func() time.Time
	// Mono is the machine's running time (a monotonic reading). Nil: no jump detection.
	Mono  func() time.Duration
	Sleep func(ctx context.Context, d time.Duration) error // nil: real time
	// SyncSettle is the wait after a resync; zero means DefaultSyncSettle.
	SyncSettle time.Duration
	Log        *slog.Logger
}

// Watcher is the clock watcher. Its methods are safe for concurrent use; a check holds the lock while it runs,
// so the scheduler tick and a run start never check at the same time.
type Watcher struct {
	d  Deps
	mu sync.Mutex

	haveBase bool
	baseWall time.Time
	baseMono time.Duration

	dcKnown bool
	dcVal   bool
	dcAt    time.Time

	haveFull     bool
	lastFullWall time.Time
	lastFullMono time.Duration
}

// New returns a Watcher.
func New(d Deps) *Watcher {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = applog.Discard()
	}
	if d.SyncSettle <= 0 {
		d.SyncSettle = DefaultSyncSettle
	}
	return &Watcher{d: d}
}

// stored is settings clock_state.
type stored struct {
	LastGood time.Time             `json:"last_good"`
	Episode  schedule.ClockEpisode `json:"episode"`
}

// Outcome is one full check, for callers and tests.
type Outcome struct {
	Facts      schedule.ClockFacts
	Verdict    schedule.ClockVerdict
	Step       schedule.ClockStep
	Measured   clockcheck.Measurement
	SyncTried  bool // this check started the time service and ran a resync
	SyncFailed bool
	Result     clockcheck.Result
}

// Check runs a full check at now (the caller's wall clock) and returns it as a clockcheck.Result: SKEWED when
// backups pause, OFF when a domain controller is off below its pause limit, OK when internet time confirms the
// clock, UNVERIFIED otherwise (no internet time: the clock is trusted, P166 (1), (7)). lastStarted is the newest
// run start; for UNVERIFIED it gives the year-step facts (Plausible, ForwardSuspect, HistoryBehind) as before.
func (w *Watcher) Check(ctx context.Context, now, lastStarted time.Time, p clockcheck.Purpose) clockcheck.Result {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.full(ctx, now, lastStarted, p).Result
}

// CheckOutcome is Check returning the whole outcome.
func (w *Watcher) CheckOutcome(ctx context.Context, now, lastStarted time.Time, p clockcheck.Purpose) Outcome {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.full(ctx, now, lastStarted, p)
}

// Tick is the scheduler's check, about every minute (P166 (3)). Without an open episode it compares the clock
// with the running time and the saved last good time only; a jump or a clock behind last good starts a full
// check. While an episode is open a full check runs every guard.ClockRecheck. It returns whether backups are
// paused: the scheduler then queues nothing (P160, P166).
func (w *Watcher) Tick(ctx context.Context) (paused bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.d.Now()
	st, err := w.load(ctx)
	if err != nil {
		// Without the stored episode nothing is known: report paused (queue nothing) and write nothing, so a
		// read failure never erases an open pause, its mail flags or the last good time.
		w.d.Log.Warn("clock state unreadable: nothing is queued", applog.KeyEvent, applog.EvClock, "err", err.Error())
		return true
	}
	if st.Episode.Open {
		if w.haveFull && w.sinceFull(now) < guard.ClockRecheck {
			return st.Episode.Pause
		}
		return w.full(ctx, now, time.Time{}, clockcheck.ForBackup).Step.Pause
	}
	drift := w.drift(now)
	behind := !st.LastGood.IsZero() && st.LastGood.Sub(now) > schedule.ClockTolerance
	if absDur(drift) > schedule.ClockTolerance || behind {
		w.d.Log.Info("clock doubted", applog.KeyEvent, applog.EvClock, "drift_s", int64(drift/time.Second), "behind_last_good", behind)
		return w.full(ctx, now, time.Time{}, clockcheck.ForBackup).Step.Pause
	}
	w.rebase(now)
	if st.LastGood.IsZero() || now.Sub(st.LastGood) >= lastGoodEvery {
		st.LastGood = now
		if err := w.save(ctx, st, nil, now); err != nil {
			w.d.Log.Warn("clock state not written", applog.KeyEvent, applog.EvClock, "err", err.Error())
		}
	}
	return false
}

// Paused reports whether the stored episode pauses backups. An unreadable state is not paused here; the run's
// own check decides (and fails closed on it).
func (w *Watcher) Paused(ctx context.Context) bool {
	st, err := w.load(ctx)
	return err == nil && st.Episode.Pause
}

func (w *Watcher) full(ctx context.Context, now, lastStarted time.Time, p clockcheck.Purpose) Outcome {
	st, loadErr := w.load(ctx)
	if loadErr != nil {
		// The verdict below then has no last good time and no episode. Nothing is written, raised or closed, so
		// the stored episode survives a read failure; the run itself pauses (see the end of this function).
		w.d.Log.Warn("clock state unreadable", applog.KeyEvent, applog.EvClock, "err", loadErr.Error())
	}
	dc := w.isDC(ctx)
	m := w.measure(ctx, now)
	f := schedule.ClockFacts{
		Now: now, LastGood: st.LastGood, Drift: w.drift(now),
		Internet: m.State, InternetOffset: m.Offset, DomainController: dc,
		SyncTried: st.Episode.SyncTried, SyncOK: st.Episode.SyncOK,
	}
	v := schedule.DecideClock(f)
	out := Outcome{}
	if v.Kind == schedule.ClockTrySync && !dc {
		ok := w.sync(ctx)
		out.SyncTried, out.SyncFailed = true, !ok
		if err := w.sleep(ctx, w.d.SyncSettle); err != nil {
			w.d.Log.Warn("clock settle wait cut", applog.KeyEvent, applog.EvClock, "err", err.Error())
		}
		now = w.d.Now()
		// The resync may have stepped the clock: that step is not a jump.
		w.rebase(now)
		m = w.measure(ctx, now)
		f = schedule.ClockFacts{
			Now: now, LastGood: st.LastGood, Internet: m.State, InternetOffset: m.Offset,
			DomainController: false, SyncTried: true, SyncOK: ok,
		}
		v = schedule.DecideClock(f)
	}
	step := schedule.NextClockStep(st.Episode, f, v)
	w.rebase(f.Now)
	w.haveFull, w.lastFullWall = true, f.Now
	if w.d.Mono != nil {
		w.lastFullMono = w.d.Mono()
	}

	res := resultOf(f, v, step, m, lastStarted, p)
	if loadErr != nil {
		// A missing measurement is never "assume fine": without the stored state the run pauses.
		step.Pause = true
		res.Kind = clockcheck.KindSkewed
		res.Reason = "backups paused: the clock state could not be read"
	} else {
		w.raise(ctx, f, &step)
		next := stored{LastGood: st.LastGood, Episode: step.Next}
		if step.SaveLastGood {
			next.LastGood = f.Now
		}
		if err := w.save(ctx, next, &res, f.Now); err != nil {
			w.d.Log.Warn("clock state not written", applog.KeyEvent, applog.EvClock, "err", err.Error())
		}
		if step.Close {
			w.close(ctx)
		}
	}
	lvl := slog.LevelInfo
	if step.Pause || v.Kind == schedule.ClockWrong {
		lvl = slog.LevelWarn
	}
	w.d.Log.Log(ctx, lvl, "clock", applog.KeyEvent, applog.EvClock, "kind", string(res.Kind), "verdict", string(v.Kind),
		"reason", string(v.Reason), "note", string(v.Note), "internet", internetName(m.State), "skew_s", res.SkewS,
		"dc", dc, "sync_tried", out.SyncTried, "pause", step.Pause, "held", step.Held, "episode_open", step.Next.Open)

	out.Facts, out.Verdict, out.Step, out.Measured, out.Result = f, v, step, m, res
	return out
}

// raise raises the incidents of step. A failed raise clears the mailed flag, so the next check tries again.
func (w *Watcher) raise(ctx context.Context, f schedule.ClockFacts, step *schedule.ClockStep) {
	if w.d.Notify == nil {
		return
	}
	vars := map[string]string{"skew": SkewText(f, step.Next.Reason)}
	if step.RaiseOff {
		if err := w.d.Notify.Raise(ctx, notify.Event{Code: faults.CodeCLK04, Vars: vars}); err != nil {
			w.d.Log.Warn("clock raise failed", applog.KeyEvent, applog.EvClock, "code", faults.CodeCLK04, "err", err.Error())
			step.Next.MailedOff = false
		}
	}
	if step.RaisePause {
		if err := w.d.Notify.Raise(ctx, notify.Event{Code: faults.CodeCLK03, Vars: vars}); err != nil {
			w.d.Log.Warn("clock raise failed", applog.KeyEvent, applog.EvClock, "code", faults.CodeCLK03, "err", err.Error())
			step.Next.MailedPause = false
		}
	}
}

func (w *Watcher) close(ctx context.Context) {
	if w.d.Notify == nil {
		return
	}
	if _, err := w.d.Notify.CloseFor(ctx, "", "", []string{"clock"}, "clock_ok"); err != nil {
		w.d.Log.Warn("clock close failed", applog.KeyEvent, applog.EvClock, "err", err.Error())
	}
}

// isDC reads the domain role. Nil reader or a failed read: a domain controller (P171). Only a read that
// succeeded is cached.
func (w *Watcher) isDC(ctx context.Context) bool {
	if w.d.IsDC == nil {
		return true
	}
	now := time.Now()
	if w.dcKnown && now.Sub(w.dcAt) < dcCacheFor && !now.Before(w.dcAt) {
		return w.dcVal
	}
	dc, err := w.d.IsDC(ctx)
	if err != nil {
		w.d.Log.Warn("domain role unreadable: treated as a domain controller", applog.KeyEvent, applog.EvClock, "err", err.Error())
		return true
	}
	w.dcKnown, w.dcVal, w.dcAt = true, dc, now
	return dc
}

// sync starts the Windows Time service if needed and asks it to resync (P166 (5)). The caller has made sure the
// machine is not a domain controller. It reports whether the resync command succeeded.
func (w *Watcher) sync(ctx context.Context) bool {
	if w.d.StartTimeService != nil {
		if err := w.d.StartTimeService(ctx); err != nil {
			w.d.Log.Warn("time service not started", applog.KeyEvent, applog.EvClock, "err", err.Error())
		}
	}
	if w.d.Resync == nil {
		return false
	}
	if err := w.d.Resync(ctx); err != nil {
		w.d.Log.Warn("time resync failed", applog.KeyEvent, applog.EvClock, "err", err.Error())
		return false
	}
	w.d.Log.Info("time resync requested", applog.KeyEvent, applog.EvClock)
	return true
}

func (w *Watcher) measure(ctx context.Context, now time.Time) clockcheck.Measurement {
	if w.d.Measure == nil {
		return clockcheck.Measurement{State: schedule.InternetUnreachable, Err: "no internet time source"}
	}
	return w.d.Measure.Measure(ctx, now)
}

func (w *Watcher) sleep(ctx context.Context, d time.Duration) error {
	if w.d.Sleep != nil {
		return w.d.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// drift is the wall clock advance minus the running time advance since the baseline. Round(0) drops Go's own
// monotonic reading, which would otherwise hide every wall clock step.
func (w *Watcher) drift(now time.Time) time.Duration {
	if w.d.Mono == nil || !w.haveBase {
		return 0
	}
	return now.Round(0).Sub(w.baseWall.Round(0)) - (w.d.Mono() - w.baseMono)
}

func (w *Watcher) rebase(now time.Time) {
	if w.d.Mono == nil {
		return
	}
	w.haveBase, w.baseWall, w.baseMono = true, now, w.d.Mono()
}

func (w *Watcher) sinceFull(now time.Time) time.Duration {
	if w.d.Mono != nil {
		return w.d.Mono() - w.lastFullMono
	}
	return now.Round(0).Sub(w.lastFullWall.Round(0))
}

func (w *Watcher) load(ctx context.Context) (stored, error) {
	var st stored
	if w.d.Store == nil {
		return st, nil
	}
	raw, ok, err := w.d.Store.GetSetting(ctx, store.KeyClockState)
	if err != nil || !ok || raw == "" {
		return st, err
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return stored{}, err
	}
	return st, nil
}

// save writes clock_state and, for a full check, clock_last (the dashboard banner, the NAS purge gate and the
// run's 10-minute reuse read it).
func (w *Watcher) save(ctx context.Context, st stored, res *clockcheck.Result, at time.Time) error {
	if w.d.Store == nil {
		return nil
	}
	bs, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return w.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetSetting(ctx, store.KeyClockState, string(bs)); err != nil {
			return err
		}
		if res != nil {
			return tx.SetSetting(ctx, store.KeyClockLast, res.SettingJSON(at))
		}
		return nil
	})
}

// resultOf maps one check to the clockcheck.Result the gates read.
func resultOf(f schedule.ClockFacts, v schedule.ClockVerdict, step schedule.ClockStep, m clockcheck.Measurement,
	lastStarted time.Time, p clockcheck.Purpose) clockcheck.Result {
	r := clockcheck.Result{Source: "offline", Verdict: string(v.Reason)}
	if r.Verdict == "" {
		r.Verdict = string(v.Note)
	}
	switch m.State {
	case schedule.InternetMeasured:
		r.Source, r.SkewS = "google", m.SkewS()
	case schedule.InternetCertDate:
		r.Source = "google"
	}
	switch {
	case step.Pause:
		r.Kind = clockcheck.KindSkewed
		r.Reason = "backups paused: " + reasonText(step.Next.Reason)
	case step.Next.Open && step.Next.Wrong:
		r.Kind = clockcheck.KindOff
		r.Reason = "clock off, backups go on: " + reasonText(step.Next.Reason)
	case v.Kind == schedule.ClockOK && m.State == schedule.InternetMeasured:
		r.Kind = clockcheck.KindOK
		r.Reason = "server clock agrees with internet time"
	default:
		off := clockcheck.Offline(f.Now, lastStarted, p)
		r.Kind = clockcheck.KindUnverified
		r.Source = "offline"
		r.Plausible, r.ForwardSuspect = off.Plausible, off.ForwardSuspect
		r.HistoryBehind = off.Kind == clockcheck.KindSkewed
		r.Reason = off.Reason
	}
	return r
}

func reasonText(r schedule.ClockReason) string {
	switch r {
	case schedule.ReasonBehindLastGood:
		return "the clock is earlier than the last time it was known to be right"
	case schedule.ReasonInternetOff:
		return "the clock is more than 5 minutes off internet time"
	case schedule.ReasonInternetFarOff:
		return "the clock is more than 1 hour off internet time"
	case schedule.ReasonCertDate:
		return clockcheck.CertDateReason
	case schedule.ReasonJump:
		return "the clock jumped"
	}
	return string(r)
}

// SkewText is the {skew} value of the clock mails: how far off the clock is, in words.
func SkewText(f schedule.ClockFacts, reason schedule.ClockReason) string {
	switch {
	case f.Internet == schedule.InternetMeasured && absDur(f.InternetOffset) > schedule.ClockTolerance:
		dir := "ahead of"
		if f.InternetOffset < 0 {
			dir = "behind"
		}
		return "about " + durText(absDur(f.InternetOffset)) + " " + dir + " internet time"
	case f.Internet == schedule.InternetCertDate || reason == schedule.ReasonCertDate:
		return "far off (the internet time server's certificate is not valid at the server's date)"
	case reason == schedule.ReasonBehindLastGood && !f.LastGood.IsZero():
		return "earlier than the last time it was known to be right (" + f.LastGood.In(buildinfo.IST()).Format("2 Jan 2006 15:04") + ")"
	}
	return "more than 5 minutes off"
}

func durText(d time.Duration) string {
	d = d.Round(time.Minute)
	days := int(d / (24 * time.Hour))
	h := int(d/time.Hour) % 24
	m := int(d/time.Minute) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%d days %d h", days, h)
	case h > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	}
	return fmt.Sprintf("%d min", m)
}

func internetName(s schedule.InternetState) string {
	switch s {
	case schedule.InternetMeasured:
		return "measured"
	case schedule.InternetCertDate:
		return "cert_date"
	case schedule.InternetError:
		return "error"
	}
	return "unreachable"
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
