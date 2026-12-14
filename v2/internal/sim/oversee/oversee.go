//go:build sim

// Package oversee is the overseer of a long harness lane (L20, docs/HARNESS.md section 4a): pure checks that
// the simulated office, the harness's events and the lane's sizes behave as planned, day by day, and that
// the lane is alive between days. The harness (aamsim run, each morning) and the detached loop
// (aamsim oversee) gather the facts; these functions only judge them, so they are table-tested.
//
// A check gives "ok", a warning (logged, the lane goes on) or a hard problem. Only a hard problem stops the
// lane, cleanly: the lane's data over its size budget, or the NAS share's free space near the product's
// 5 GiB floor (P200: the NAS is the development PC, which a real install shares). Low disk on the box only
// pauses the lane; nothing is ever deleted (owner rule: evidence is never deleted).
package oversee

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/sim/journal"
)

// Health is the overseer's verdict on one day or one look.
type Health struct {
	Warn []string `json:"warn,omitempty"`
	Hard []string `json:"hard,omitempty"`
	// Pause asks for a pause (box disk low): the lane holds until it clears.
	Pause []string `json:"pause,omitempty"`
	// Invalid makes the day DAY INVALID (audit F1): a planned event that failed, did not fire, or whose effect
	// did not happen. The lane goes on; the day is no evidence.
	Invalid []string `json:"invalid,omitempty"`
}

// Line is the one-line form for the day table and the overseer log.
func (h Health) Line() string {
	if len(h.Invalid) > 0 {
		o := h
		o.Invalid = nil
		if rest := o.Line(); rest != "ok" {
			return "INVALID: " + strings.Join(h.Invalid, "; ") + "; " + rest
		}
		return "INVALID: " + strings.Join(h.Invalid, "; ")
	}
	switch {
	case len(h.Hard) > 0:
		return "HARD: " + strings.Join(h.Hard, "; ") + warnTail(h.Warn)
	case len(h.Pause) > 0:
		return "PAUSE: " + strings.Join(h.Pause, "; ") + warnTail(h.Warn)
	case len(h.Warn) > 0:
		return "warn: " + strings.Join(h.Warn, "; ")
	}
	return "ok"
}

func warnTail(w []string) string {
	if len(w) == 0 {
		return ""
	}
	return "; warn: " + strings.Join(w, "; ")
}

func (h *Health) merge(o Health) {
	h.Warn = append(h.Warn, o.Warn...)
	h.Hard = append(h.Hard, o.Hard...)
	h.Pause = append(h.Pause, o.Pause...)
	h.Invalid = append(h.Invalid, o.Invalid...)
}

// PlannedEvent is one dated event the scenario plans for the day.
type PlannedEvent struct {
	Name string    // as the harness names it, "day 12 events[3] server power_cut"
	At   time.Time // lab time it is due ("" time: triggered by the trace, may not fire)
	Trig bool      // triggered by a trace step: it fires only if the program reaches the step
}

// DayInput is what the morning judgment knows about one lab day (day start to the next day start).
type DayInput struct {
	Day                 int
	Date                time.Time // lab midnight of the day
	Workday             bool      // a staff working day (not Sunday, not a holiday)
	Recs                []journal.Rec
	Planned             []PlannedEvent
	Fired               []string  // names of the harness's events that ran that day without an error
	Failed              []string  // the harness's event errors of the day, "<name>: <error>" (F1)
	OfficeEv            []string  // office events planned that day (event names)
	MorningAt, JudgedAt time.Time // when the morning judgment was due and when it ran (lab)
}

// CheckDay judges the day's activity against the plan.
func CheckDay(in DayInput) Health {
	var h Health
	staff := 0
	officeNotes := ""
	for _, r := range in.Recs {
		if r.T.Before(in.Date) || !r.T.Before(in.Date.AddDate(0, 0, 1)) {
			continue
		}
		isStaff := strings.HasPrefix(r.Actor, "staff")
		switch r.Op {
		case journal.OpWrite, journal.OpDelete, journal.OpRename:
			if isStaff {
				staff++
			}
		case journal.OpNote:
			if r.Actor == "event" || strings.HasPrefix(r.Note, "event day") {
				officeNotes += r.Note + "\n"
			}
		}
	}
	if in.Workday && staff == 0 {
		h.Warn = append(h.Warn, "a working day with no staff file action")
	}
	if !in.Workday && staff > 20 {
		h.Warn = append(h.Warn, fmt.Sprintf("a day off with %d staff file actions", staff))
	}
	for _, ev := range in.OfficeEv {
		if !strings.Contains(officeNotes, "office "+ev) {
			h.Warn = append(h.Warn, "office event "+ev+" planned but not seen in the journal")
		}
	}
	// F1: an event counts as fired only when it ran without an error; a trace-triggered event only when its
	// trigger fired (arming it is not firing it). Every error, and every planned event that did not fire,
	// makes the day invalid.
	fired := map[string]bool{}
	for _, f := range in.Fired {
		fired[strings.TrimSuffix(f, " (resumed)")] = true
	}
	for _, f := range in.Failed {
		h.Invalid = append(h.Invalid, "event failed: "+f)
	}
	for _, p := range in.Planned {
		if fired[p.Name] {
			continue
		}
		failed := false
		for _, f := range in.Failed {
			failed = failed || strings.HasPrefix(f, p.Name+":")
		}
		switch {
		case failed:
		case p.Trig:
			h.Invalid = append(h.Invalid, "event did not fire: "+p.Name+" (its trace step did not come before the morning judgment)")
		default:
			h.Invalid = append(h.Invalid, "event did not fire: "+p.Name)
		}
	}
	if !in.MorningAt.IsZero() && !in.JudgedAt.IsZero() {
		if d := in.JudgedAt.Sub(in.MorningAt); d < -time.Minute || d > 30*time.Minute {
			h.Warn = append(h.Warn, fmt.Sprintf("the morning judgment ran %v from its time (lab clock not sane?)", d.Round(time.Second)))
		}
	}
	return h
}

// OpenHandles lists handles (locks, denies) still open at t that were opened more than maxAge before it:
// a holder the office forgot (warning; a planned long deny is listed in allow).
func OpenHandles(recs []journal.Rec, t time.Time, maxAge time.Duration, allow func(journal.Rec) bool) Health {
	open := map[string]journal.Rec{}
	for _, r := range recs {
		if r.T.After(t) {
			break
		}
		switch r.Op {
		case journal.OpLock, journal.OpDeny:
			open[r.Handle] = r
		case journal.OpUnlock, journal.OpAllow:
			delete(open, r.Handle)
		}
	}
	var h Health
	var keys []string
	for k := range open {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r := open[k]
		if t.Sub(r.T) > maxAge && (allow == nil || !allow(r)) {
			h.Warn = append(h.Warn, fmt.Sprintf("%s %s on %s open since %s", r.Op, r.Kind, r.Path, r.T.Format("2006-01-02 15:04")))
		}
	}
	return h
}

// Sizes are the lane's data sizes in bytes.
type Sizes struct {
	Source, NAS, Cloud, Evidence int64
	NASFree                      int64 // free bytes on the NAS share's disk (-1: unknown)
	BoxFree                      int64 // free bytes on the box's lab drive (-1: unknown)
}

// Budget are the limits (bytes).
type Budget struct {
	Total    int64 // source + NAS + cloud + evidence (owner: under 2 GB for the two years)
	NAS      int64 // the NAS lane folder plus evidence on the share (dev PC has little room)
	NASFloor int64 // stop when the share's free space falls below this (product refuses below 5 GiB)
	BoxFloor int64 // pause when the box's lab drive has less free space than this
}

// DefaultBudget is L20's.
var DefaultBudget = Budget{Total: 2 << 30, NAS: 1200 << 20, NASFloor: 5632 << 20, BoxFloor: 5 << 30}

// BudgetFor is the budget of a lane: a remote-NAS lane (its data on the dev PC's small share) gets L20's
// size caps; a local lane (NAS and bucket stand-ins on the box) has no size cap, only the box free-space floor.
func BudgetFor(nasRemote bool) Budget {
	if nasRemote {
		return DefaultBudget
	}
	return Budget{BoxFloor: DefaultBudget.BoxFloor}
}

// CheckSizes judges the sizes. Over 80% of a budget is a warning; over it is hard. Low free space (NAS share,
// box lab drive) is a pause.
func CheckSizes(s Sizes, b Budget) Health {
	var h Health
	mb := func(n int64) string { return fmt.Sprintf("%.0f MB", float64(n)/(1<<20)) }
	total := s.Source + s.NAS + s.Cloud + s.Evidence
	switch {
	case b.Total > 0 && total > b.Total:
		h.Hard = append(h.Hard, fmt.Sprintf("lane data %s over the budget %s", mb(total), mb(b.Total)))
	case b.Total > 0 && total*10 > b.Total*8:
		h.Warn = append(h.Warn, fmt.Sprintf("lane data %s over 80%% of %s", mb(total), mb(b.Total)))
	}
	onShare := s.NAS + s.Evidence
	switch {
	case b.NAS > 0 && onShare > b.NAS:
		h.Hard = append(h.Hard, fmt.Sprintf("NAS lane folder and evidence %s over the budget %s", mb(onShare), mb(b.NAS)))
	case b.NAS > 0 && onShare*10 > b.NAS*8:
		h.Warn = append(h.Warn, fmt.Sprintf("NAS lane folder and evidence %s over 80%% of %s", mb(onShare), mb(b.NAS)))
	}
	if s.NASFree >= 0 && b.NASFloor > 0 {
		switch {
		case s.NASFree < b.NASFloor:
			// A pause, not a stop (owner: if disk is tight, pause and log): the share's disk is shared with other
			// work on the NAS machine, so its free space dips and recovers. The lane holds until it is back.
			h.Pause = append(h.Pause, fmt.Sprintf("NAS share free %s under %s (the product refuses the NAS below 5 GiB)", mb(s.NASFree), mb(b.NASFloor)))
		case s.NASFree < b.NASFloor+(1<<30):
			h.Warn = append(h.Warn, fmt.Sprintf("NAS share free %s near the floor", mb(s.NASFree)))
		}
	}
	if s.BoxFree >= 0 && b.BoxFloor > 0 && s.BoxFree < b.BoxFloor {
		h.Pause = append(h.Pause, fmt.Sprintf("box lab drive free %s under %s", mb(s.BoxFree), mb(b.BoxFloor)))
	}
	return h
}

// Liveness is what the detached loop sees of a running lane.
type Liveness struct {
	Now           time.Time // real
	LogChanged    time.Time // last real change of the harness log (aamsim.log)
	HarnessAlive  bool      // an aamsim run of the lane is alive
	LauncherAlive bool
	Held          bool          // the lab clock is held (a pause)
	RcloneAge     time.Duration // age of the oldest lane rclone.exe (0: none)
}

// CheckLive judges liveness.
func CheckLive(l Liveness, stall time.Duration) Health {
	var h Health
	if !l.LauncherAlive {
		h.Warn = append(h.Warn, "the launcher is not running")
	}
	if l.HarnessAlive && !l.Held && !l.LogChanged.IsZero() && l.Now.Sub(l.LogChanged) > stall {
		h.Warn = append(h.Warn, fmt.Sprintf("stall: the harness log has not changed for %v", l.Now.Sub(l.LogChanged).Round(time.Minute)))
	}
	if l.RcloneAge > 3*time.Hour {
		h.Warn = append(h.Warn, fmt.Sprintf("a lane rclone.exe has run for %v", l.RcloneAge.Round(time.Minute)))
	}
	return h
}

// Merge joins several healths.
func Merge(hs ...Health) Health {
	var out Health
	for _, h := range hs {
		out.merge(h)
	}
	return out
}

// PauseOver reports whether a size pause can be lifted: both free spaces are back above their floor with a
// margin (unknown counts as fine).
func PauseOver(s Sizes, b Budget) bool {
	return (s.NASFree < 0 || s.NASFree > b.NASFloor+(512<<20)) && (s.BoxFree < 0 || s.BoxFree > b.BoxFloor+(1<<30))
}
