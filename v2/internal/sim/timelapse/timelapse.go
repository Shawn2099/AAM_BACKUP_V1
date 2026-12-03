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

// Observation is what the harness saw of the program just now.
type Observation struct {
	LastTrace     time.Time // real time the newest trace record appeared (zero: none)
	RcloneRunning bool      // a rclone.exe of this lane is running
	RunningRow    bool      // a RUNNING row in the database (H4; false until then)
	Note          string    // free text for the log
}

// Decision is what to do now.
type Decision struct {
	Skip   bool
	To     time.Time // lab time to move to when Skip
	Reason string
}

// Decide is the pure rule. labNow and realNow are the current lab and real times; until is the lab time
// the caller waits for; points are scenario events and schedule points; obs is the observation.
func Decide(labNow, realNow, until time.Time, points []Point, obs Observation, near, quiet time.Duration) Decision {
	if !until.After(labNow) {
		return Decision{Reason: "already there"}
	}
	if w := Working(realNow, obs, quiet); w != "" {
		return Decision{Reason: "working: " + w}
	}
	target := until
	for _, p := range points {
		d := p.At.Sub(labNow)
		if d > -near && d <= near {
			return Decision{Reason: fmt.Sprintf("near %s at %s", p.What, buildinfo.TS(p.At))}
		}
		if d > near && p.At.Add(-near).Before(target) {
			target = p.At.Add(-near)
		}
	}
	if !target.After(labNow) {
		return Decision{Reason: "next point is close"}
	}
	return Decision{Skip: true, To: target, Reason: "idle"}
}

// Working returns why the program counts as working, or "".
func Working(realNow time.Time, obs Observation, quiet time.Duration) string {
	switch {
	case obs.RunningRow:
		return "RUNNING row"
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
	RealNow     func() time.Time
	Sleep       func(time.Duration)
	WriteOffset func(time.Duration) error // writes the program offset (the offset file)
	Observe     func() Observation
	Points      func(from, to time.Time) []Point // lab-time points in [from, to)
	Log         func(format string, args ...any)
	Stop        func() bool // when it returns true, SleepUntil returns early (the harness is stopping)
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
	mu         sync.Mutex
	env        Env
	realTime   bool
	trueOffset time.Duration
	skew       time.Duration
	drift      time.Duration // program clock gain per lab day
	driftFrom  time.Time     // lab time the drift started
	history    []HistoryEntry
	written    time.Duration
	hasWritten bool
	Near       time.Duration
	Quiet      time.Duration
	Poll       time.Duration
	// MaxSkip caps one skip (0: none). A cap keeps the program's scheduler ticks plausible.
	MaxSkip time.Duration
	Skipped time.Duration // total lab time skipped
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
	return c.env.RealNow().Add(c.trueOffset)
}

// ProgramNow returns the date the program sees.
func (c *Controller) ProgramNow() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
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
	if c.hasWritten && po == c.written && why != "start" && why != "resume" {
		return nil
	}
	if err := c.env.WriteOffset(po); err != nil {
		return err
	}
	c.written, c.hasWritten = po, true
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
		var pts []Point
		if c.env.Points != nil {
			pts = c.env.Points(now.Add(-c.Near), t.Add(c.Near))
		}
		obs := Observation{}
		if c.env.Observe != nil {
			obs = c.env.Observe()
		}
		d := Decide(now, c.env.RealNow(), t, pts, obs, c.Near, c.Quiet)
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
	return time.Time{}, false
}
