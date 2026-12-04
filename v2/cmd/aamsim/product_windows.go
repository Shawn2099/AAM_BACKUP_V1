//go:build sim && windows

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/guard"
	"aam/internal/core/sched"
	"aam/internal/paths"
	"aam/internal/setup"
	"aam/internal/sim/labdb"
	"aam/internal/sim/scenario"
	"aam/internal/sim/timelapse"
	"aam/internal/sim/timeline"
	"aam/internal/watchdog"
)

// What the harness sees of the lab program in a time-lapse lane (H1, H3, launcher windows; docs/reviews/
// 2026-12-04_stage1_fixplan_review.md). The time-lapse may skip only where the program does nothing on its
// own. The program's own timers come from its database (labdb, read-only, the product's own rules); its
// heartbeat says which points it has seen; the watchdog's passes are run by the harness at lab cadence.

const (
	// dbRefresh: the database is read at most this often (real time).
	dbRefresh = 5 * time.Second
	// runnableMax: a runnable QUEUED row counts as working for this long (real time) after it was first seen
	// runnable. The runner takes such a row within one loop (at most a minute); one that waits longer is held
	// by something else (a pause, a stopped worker) and must not hold the clock for ever. It is logged.
	runnableMax = 10 * time.Minute
	// dbUnreadableMax: the database unreadable for this long while the service runs stops the lane: the
	// time-lapse cannot see the program's timers, and skipping blind would make the days invalid evidence.
	dbUnreadableMax = 10 * time.Minute
	// passWait bounds the wait for a watchdog pass to record itself (the task's own limit is 5 minutes, the
	// pass's 3).
	passWait = 4 * time.Minute
	// recentKeep: run queue items are kept as passed points this long (lab time), for the observed window.
	recentKeep = 2 * time.Hour
)

// productWatch is the controller's view of the lab program. Fields are used only from the time-lapse's
// goroutine (observeLapse, points) except recent, which is guarded by controller.mu.
type productWatch struct {
	serverOff bool // the scenario has the server off (server off .. on)

	snap       labdb.Snapshot
	snapAt     time.Time // real time of the last good read
	dbErr      error
	dbErrSince time.Time // real time the database became unreadable while the service ran

	pending map[string]time.Time // runnable row or due mail action -> real time first seen (runnableMax)
	noted   map[string]bool

	svcPID    uint32
	svcStart  time.Time // lab time the current service process started (zero: unknown)
	heartbeat time.Time // lab time of the newest heartbeat
	// ticks tells when the tick that wrote a heartbeat has returned (the observed window, timelapse.Ticks).
	ticks timelapse.Ticks

	cfg      *config.Config
	lastPass time.Time // lab time of the harness's last watchdog pass
	passNote string

	recent []timelapse.Point

	// For the harness-timing check (audit F2): lab intervals in which the program could not act on its own
	// (server off, service not running, startup grace), and the end of the last checked period.
	down     []labdb.Down
	downFrom time.Time // lab time the current down interval began (zero: up)
	lateFrom time.Time
}

// remember keeps a run queue item as a passed point (called with controller.mu held).
func (w *productWatch) remember(p timelapse.Point, now time.Time) {
	keep := w.recent[:0]
	for _, r := range w.recent {
		if now.Sub(r.At) < recentKeep {
			keep = append(keep, r)
		}
	}
	w.recent = append(keep, p)
}

// lapseProduct: the harness watches the program (a product lane in time-lapse with the product installed).
func (c *controller) lapseProduct() bool {
	return !c.dry && c.productInstalled && c.sc.Lane.Time != "real" && c.tl != nil
}

func (c *controller) productPaths() paths.Paths { return paths.New(c.plan.Home, c.plan.Bin) }

// serverEvent plays a server event and keeps the scenario's server-off state: while the server is off nothing
// can see a point and the watchdog runs no pass.
func (c *controller) serverEvent(ev scenario.Event, begin bool) error {
	err := c.server.Apply(ev, begin)
	switch {
	case ev.Event == "off" && begin:
		c.prog.serverOff = true
	case ev.Event == "off" || ev.Event == "on":
		c.prog.serverOff = false
	}
	return err
}

// lapseWatchdogTask switches the lab watchdog task's real-time trigger off in a time-lapse lane (its 10 real
// minutes are random lab times there); the harness runs the passes itself (H3). Called after every install,
// which registers the task again with its trigger. The boot trigger and the task stay. A failure fails the
// install: the task's real-time passes beside the harness's would bring back H3 silently.
func (c *controller) lapseWatchdogTask() error {
	if c.dry || c.sc.Lane.Time == "real" {
		return nil
	}
	if err := win.LabTaskTimeTrigger(c.plan.TaskName, c.plan.TaskName, false, filepath.Join(c.plan.Base, "tasks")); err != nil {
		return fmt.Errorf("watchdog task: time trigger not switched off (the lane would run real-time passes): %w", err)
	}
	c.logf("watchdog task: real-time trigger off; the harness runs the passes at lab cadence (after each schedule point, at %02d:00, every %v at real speed)", watchdog.MorningHour, setup.WatchdogEvery)
	return nil
}

// observeLapse is the time-lapse's observation in a product lane: observe plus the program's database, its
// heartbeat and the watchdog pass.
func (c *controller) observeLapse() timelapse.Observation {
	obs := c.observe()
	if !c.lapseProduct() {
		return obs
	}
	w := &c.prog
	now := c.tl.Now()
	hist := c.tl.History()

	st, pid, _ := win.ServiceState(c.plan.ServiceName)
	svcUp := st == "running"
	if svcUp && pid != 0 && pid != w.svcPID {
		w.svcPID = pid
		w.svcStart = time.Time{}
		if r := win.ProcessStart(pid); !r.IsZero() {
			if l, ok := timelapse.LabAt(hist, r); ok && !l.After(now) {
				w.svcStart = l
			}
		}
		c.logf("lab service process %d (started lab %s): startup grace to %s", pid, buildinfo.TS(w.svcStart), buildinfo.TS(w.svcStart.Add(sched.StartupGrace)))
		if !w.svcStart.IsZero() {
			w.addDown(labdb.Down{From: w.svcStart, To: w.svcStart.Add(sched.StartupGrace), Why: "startup grace"})
		}
	}
	switch down := !svcUp || w.serverOff; {
	case down && w.downFrom.IsZero():
		w.downFrom = now
	case !down && !w.downFrom.IsZero():
		w.addDown(labdb.Down{From: w.downFrom, To: now, Why: "server off or service not running"})
		w.downFrom = time.Time{}
	}

	// The heartbeat: its file time is the real instant the tick wrote it; the offset history gives its lab time.
	if fi, err := os.Stat(c.productPaths().Heartbeat()); err == nil {
		if l, ok := timelapse.LabAt(hist, fi.ModTime()); ok && !l.After(now.Add(time.Second)) {
			w.heartbeat = l
			if w.ticks.See(l) {
				// A new tick: the one before it has returned. Read the database now, not from the 5 s cache, so
				// the rows that tick queued are seen before its point's window can close.
				w.snapAt = time.Time{}
			}
		}
	}
	obs.Seen = &timelapse.Seen{Heartbeat: w.heartbeat, TickDone: w.ticks.Done, ServerOff: w.serverOff}

	c.readDB(svcUp)
	alive := svcUp && !w.serverOff
	if alive && len(w.snap.Running) > 0 {
		obs.RunningRow = true
		obs.Note = fmt.Sprintf("RUNNING rows %v", w.snap.Running)
	}
	if alive && w.dbErr != nil && !w.dbErrSince.IsZero() {
		// The program's timers are unknown: never skip blind (readDB stops the lane if it lasts).
		obs.RunnableRow = true
		obs.Note = "database unreadable: " + w.dbErr.Error()
	}
	// A runnable row, or a mail action whose time has come: the program takes it at its next loop, which a skip
	// would move to a later point. Each counts as working for runnableMax after it is first seen.
	var keys []string
	if id := w.snap.Runnable; id != 0 {
		keys = append(keys, fmt.Sprintf("row %d runnable", id))
	}
	for _, d := range w.snap.Due {
		keys = append(keys, d.What+" (due "+buildinfo.TS(d.At)+")")
	}
	if !alive {
		keys = nil
	}
	if w.pending == nil {
		w.pending, w.noted = map[string]time.Time{}, map[string]bool{}
	}
	live := map[string]bool{}
	for _, k := range keys {
		live[k] = true
		if _, ok := w.pending[k]; !ok {
			w.pending[k] = time.Now()
		}
		if time.Since(w.pending[k]) < runnableMax {
			obs.RunnableRow = true
			obs.Note = k
		} else if !w.noted[k] {
			w.noted[k] = true
			c.logf("%s for %v without the program acting: no longer counted as working", k, runnableMax)
		}
	}
	for k := range w.pending {
		if !live[k] {
			delete(w.pending, k)
			delete(w.noted, k)
		}
	}

	c.watchdogPass(&obs, now, hist)
	return obs
}

// readDB refreshes the database snapshot (at most every dbRefresh). A database that stays unreadable while the
// service runs stops the lane after dbUnreadableMax.
func (c *controller) readDB(svcUp bool) {
	w := &c.prog
	if time.Since(w.snapAt) < dbRefresh && w.dbErr == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := labdb.Read(ctx, c.plan.Home, c.tl.ProgramNow())
	if err == nil {
		if w.dbErr != nil {
			c.logf("lab database readable again")
		}
		w.snap, w.snapAt, w.dbErr, w.dbErrSince = s, time.Now(), nil, time.Time{}
		return
	}
	if w.dbErr == nil {
		c.logf("lab database not readable: %v", err)
	}
	w.dbErr = err
	w.snapAt = time.Now()
	if !svcUp || w.serverOff {
		w.dbErrSince = time.Time{}
		return
	}
	if w.dbErrSince.IsZero() {
		w.dbErrSince = time.Now()
	}
	if time.Since(w.dbErrSince) > dbUnreadableMax && !c.stop.Load() {
		c.logf("HARD: the lab database has been unreadable for %v while the service runs (%v): the lane stops cleanly", dbUnreadableMax, err)
		c.stop.Store(true)
	}
}

// productPoints are the program's own timers as lab points in [from, to) (product lanes only): the database's
// timers, the light jobs of the product's job table, the watchdog's morning check and the end of the startup
// grace.
func (c *controller) productPoints(from, to time.Time) []timelapse.Point {
	if !c.lapseProduct() {
		return nil
	}
	w := &c.prog
	skew := c.tl.Skew()
	pts := timelapse.TimerPoints(w.snap.Timers, from, to, skew)
	jp, errs := timelapse.JobPoints(c.lightJobs(), from, to, skew)
	for _, e := range errs {
		c.logf("job spec: %v", e)
	}
	pts = append(pts, jp...)
	pts = append(pts, timelapse.SchedulePoints(from, to, []string{fmt.Sprintf("%02d:00", watchdog.MorningHour)}, "watchdog morning check", skew)...)
	if !w.svcStart.IsZero() {
		if g := timelapse.GracePoint(w.svcStart, sched.StartupGrace); !g.At.Before(from) && g.At.Before(to) {
			pts = append(pts, g)
		}
	}
	return pts
}

// lightJobs are the light jobs of the product's job table (sched.Jobs) that the lane's settings enable.
func (c *controller) lightJobs() []timelapse.Job {
	w := &c.prog
	if w.cfg == nil {
		cfg, err := config.Load(c.productPaths().Config())
		if err != nil {
			d := config.Default()
			cfg = &d
			c.logf("lab settings not read (%v): light jobs from the default settings", err)
		}
		w.cfg = cfg
	}
	var out []timelapse.Job
	for _, j := range sched.Jobs() {
		if j.Worker == "light" && j.Enabled(w.cfg) {
			out = append(out, timelapse.Job{Name: j.Job, Spec: j.Spec(w.cfg)})
		}
	}
	return out
}

// watchdogPass runs a watchdog pass through the lab task when the pass rule says so (H3), or marks one as
// pending (working) while it waits for a fresh heartbeat.
func (c *controller) watchdogPass(obs *timelapse.Observation, now time.Time, hist []timelapse.HistoryEntry) {
	w := &c.prog
	skew := c.tl.Skew()
	from := now.Add(-12 * time.Hour)
	wanted := timelapse.SchedulePoints(from, now.Add(time.Second), c.sc.SchedulesAt(now), "schedule", skew)
	wanted = append(wanted, timelapse.SchedulePoints(from, now.Add(time.Second), []string{fmt.Sprintf("%02d:00", watchdog.MorningHour)}, "morning check", skew)...)
	arrived, _ := timelapse.LabAt(hist, timelapse.Arrived(hist))
	d := timelapse.NextPass(timelapse.PassFacts{LabNow: now, LastPass: w.lastPass, Arrived: arrived, Wanted: wanted,
		Every: setup.WatchdogEvery, ServerOff: w.serverOff, Heartbeat: w.heartbeat})
	if d.Wait {
		obs.PassPending = d.Why
		if d.Why != w.passNote {
			w.passNote = d.Why
			c.logf("watchdog pass due: %s", d.Why)
		}
		return
	}
	if !d.Run {
		return
	}
	w.passNote = ""
	w.lastPass = now
	sp := c.productPaths().WatchdogState()
	before, _ := watchdog.LoadState(sp)
	t0 := time.Now()
	if err := win.RunLabTask(c.plan.TaskName, c.plan.TaskName); err != nil {
		c.logf("watchdog pass (%s): the task did not start: %v", d.Why, err)
		return
	}
	for time.Since(t0) < passWait {
		if st, err := watchdog.LoadState(sp); err == nil && !st.LastRun.Equal(before.LastRun) {
			c.logf("watchdog pass (%s): done in %v, last_run %s", d.Why, time.Since(t0).Round(time.Second), buildinfo.TS(st.LastRun))
			return
		}
		if c.stop.Load() {
			return
		}
		time.Sleep(time.Second)
	}
	c.logf("watchdog pass (%s): last_run did not move within %v", d.Why, passWait)
}

// addDown keeps a down interval (the last two lab weeks).
func (w *productWatch) addDown(d labdb.Down) {
	keep := w.down[:0]
	for _, x := range w.down {
		if d.To.Sub(x.To) < 14*24*time.Hour {
			keep = append(keep, x)
		}
	}
	w.down = append(keep, d)
}

// timingCheck is the harness-timing check of the morning judgment (audit F2): the program's job rows due
// since the last check must have started within a tick of when they could, and none may have been closed or
// left waiting past its deadline. Product lanes in time-lapse only.
func (c *controller) timingCheck() []string {
	if !c.lapseProduct() {
		return nil
	}
	w := &c.prog
	now := c.tl.Now()
	hist := c.tl.History()
	down := append([]labdb.Down(nil), w.down...)
	if !w.downFrom.IsZero() {
		down = append(down, labdb.Down{From: w.downFrom, To: now, Why: "down now"})
	}
	// From the scenario as well, so a resume (which starts a new list) loses nothing: the server's off spans,
	// each followed by the startup grace; and the clock and internet-time spans, in which the program pauses
	// by its own rule (P188) until a clock recheck after the span.
	for _, sp := range c.sc.ServerOffSpans() {
		down = append(down, labdb.Down{From: sp.From, To: sp.To.Add(sched.StartupGrace), Why: sp.What})
	}
	var excused []labdb.Down
	for _, sp := range c.sc.ClockSpans() {
		excused = append(excused, labdb.Down{From: sp.From, To: sp.To.Add(guard.ClockRecheck + labdb.LateTolerance), Why: sp.What})
	}
	from := w.lateFrom
	if from.IsZero() {
		from = now.Add(-24 * time.Hour)
	}
	to := now.Add(-2 * labdb.LateTolerance)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := labdb.ReadTimings(ctx, c.plan.Home, c.tl.ProgramNow(), func(p time.Time) (time.Time, bool) { return timelapse.ProgramToLab(hist, p) })
	if err != nil {
		return []string{"harness timing not checked: lab database not readable: " + err.Error()}
	}
	late, nc := labdb.Late(rows, down, excused, from, to, now)
	for _, l := range nc {
		c.logf("harness timing: %s", l)
	}
	w.lateFrom = to
	return late
}

// clockSeamCheck is the clock-seam check of the morning judgment (audit F3): a clock doubt or a clock episode
// in the program's log during row n (from the morning before to this morning) with no clock or internet-time
// event of the scenario around it makes the day invalid. Product lanes in time-lapse only.
func (c *controller) clockSeamCheck(n int) []string {
	if !c.lapseProduct() {
		return nil
	}
	hist := c.tl.History()
	since := c.dayRealStart
	if since.IsZero() {
		since = c.chunkStart
	}
	lines, err := labdb.ReadClockLines(c.productPaths().LogsDir(), since.Add(-5*time.Minute), func(p time.Time) (time.Time, bool) { return timelapse.ProgramToLab(hist, p) })
	if err != nil {
		return []string{"clock seam: the program's log could not be read: " + err.Error()}
	}
	var excused []labdb.Down
	for _, sp := range c.sc.ClockSpans() {
		excused = append(excused, labdb.Down{From: sp.From, To: sp.To.Add(guard.ClockRecheck + labdb.LateTolerance), Why: sp.What})
	}
	from, to := timeline.MailBounds(c.sc.DayDate(n), n, c.sc.JudgeAtDuration())
	if now := c.tl.Now(); now.Before(to) {
		to = now
	}
	return labdb.ClockSeam(lines, excused, from, to)
}
