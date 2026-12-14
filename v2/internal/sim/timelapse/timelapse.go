//go:build sim

// Package timelapse is the time-lapse controller of docs/HARNESS.md section 4.
//
// Lab date = real clock + offset. The offset lives in the lane's offset file, read by the lab service,
// the lab watchdog and the harness. The controller moves the offset forward through idle periods and lets
// time run at real speed whenever the program is working or a scheduled point or a scenario event is
// within five lab minutes. "Working" is observed, not assumed (a fresh flow-trace record, a running
// rclone.exe of the lane, or a RUNNING row once H4 reads the database).
//
// Two offsets are kept apart:
//
//   - the true offset: lab time = real + true offset. The office, the judge, the journal and the local
//     internet-time server (by default) use it;
//   - the program offset written to the file: true offset + clock skew. A clock event of the scenario
//     ("clock jump +30d", "drift +3m/day", "cmos 2019-01-01") changes only the skew, so the program's
//     date and internet time disagree, which is how a wrong clock is made (section 4).
//
// Both go into the one offset file (labfile.WriteOffsets), written together by one rename. The lab build's
// clock follows the program offset, and its running time (lab.MonoFunc) follows the changes of the true
// offset, so a skip advances both while a clock event moves only the date (H2).
//
// In a real-time lane the controller does nothing: both offsets stay zero and nothing is skipped.
package timelapse

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"aam/internal/buildinfo"
)

// Defaults.
const (
	DefaultNear  = 5 * time.Minute  // a point this close (lab time) runs at real speed
	DefaultQuiet = 30 * time.Second // a trace record this recent (real time) means "working"
	DefaultPoll  = 2 * time.Second  // real-time poll while running at real speed
)

// Point is a lab time at which the program or the world does something on its own.
type Point struct {
	At   time.Time // lab time
	What string
}

// DefaultMaxOpen bounds how long (lab time, at real speed) a passed point waits for the program to show it has
// seen it. A program that writes no heartbeat for this long while the server is on is stopped or frozen; the
// watchdog has had its passes by then (stale after 30 min, two readings 5 to 25 min apart, StoppedGrace 16 min).
const DefaultMaxOpen = 60 * time.Minute

// Observation is what the harness saw of the program just now.
type Observation struct {
	LastTrace     time.Time // real time the newest trace record appeared (zero: none)
	RcloneRunning bool      // a rclone.exe of this lane is running
	RunningRow    bool      // a RUNNING row in the program's database, or an open run in the trace
	// RunnableRow: a QUEUED row whose not_before has passed (or has none). The program's runner takes it
	// within one loop, so the clock must not skip (H1: a retry, the next pass of a night).
	RunnableRow bool
	// PassPending: a watchdog pass is due and waits (for a fresh heartbeat); the reason. Counts as working (H3).
	PassPending string
	Note        string // free text for the log
	// Seen is what the program has shown it saw (product lanes). Nil when there is no program to watch (dry
	// runs): a passed point's window then closes after the fixed After margin.
	Seen *Seen
}

// Seen is the program's own evidence of having seen a time.
type Seen struct {
	// Heartbeat is the lab time of the newest heartbeat the program's scheduler tick wrote (zero: none).
	Heartbeat time.Time
	// TickDone is the lab time of the newest heartbeat that a newer one has followed (Ticks): the tick that
	// wrote it saw its time and has returned, so whatever it queued is in the database. A point's window closes
	// only when TickDone is at or after the point. The newest heartbeat alone is not enough: the tick writes it
	// first and queues its jobs after, so a skip on it can land inside that tick's work (L20b day 5: the
	// maintenance clock check took its time before a 2 h skip and asked internet time after it).
	TickDone time.Time
	// ServerOff: the scenario has the server off. Nothing can see a point, so no passed point holds the clock.
	ServerOff bool
	// MaxOpen bounds the wait for a passed point (0: DefaultMaxOpen).
	MaxOpen time.Duration
}

// Waiting reports whether the passed point p (p.At <= labNow) still holds real speed: the server is on, no
// tick that saw p has returned yet (TickDone), and p is less than MaxOpen ago.
func (s *Seen) Waiting(p Point, labNow time.Time) bool {
	maxOpen := s.MaxOpen
	if maxOpen <= 0 {
		maxOpen = DefaultMaxOpen
	}
	return !s.ServerOff && s.TickDone.Before(p.At) && labNow.Sub(p.At) < maxOpen
}

// Ticks follows the program's heartbeats as the harness reads them, to tell when a tick has returned. The
// scheduler ticks one at a time and writes the heartbeat first (core/sched Tick step 1), so a newer heartbeat
// proves that the tick which wrote the previous one has finished. A heartbeat the harness misses only makes
// Done later, never earlier.
type Ticks struct {
	Last time.Time // lab time of the newest heartbeat seen
	Done time.Time // lab time of the newest heartbeat a newer one has followed
}

// See records the heartbeat hb (lab time) read now and reports whether it is new.
func (t *Ticks) See(hb time.Time) bool {
	if hb.IsZero() || !hb.After(t.Last) {
		return false
	}
	if !t.Last.IsZero() {
		t.Done = t.Last
	}
	t.Last = hb
	return true
}

// Decision is what to do now.
type Decision struct {
	Skip   bool
	To     time.Time // lab time to move to when Skip
	Reason string
	// Cut names a passed point whose window was closed at MaxOpen without the program seeing it (for the log).
	Cut string
}

// Decide is the pure rule. labNow and realNow are the current lab and real times; until is the lab time
// the caller waits for; points are scenario events and schedule points; obs is the observation.
func Decide(labNow, realNow, until time.Time, points []Point, obs Observation, near, quiet time.Duration) Decision {
	return DecideLA(labNow, realNow, until, points, obs, near, near, quiet)
}

// DecideLA is Decide with separate margins: real speed from lead before a point until after after it
// (L20 speed work, docs/experiments/2026-12-04_run_time_analysis.md: the product needs a scheduler tick, about
// a minute of real time, to see a due point; it is "working" by its trace after that).
//
// With obs.Seen set (product lanes) the window after a point is observed, not fixed: it stays open until the
// program tick that saw the point has returned (Seen.Waiting); after is not used. A row that is
// RUNNING or runnable keeps the clock at real speed through Working.
func DecideLA(labNow, realNow, until time.Time, points []Point, obs Observation, lead, after, quiet time.Duration) Decision {
	near := lead
	if !until.After(labNow) {
		return Decision{Reason: "already there"}
	}
	if w := Working(realNow, obs, quiet); w != "" {
		return Decision{Reason: "working: " + w}
	}
	target := until
	cut := ""
	for _, p := range points {
		d := p.At.Sub(labNow)
		if obs.Seen != nil && d <= 0 {
			if obs.Seen.Waiting(p, labNow) {
				return Decision{Reason: fmt.Sprintf("waiting for the program to see %s at %s", p.What, buildinfo.TS(p.At))}
			}
			if !obs.Seen.ServerOff && obs.Seen.TickDone.Before(p.At) && cut == "" {
				cut = fmt.Sprintf("%s at %s", p.What, buildinfo.TS(p.At))
			}
			continue
		}
		if d > -after && d <= near {
			return Decision{Reason: fmt.Sprintf("near %s at %s", p.What, buildinfo.TS(p.At))}
		}
		if d > near && p.At.Add(-near).Before(target) {
			target = p.At.Add(-near)
		}
	}
	if !target.After(labNow) {
		return Decision{Reason: "next point is close"}
	}
	return Decision{Skip: true, To: target, Reason: "idle", Cut: cut}
}

// Working returns why the program counts as working, or "".
func Working(realNow time.Time, obs Observation, quiet time.Duration) string {
	switch {
	case obs.RunningRow:
		return "RUNNING row"
	case obs.RunnableRow:
		return "runnable QUEUED row"
	case obs.PassPending != "":
		return "watchdog pass due: " + obs.PassPending
	case obs.RcloneRunning:
		return "rclone.exe of the lane is running"
	case !obs.LastTrace.IsZero() && realNow.Sub(obs.LastTrace) <= quiet:
		return fmt.Sprintf("trace record %s ago", realNow.Sub(obs.LastTrace).Round(time.Second))
	}
	return ""
}

// SchedulePoints returns the lab times of the program's daily schedule points (program-time "HH:MM")
// between from and to (lab times). skew is the program clock's error (program = lab + skew): a program
// that thinks it is 21:30 does its work at lab 21:30 - skew.
func SchedulePoints(from, to time.Time, hhmm []string, what string, skew time.Duration) []Point {
	ist := buildinfo.IST()
	var out []Point
	pf, pt := from.Add(skew).In(ist), to.Add(skew).In(ist)
	day := time.Date(pf.Year(), pf.Month(), pf.Day(), 0, 0, 0, 0, ist)
	for ; !day.After(pt); day = day.AddDate(0, 0, 1) {
		for _, s := range hhmm {
			var h, m int
			if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
				continue
			}
			p := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, ist)
			if !p.Before(pf) && p.Before(pt) {
				out = append(out, Point{At: p.Add(-skew), What: what + " " + s})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// ---------- the controller ----------

// Env is the controller's link to the world; tests give fakes.
type Env struct {
	RealNow func() time.Time
	Sleep   func(time.Duration)
	// WriteOffset writes the offset file: the program offset and the true offset, together in one file
	// (labfile.WriteOffsets). The lab build's Now follows the first, its running time (Mono) the second.
	WriteOffset func(prog, trueOff time.Duration) error
	Observe     func() Observation
	Points      func(from, to time.Time) []Point // lab-time points in [from, to)
	Log         func(format string, args ...any)
	Stop        func() bool // when it returns true, SleepUntil returns early (the harness is stopping)

	// Hold (the L20 pause, docs/HARNESS.md section 4 "Holding the lab clock"). HoldRequested says a hold is
	// wanted now (the launcher's request file). When it is and the program is idle, the controller freezes the
	// lab clock, calls Freeze, waits while the request stays, then thaws: the true offset is moved back by the
	// hold's real length (the lab clock continues from the frozen instant, never backwards) and Thaw is called.
	// Freeze returns false to back out (the program turned out not to be idle); the controller tries again
	// after Poll. Any of the three nil: no holds.
	HoldRequested func() bool
	Freeze        func() (bool, error)
	Thaw          func() error
}

// HistoryEntry records one offset change, so that program times in the trace can be put on the lab
// timeline afterwards.
type HistoryEntry struct {
	Real       time.Time     `json:"real"`
	TrueOffset time.Duration `json:"true_offset"`
	ProgOffset time.Duration `json:"prog_offset"`
	Why        string        `json:"why"`
}

// Controller moves the lab date. It implements the harness's clock (Now, SleepUntil).
type Controller struct {
	mu          sync.Mutex
	env         Env
	realTime    bool
	trueOffset  time.Duration
	skew        time.Duration
	drift       time.Duration // program clock gain per lab day
	driftFrom   time.Time     // lab time the drift started
	history     []HistoryEntry
	written     time.Duration // program offset last written
	writtenTrue time.Duration // true offset last written
	hasWritten  bool
	Near        time.Duration
	Quiet       time.Duration
	Poll        time.Duration
	// MaxSkip caps one skip (0: none). A cap keeps the program's scheduler ticks plausible.
	MaxSkip time.Duration
	Skipped time.Duration // total lab time skipped
	// After is the real-speed margin after a point (0: Near).
	After time.Duration
	// MaxHold caps one hold in real time (0: none); after it the clock thaws and the hold is logged as cut.
	MaxHold time.Duration
	// MaxOpen bounds the observed window after a point (0: DefaultMaxOpen); see Seen.
	MaxOpen time.Duration
	// Held is the total real time spent in holds; Holds counts them.
	Held  time.Duration
	Holds int

	frozen   bool
	frozenAt time.Time // lab time while frozen
	progAt   time.Time // program time while frozen

	noHoldUntil time.Time // real time; set when a hold is cut at MaxHold
	lastCut     string    // the last window cut at MaxOpen (logged once)
}

// New returns a controller whose lab time is labNow now. realTime lanes never skip and keep offset 0.
func New(env Env, labNow time.Time, realTime bool) (*Controller, error) {
	c := &Controller{env: env, realTime: realTime, Near: DefaultNear, Quiet: DefaultQuiet, Poll: DefaultPoll}
	if !realTime {
		c.trueOffset = labNow.Sub(env.RealNow()).Truncate(time.Second)
	}
	return c, c.write("start")
}

// Restore returns a controller continuing from saved offsets (resume after a stop).
func Restore(env Env, trueOffset, skew, drift time.Duration, driftFrom time.Time, realTime bool, history []HistoryEntry) (*Controller, error) {
	c := &Controller{env: env, realTime: realTime, Near: DefaultNear, Quiet: DefaultQuiet, Poll: DefaultPoll,
		trueOffset: trueOffset, skew: skew, drift: drift, driftFrom: driftFrom, history: append([]HistoryEntry(nil), history...)}
	if realTime {
		c.trueOffset, c.skew, c.drift = 0, 0, 0
	}
	return c, c.write("resume")
}

// Now returns the true lab time.
func (c *Controller) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.frozen {
		return c.frozenAt
	}
	return c.env.RealNow().Add(c.trueOffset)
}

// Frozen reports whether the lab clock is held now.
func (c *Controller) Frozen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frozen
}

// ProgramNow returns the date the program sees.
func (c *Controller) ProgramNow() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.frozen {
		return c.progAt
	}
	return c.env.RealNow().Add(c.progOffsetLocked())
}

// Offsets returns the true offset, the skew, the drift per day and the drift start (for saving).
func (c *Controller) Offsets() (trueOffset, skew, drift time.Duration, driftFrom time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.trueOffset, c.skew, c.drift, c.driftFrom
}

// Skew returns the program clock's current error (program - lab), drift included.
func (c *Controller) Skew() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.progOffsetLocked() - c.trueOffset
}

// History returns the offset changes so far.
func (c *Controller) History() []HistoryEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]HistoryEntry(nil), c.history...)
}

func (c *Controller) progOffsetLocked() time.Duration {
	off := c.trueOffset + c.skew
	if c.drift != 0 && !c.driftFrom.IsZero() {
		lab := c.env.RealNow().Add(c.trueOffset)
		days := lab.Sub(c.driftFrom).Hours() / 24
		off += time.Duration(days * float64(c.drift))
	}
	return off
}

func (c *Controller) write(why string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.writeLocked(why)
}

func (c *Controller) writeLocked(why string) error {
	po := c.progOffsetLocked().Truncate(time.Second)
	to := c.trueOffset.Truncate(time.Second)
	if c.hasWritten && po == c.written && to == c.writtenTrue && why != "start" && why != "resume" {
		return nil
	}
	if err := c.env.WriteOffset(po, to); err != nil {
		return err
	}
	c.written, c.writtenTrue, c.hasWritten = po, to, true
	c.history = append(c.history, HistoryEntry{Real: c.env.RealNow(), TrueOffset: c.trueOffset, ProgOffset: po, Why: why})
	return nil
}

// ---------- clock events of the scenario ("Feeding the clock") ----------

// Jump moves the program's date by d against the true lab date (clock jump +30d, clock back -2d).
func (c *Controller) Jump(d time.Duration) error {
	if c.realTime {
		return fmt.Errorf("clock events need a time-lapse lane")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.skew += d
	return c.writeLocked(fmt.Sprintf("clock jump %v", d))
}

// Drift makes the program clock gain perDay each lab day from now on (negative: lose).
func (c *Controller) Drift(perDay time.Duration) error {
	if c.realTime {
		return fmt.Errorf("clock events need a time-lapse lane")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.skew = c.progOffsetLocked() - c.trueOffset // fold the drift so far into the skew
	c.drift = perDay
	c.driftFrom = c.env.RealNow().Add(c.trueOffset)
	return c.writeLocked(fmt.Sprintf("clock drift %v/day", perDay))
}

// SetProgramDate sets the program's date to at (clock cmos 2019-01-01: a dead battery).
func (c *Controller) SetProgramDate(at time.Time) error {
	if c.realTime {
		return fmt.Errorf("clock events need a time-lapse lane")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drift = 0
	c.skew = at.Sub(c.env.RealNow().Add(c.trueOffset))
	return c.writeLocked("clock cmos " + buildinfo.TS(at))
}

// Fix makes the program's date true again (clock fix, clock ok).
func (c *Controller) Fix() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.skew, c.drift = 0, 0
	return c.writeLocked("clock fix")
}

// ---------- waiting ----------

// SleepUntil returns once the true lab time is at or after t. In a time-lapse lane idle time is skipped
// by Decide; otherwise it waits in real time, polling.
func (c *Controller) SleepUntil(t time.Time) {
	for {
		now := c.Now()
		if !now.Before(t) {
			return
		}
		if c.env.Stop != nil && c.env.Stop() {
			return
		}
		if c.realTime {
			c.env.Sleep(min(t.Sub(now), time.Minute))
			continue
		}
		obs := Observation{}
		if c.env.Observe != nil {
			obs = c.env.Observe()
		}
		if c.holdWanted() && Working(c.env.RealNow(), obs, c.Quiet) == "" {
			c.hold()
			continue
		}
		after := c.After
		if after <= 0 {
			after = c.Near
		}
		back := max(c.Near, after)
		if obs.Seen != nil {
			if obs.Seen.MaxOpen <= 0 {
				obs.Seen.MaxOpen = c.MaxOpen
			}
			if obs.Seen.MaxOpen <= 0 {
				obs.Seen.MaxOpen = DefaultMaxOpen
			}
			back = max(back, obs.Seen.MaxOpen)
		}
		var pts []Point
		if c.env.Points != nil {
			// Passed points are asked for as far back as a window can stay open (the observed window).
			pts = c.env.Points(now.Add(-back), t.Add(c.Near))
		}
		d := DecideLA(now, c.env.RealNow(), t, pts, obs, c.Near, after, c.Quiet)
		if d.Cut != "" && d.Cut != c.lastCut {
			c.lastCut = d.Cut
			c.logf("window of %s closed after %v without a finished program tick after it (server on)", d.Cut, obs.Seen.MaxOpen)
		}
		if d.Skip {
			to := d.To
			if c.MaxSkip > 0 && to.Sub(now) > c.MaxSkip {
				to = now.Add(c.MaxSkip)
			}
			c.mu.Lock()
			c.trueOffset += to.Sub(now)
			c.Skipped += to.Sub(now)
			err := c.writeLocked("skip to " + buildinfo.TS(to))
			c.mu.Unlock()
			if err != nil && c.env.Log != nil {
				c.env.Log("offset file: %v", err)
			}
			continue
		}
		// Real speed. Keep a drifting clock's file current.
		c.mu.Lock()
		if c.drift != 0 {
			_ = c.writeLocked("drift")
		}
		c.mu.Unlock()
		c.env.Sleep(min(t.Sub(now), c.Poll))
	}
}

// ---------- holding the lab clock ----------

func (c *Controller) holdWanted() bool {
	if c.env.HoldRequested == nil || c.env.Freeze == nil || c.env.Thaw == nil {
		return false
	}
	if !c.noHoldUntil.IsZero() && c.env.RealNow().Before(c.noHoldUntil) {
		return false // a hold was just cut at the maximum: the lane runs on for a while
	}
	return c.env.HoldRequested()
}

func (c *Controller) logf(f string, a ...any) {
	if c.env.Log != nil {
		c.env.Log(f, a...)
	}
}

// hold freezes the lab clock while the hold is requested (see Env.HoldRequested). The lab clock reads the
// frozen instant throughout; at the end the true offset is set so that it continues from that instant.
func (c *Controller) hold() {
	c.mu.Lock()
	realStart := c.env.RealNow()
	c.frozenAt = realStart.Add(c.trueOffset)
	c.progAt = realStart.Add(c.progOffsetLocked())
	c.frozen = true
	c.mu.Unlock()
	ok, err := c.env.Freeze()
	if err != nil || !ok {
		c.mu.Lock()
		c.frozen = false
		c.mu.Unlock()
		if err != nil {
			c.logf("hold: freeze failed, the clock runs on: %v", err)
		} else {
			c.logf("hold: the program is not idle; trying again shortly")
		}
		c.env.Sleep(c.Poll)
		return
	}
	c.logf("hold: lab clock frozen at %s", buildinfo.TS(c.frozenAt))
	cut := false
	for c.env.HoldRequested() {
		if c.env.Stop != nil && c.env.Stop() {
			break
		}
		if c.MaxHold > 0 && c.env.RealNow().Sub(realStart) >= c.MaxHold {
			cut = true
			break
		}
		c.env.Sleep(5 * time.Second)
	}
	c.mu.Lock()
	realEnd := c.env.RealNow()
	held := realEnd.Sub(realStart)
	// Drift is measured in lab time from driftFrom, and the lab clock continues from the frozen instant, so
	// the drift needs no change.
	c.trueOffset -= held
	c.frozen = false
	c.Held += held
	c.Holds++
	err = c.writeLocked(fmt.Sprintf("hold end after %v", held.Round(time.Second)))
	c.mu.Unlock()
	if err != nil {
		c.logf("hold: offset file: %v", err)
	}
	if terr := c.env.Thaw(); terr != nil {
		c.logf("hold: thaw: %v", terr)
	}
	why := ""
	if cut {
		why = " (cut at the maximum hold; no new hold for as long)"
		c.noHoldUntil = c.env.RealNow().Add(c.MaxHold)
	}
	c.logf("hold: lab clock runs again at %s after %v real%s", buildinfo.TS(c.Now()), held.Round(time.Second), why)
}

// Rebase sets the true offset so that the lab time now is at (resume after a clean stop: the lab clock
// continues from the instant the lab service was stopped, so a gap between chunks skips nothing).
func (c *Controller) Rebase(at time.Time, why string) error {
	if c.realTime {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d := at.Sub(c.env.RealNow().Add(c.trueOffset))
	c.trueOffset += d
	return c.writeLocked(why)
}

// ---------- program time back to lab time ----------

// ProgramToLab converts a program time (as found in the trace) to lab time using the offset history.
// It returns false when no history segment explains the time.
func ProgramToLab(h []HistoryEntry, prog time.Time) (time.Time, bool) {
	for i := len(h) - 1; i >= 0; i-- {
		real := prog.Add(-h[i].ProgOffset)
		if real.Before(h[i].Real.Add(-2 * time.Second)) {
			continue
		}
		if i+1 < len(h) && !real.Before(h[i+1].Real.Add(2*time.Second)) {
			continue
		}
		return real.Add(h[i].TrueOffset), true
	}
	// A program time the program never lived because the time-lapse skipped over it (a row's deadline_at 06:00 or
	// a due time inside a skip): it falls between two entries, after the first one's segment ends and before the
	// second one's begins. A skip moves the true and the program offsets together, so the program's skew is the
	// same on both sides and the lab time is still exact: prog minus that skew. Across a clock event the skew
	// differs and the time stays unexplained. (Before this, every such time made the whole row "not on the lab
	// timeline", so the F2 lateness check judged nothing on quiet nights.)
	for i := 0; i+1 < len(h); i++ {
		skew := h[i].ProgOffset - h[i].TrueOffset
		if h[i+1].ProgOffset-h[i+1].TrueOffset != skew {
			continue
		}
		edge := h[i+1].Real
		if !prog.Add(-h[i].ProgOffset).Before(edge.Add(2*time.Second)) && prog.Add(-h[i+1].ProgOffset).Before(edge.Add(-2*time.Second)) {
			return prog.Add(-skew), true
		}
	}
	return time.Time{}, false
}
