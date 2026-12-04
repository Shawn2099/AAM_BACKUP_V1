//go:build sim && windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aam/cmd/aamsim/internal/actors"
	"aam/cmd/aamsim/internal/win"
	"aam/internal/buildinfo"
	"aam/internal/sim/labfile"
	"aam/internal/sim/scenario"
)

// The L20 pause (docs/HARNESS.md section 4, "Holding the lab clock"). The launcher creates
// <lane>\hold.request while the real install on the same box runs its night; the time-lapse controller
// holds the lab clock at the first moment the lab program is idle (timelapse.Controller.hold), and these
// functions freeze and thaw the lab program around it: the watchdog task is disabled (its clock would run
// on and see a stale heartbeat) and the lab service process is suspended. On the thaw the lab clock
// continues from the frozen instant, so the program never sees its clock go back. <lane>\hold.state says
// what was frozen, so a crash during a hold is undone at the next start (resumeFrozenService).

type holdState struct {
	PID     uint32    `json:"pid"`
	TaskOff bool      `json:"task_off"`
	Real    time.Time `json:"real"`
	Lab     time.Time `json:"lab"`
}

func holdRequestPath(p labfile.Plan) string { return filepath.Join(p.Base, "hold.request") }
func holdStatePath(p labfile.Plan) string   { return filepath.Join(p.Base, "hold.state") }

// holdRequested: the launcher's request (hold.request, the real install's night) or the overseer's
// (hold.oversee, box disk low). A stop.request from the overseer or a person stops the lane cleanly.
func (c *controller) holdRequested() bool {
	if _, err := os.Stat(filepath.Join(c.plan.Base, "stop.request")); err == nil && !c.stop.Load() {
		c.logf("stop.request found: the lane stops cleanly (resume by removing it and starting the launcher)")
		c.stop.Store(true)
		return false
	}
	if _, err := os.Stat(holdRequestPath(c.plan)); err == nil {
		return true
	}
	_, err := os.Stat(filepath.Join(c.plan.Base, "hold.oversee"))
	return err == nil
}

// freeze makes the lab program still. It returns false (and undoes what it did) when the program is not
// idle: children (rclone, a snapshot tool), CPU in use, or a new trace record.
func (c *controller) freeze() (bool, error) {
	p := c.plan
	c.holdPID, c.holdTaskOff, c.holdVSS = 0, false, false
	backout := func(why string) (bool, error) {
		if c.holdVSS {
			_ = actors.DisableVSS()
			c.holdVSS = false
		}
		if c.holdPID != 0 {
			_ = win.Resume(c.holdPID)
			c.holdPID = 0
		}
		if c.holdTaskOff {
			_ = win.LabTask(p.TaskName, p.TaskName, true)
			c.holdTaskOff = false
		}
		c.logf("hold: backed out: %s", why)
		return false, nil
	}
	if ts, err := win.LabTaskState(p.TaskName, p.TaskName); err == nil && ts != "Disabled" {
		if err := win.LabTask(p.TaskName, p.TaskName, false); err != nil {
			return false, err
		}
		c.holdTaskOff = true
	}
	st, pid, _ := win.ServiceState(p.ServiceName)
	if st == "running" && pid != 0 {
		exe := filepath.Join(p.Bin, "aam.exe")
		rc := filepath.Join(p.Bin, "rclone.exe")
		// A running watchdog pass (the task's own aam.exe) finishes first.
		for end := time.Now().Add(90 * time.Second); ; time.Sleep(2 * time.Second) {
			others := 0
			if ps, err := win.ByImage(exe); err == nil {
				for _, x := range ps {
					if x.PID != pid {
						others++
					}
				}
			}
			if others == 0 {
				break
			}
			if time.Now().After(end) {
				return backout("a watchdog pass of the lab program did not end within 90 s")
			}
		}
		idle := func() string {
			all, err := win.Processes()
			if err != nil {
				return "cannot list processes: " + err.Error()
			}
			if t := win.Tree(all, pid); len(t) > 1 {
				return fmt.Sprintf("the lab service has %d child processes (%s)", len(t)-1, t[1].Name)
			}
			if r, _ := win.ByImage(rc); len(r) > 0 {
				return "the lane's rclone.exe runs"
			}
			return ""
		}
		if why := idle(); why != "" {
			return backout(why)
		}
		t0, err0 := win.CPUTime(pid)
		time.Sleep(3 * time.Second)
		t1, err1 := win.CPUTime(pid)
		if err0 == nil && err1 == nil && t1-t0 > 300*time.Millisecond {
			return backout(fmt.Sprintf("the lab service used %v CPU in 3 s", (t1 - t0).Round(time.Millisecond)))
		}
		if err := win.Suspend(pid); err != nil {
			_, _ = backout("suspend failed")
			return false, err
		}
		c.holdPID = pid
		if why := idle(); why != "" {
			return backout(why + " (after suspending)")
		}
		if o := c.observe(); !o.LastTrace.IsZero() && time.Since(o.LastTrace) < 10*time.Second {
			return backout("a new trace record appeared")
		}
	}
	// A vss_disabled event is machine-wide, and the hold is the real install's night: give VSS its start type
	// back for the hold, so the real install's snapshot is never taken away by the lab (F6). thaw disables it again.
	if was, err := actors.OutstandingVSS(actors.LedgerPath(p)); err != nil {
		return backout("the ledger could not be read for a vss_disabled event: " + err.Error())
	} else if was != "" {
		if err := win.SetVSSStartType(was); err != nil {
			return backout("VSS start type not given back for the hold: " + err.Error())
		}
		c.holdVSS = true
		c.env.Note("harness", "HOLD: VSS start type given back ("+was+") for the real install's night; disabled again when the hold ends")
	}
	hs := holdState{PID: c.holdPID, TaskOff: c.holdTaskOff, Real: time.Now(), Lab: c.tl.Now()}
	b, _ := json.Marshal(hs)
	if err := labfile.WriteAtomic(holdStatePath(p), b); err != nil {
		return backout("hold state not written: " + err.Error())
	}
	how := "lab service not running (left as it is)"
	if c.holdPID != 0 {
		how = fmt.Sprintf("lab service pid %d suspended", c.holdPID)
	}
	c.env.Note("harness", fmt.Sprintf("HOLD begins (L20 pause for the real install's night): lab clock frozen at %s; %s; watchdog task disabled by the hold: %v",
		buildinfo.TS(hs.Lab), how, c.holdTaskOff))
	return true, nil
}

// thaw undoes exactly what freeze did.
func (c *controller) thaw() error {
	p := c.plan
	var errs []error
	if c.holdPID != 0 {
		errs = append(errs, win.Resume(c.holdPID))
	}
	if c.holdTaskOff {
		errs = append(errs, win.LabTask(p.TaskName, p.TaskName, true))
	}
	if c.holdVSS {
		// The lab's vss_disabled event is still on: disable and stop VSS again before the lab clock runs.
		errs = append(errs, actors.DisableVSS())
		c.holdVSS = false
	}
	c.holdPID, c.holdTaskOff = 0, false
	_ = os.Remove(holdStatePath(p))
	c.env.Note("harness", fmt.Sprintf("HOLD ends: lab clock runs again from %s", buildinfo.TS(c.tl.Now())))
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// resumeFrozenService undoes a hold left by a harness that ended during it (a crash, a kill).
func (c *controller) resumeFrozenService() {
	resumeFrozen(c.plan, c.logf)
}

func resumeFrozen(p labfile.Plan, logf func(string, ...any)) {
	b, err := os.ReadFile(holdStatePath(p))
	if err != nil {
		return
	}
	var hs holdState
	if json.Unmarshal(b, &hs) == nil {
		if hs.PID != 0 {
			if _, pid, _ := win.ServiceState(p.ServiceName); pid == hs.PID {
				logf("a hold was left by an earlier harness: resuming lab service pid %d: %v", hs.PID, win.Resume(hs.PID))
			}
		}
		if hs.TaskOff {
			logf("a hold was left by an earlier harness: enabling the watchdog task: %v", win.LabTask(p.TaskName, p.TaskName, true))
		}
	}
	_ = os.Remove(holdStatePath(p))
}

// resumeStates puts back the state events (non-office) that began on a lab day before this run's first
// day and are still on: the end of the previous run's cleanup undid them (firewall rules, a stopped
// service, a mail server down), and scheduleDay starts a state event only on its first day.
func (c *controller) resumeStates(first int, from time.Time) {
	for i, e := range c.sc.Events {
		if e.Actor == "office" || e.ParamString("after_step", "") != "" {
			continue
		}
		sp, ok := scenario.Spec(e.Actor, e.Event)
		if !ok || sp.Kind != scenario.KindState || sp.NotAvailable != "" {
			continue
		}
		ef, _, err := c.sc.EventDays(e.Day, e.Days)
		if err != nil || ef >= first {
			continue
		}
		fs, to, ok := c.sc.Window(e, ef)
		if !ok || !fs.Before(from) || !to.After(from) {
			continue
		}
		e := e
		apply := c.actorFor(e.Actor)
		name := fmt.Sprintf("day %d events[%d] %s %s", ef, i, e.Actor, e.Event)
		c.add(from, name+" (resumed)", func() error { return apply(e, true) })
		c.add(to, name+" ends", func() error { return apply(e, false) })
		c.logf("state event %s still on at resume: put back until %s", name, buildinfo.TS(to))
	}
}
