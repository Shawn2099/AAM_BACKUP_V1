//go:build sim

package timelapse

import (
	"fmt"
	"time"

	"aam/internal/buildinfo"
)

// Watchdog passes at lab cadence (H3). In a time-lapse lane the lab watchdog task's own trigger counts real
// minutes, so its passes fall at random lab times: a morning check at 23:00, a pass right after a skip that
// reads the heartbeat as hours old. The harness disables that trigger and runs the pass itself (through the
// task, so the account and command line are the product's) when this rule says so.

// Pass defaults.
const (
	// DefaultPassSettle: when no heartbeat newer than the wanted time comes within this much lab time at real
	// speed (two scheduler ticks and a margin), the staleness is the program's own (stopped, frozen) and the
	// pass runs anyway: that is what the watchdog is for.
	DefaultPassSettle = 150 * time.Second
)

// PassFacts are the facts the pass rule needs. All times are lab times.
type PassFacts struct {
	LabNow time.Time
	// LastPass is when the harness last ran a pass (zero: none yet in this chunk).
	LastPass time.Time
	// Arrived is when a clock last moved under the program (Arrived of the offset history, as lab time): a
	// heartbeat written before it cannot be judged fresh.
	Arrived time.Time
	// Wanted are the times a pass is wanted at: after each schedule point and the morning check (07:00 of the
	// program's clock). Only the newest one after LastPass is served; one pass serves all older ones.
	Wanted []Point
	// Every is the task's own period (setup.WatchdogEvery). At real speed a pass is due Every after the later of
	// LastPass and Arrived; skipped time had no passes, as an idle machine's watchdog finds nothing to do.
	Every time.Duration
	// ServerOff: the scenario has the server off (its watchdog task is disabled too). No pass.
	ServerOff bool
	// Heartbeat is the lab time of the newest heartbeat the program wrote (zero: none).
	Heartbeat time.Time
	// Settle: see DefaultPassSettle (0: the default).
	Settle time.Duration
}

// PassDecision says whether to run a watchdog pass now.
type PassDecision struct {
	Run  bool      // run a pass now
	Wait bool      // a pass is due but waits for a fresh heartbeat; hold real speed
	For  time.Time // the wanted time the pass serves
	Why  string
}

// NextPass is the pure pass rule.
//
//   - No pass while the server is off.
//   - A pass is wanted for the newest wanted point after LastPass that has come, or, failing that, Every after
//     the later of LastPass and Arrived.
//   - It runs once the program has written a heartbeat at or after both the wanted time and Arrived, so a pass
//     never reads a heartbeat that is stale only because the harness skipped time (a false AAM-SYS-03 or a
//     false stale count). If none comes within Settle at real speed, the program is not ticking and the pass
//     runs anyway.
func NextPass(f PassFacts) PassDecision {
	if f.ServerOff {
		return PassDecision{Why: "server off"}
	}
	var want time.Time
	why := ""
	for _, p := range f.Wanted {
		if p.At.After(f.LabNow) || !p.At.After(f.LastPass) {
			continue
		}
		if p.At.After(want) {
			want, why = p.At, "after "+p.What
		}
	}
	if want.IsZero() && f.Every > 0 {
		base := f.LastPass
		if f.Arrived.After(base) {
			base = f.Arrived
		}
		if !base.IsZero() && !f.LabNow.Before(base.Add(f.Every)) {
			want, why = base.Add(f.Every), fmt.Sprintf("every %v", f.Every)
		}
	}
	if want.IsZero() {
		return PassDecision{Why: "nothing due"}
	}
	need := want
	if f.Arrived.After(need) {
		need = f.Arrived
	}
	if !f.Heartbeat.Before(need) {
		return PassDecision{Run: true, For: want, Why: why}
	}
	settle := f.Settle
	if settle <= 0 {
		settle = DefaultPassSettle
	}
	if f.LabNow.Sub(need) >= settle {
		return PassDecision{Run: true, For: want, Why: fmt.Sprintf("%s; no heartbeat since %s for %v: the program is not ticking", why, buildinfo.TS(need), settle)}
	}
	return PassDecision{Wait: true, For: want, Why: fmt.Sprintf("%s; waiting for a heartbeat at or after %s", why, buildinfo.TS(need))}
}
