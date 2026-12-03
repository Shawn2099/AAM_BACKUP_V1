package watchdog

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/winsys"
)

// This file holds every watchdog decision as pure functions: no I/O and no time.Now(); the time is passed in
// (ARCHITECTURE s14, P94, P95, P98, P102). watchdog.go only gathers the facts and applies the results.

const (
	// StaleAfter: a heartbeat older than this is a stale reading (P102).
	StaleAfter = 30 * time.Minute
	// StaleReadingsToKill: consecutive stale readings needed before a kill (P102). One alone never kills.
	StaleReadingsToKill = 2
	// StaleChainMax: a stale reading chains to the previous one only if that one is at most this old. The task
	// runs every 10 minutes; a longer gap (sleep, clock jump, task not firing) starts the count again.
	StaleChainMax = 25 * time.Minute
	// StopPendingKill: STOP_PENDING longer than this is treated as frozen (ARCHITECTURE s14).
	StopPendingKill = 10 * time.Minute
	// StartLimit: the watchdog starts the service at most once in this period (P94, P102).
	StartLimit = 24 * time.Hour
	// MorningHour: the morning check runs on the first pass at or after this IST hour, once a day (P102).
	MorningHour = 7
	// FallbackRepeat: a direct (fallback) mail of one kind is sent at most once in this period.
	FallbackRepeat = 24 * time.Hour
	// FallbackSlot: with no writable state the fallback limit cannot be stored, so direct mail is sent only in
	// this slot after MorningHour IST (one 10-minute task period, so about once a day).
	FallbackSlot = 10 * time.Minute
)

// AlertKind names one watchdog alert. It is also the key of State.Alerts.
type AlertKind string

const (
	// AlertStoppedAgain: the service is stopped again within 24 h of a watchdog start; not started (SVC01).
	AlertStoppedAgain AlertKind = "stopped_again"
	// AlertStartFailed: the watchdog's start attempt failed (SVC01).
	AlertStartFailed AlertKind = "start_failed"
	// AlertKilledFrozen: the running service had a stale heartbeat twice in a row and was killed (SVC04).
	AlertKilledFrozen AlertKind = "killed_frozen"
	// AlertKilledStopPending: the service was in STOP_PENDING over 10 minutes and was killed (SVC02).
	AlertKilledStopPending AlertKind = "killed_stop_pending"
	// AlertMissed: the morning check found destinations with no good backup since they were last due (SYS03).
	AlertMissed AlertKind = "missed"
	// AlertDBUnreadable: the database could not be opened or read (SYS11).
	AlertDBUnreadable AlertKind = "db_unreadable"
	// AlertConfigInvalid: the settings file could not be loaded (SYS12).
	AlertConfigInvalid AlertKind = "config_invalid"
	// AlertStateUnwritable: the state file cannot be written, so nothing is started or killed (SYS15).
	AlertStateUnwritable AlertKind = "state_unwritable"
)

// Code returns the fault code used for kind's mail.
func (k AlertKind) Code() string {
	switch k {
	case AlertStoppedAgain, AlertStartFailed:
		return faults.CodeSVC01
	case AlertKilledFrozen:
		return faults.CodeSVC04
	case AlertKilledStopPending:
		return faults.CodeSVC02
	case AlertMissed:
		return faults.CodeSYS03
	case AlertDBUnreadable:
		return faults.CodeSYS11
	case AlertConfigInvalid:
		return faults.CodeSYS12
	default:
		return faults.CodeSYS15
	}
}

// Input is everything the service decision looks at, gathered by the shell.
type Input struct {
	Now time.Time
	// Maintenance: a fresh maintenance.flag exists (an upgrade or restore is stopping the service on purpose).
	Maintenance bool
	// QueryOK: the service state could be read. When false nothing is started or killed.
	QueryOK   bool
	Service   winsys.State
	StartType string // "automatic" | "manual" | "disabled"
	PID       uint32
	// HeartbeatOK: the heartbeat file was read and parsed; HeartbeatAt is its time.
	HeartbeatOK bool
	HeartbeatAt time.Time
	// State is the state file as loaded (or a fresh one).
	State State
	// StateReset: the state file was unreadable and a fresh one was written this pass. No start this pass, so a
	// file that keeps going bad cannot cause a restart loop.
	StateReset bool
}

// Plan is the result of Decide: what to do this pass and the state to write before doing it.
type Plan struct {
	Start   bool
	Kill    bool
	KillPID uint32
	// KillAlert is the alert to raise once the kill succeeded.
	KillAlert AlertKind
	// Alerts are raised this pass.
	Alerts []AlertKind
	// ServiceHealthy: running with a fresh heartbeat. Closes the service alert and counts as "still running" for
	// the morning check (P95).
	ServiceHealthy bool
	// HeartbeatFresh: the heartbeat is at most StaleAfter old (or dated in the future).
	HeartbeatFresh bool
	// State must be written before Start or Kill is carried out.
	State State
	// Notes explain the decision for the log.
	Notes []string
}

// HeartbeatFresh reports whether a heartbeat read at now is fresh. A heartbeat dated in the future (the clock
// went back) is not stale. A missing or unreadable heartbeat is not fresh.
func HeartbeatFresh(ok bool, at, now time.Time) bool {
	if !ok {
		return false
	}
	return now.Sub(at) <= StaleAfter
}

// recentStart reports whether last is a watchdog start within StartLimit of now. A start dated in the future
// (clock went back) counts as recent, unless it is more than StartLimit ahead: then it is ignored, so a large
// backward clock step cannot block starts for ever.
func recentStart(last, now time.Time) bool {
	if last.IsZero() {
		return false
	}
	d := now.Sub(last)
	if d >= 0 {
		return d < StartLimit
	}
	return -d <= StartLimit
}

// Decide is the service rule of one pass (stopped, frozen, stop-pending).
func Decide(in Input) Plan {
	now := in.Now
	st := in.State.clone()
	st.LastRun = now
	p := Plan{HeartbeatFresh: HeartbeatFresh(in.HeartbeatOK, in.HeartbeatAt, now)}

	if !in.QueryOK {
		p.Notes = append(p.Notes, "service state unknown: nothing started or killed")
		p.State = st
		return p
	}
	if in.Service != winsys.StateStopPending {
		st.StopPendingSince = time.Time{}
	}
	if in.Service != winsys.StateRunning {
		st.StaleCount, st.StalePID, st.LastStaleAt = 0, 0, time.Time{}
	}

	switch in.Service {
	case winsys.StateNotInstalled:
		p.Notes = append(p.Notes, "service not installed")

	case winsys.StateStopped:
		switch {
		case in.StartType != "automatic":
			p.Notes = append(p.Notes, "service stopped, start type "+in.StartType+": never started by the watchdog")
		case in.Maintenance:
			p.Notes = append(p.Notes, "service stopped under a fresh maintenance flag: not started")
		case in.StateReset:
			p.Notes = append(p.Notes, "state file was reset this pass: start deferred to the next pass")
		case recentStart(st.LastStart, now):
			p.Alerts = append(p.Alerts, AlertStoppedAgain)
			p.Notes = append(p.Notes, "service stopped again within 24 h of the watchdog start at "+buildinfo.TS(st.LastStart)+": not started")
		default:
			p.Start = true
			st.LastStart = now
			p.Notes = append(p.Notes, "service stopped: starting it (once per 24 h)")
		}

	case winsys.StateStopPending:
		if st.StopPendingSince.IsZero() || st.StopPendingSince.After(now) {
			st.StopPendingSince = now
			p.Notes = append(p.Notes, "service stop pending: first sighting")
			break
		}
		if now.Sub(st.StopPendingSince) <= StopPendingKill {
			p.Notes = append(p.Notes, "service stop pending since "+buildinfo.TS(st.StopPendingSince))
			break
		}
		switch {
		case in.Maintenance:
			p.Notes = append(p.Notes, "service stop pending over 10 min under a fresh maintenance flag: not killed")
		case in.PID == 0:
			p.Notes = append(p.Notes, "service stop pending over 10 min but no PID: not killed")
		default:
			p.Kill, p.KillPID, p.KillAlert = true, in.PID, AlertKilledStopPending
			st.StopPendingSince = time.Time{}
			p.Notes = append(p.Notes, fmt.Sprintf("service stop pending over 10 min: killing pid %d", in.PID))
		}

	case winsys.StateRunning:
		if p.HeartbeatFresh {
			st.StaleCount, st.StalePID, st.LastStaleAt = 0, 0, time.Time{}
			p.ServiceHealthy = true
			break
		}
		chained := st.StaleCount > 0 && st.StalePID == in.PID && !st.LastStaleAt.IsZero() &&
			!st.LastStaleAt.After(now) && now.Sub(st.LastStaleAt) <= StaleChainMax
		if chained {
			st.StaleCount++
		} else {
			st.StaleCount = 1
		}
		st.StalePID, st.LastStaleAt = in.PID, now
		if !in.HeartbeatOK {
			p.Notes = append(p.Notes, fmt.Sprintf("heartbeat missing or unreadable (stale reading %d)", st.StaleCount))
		} else {
			p.Notes = append(p.Notes, fmt.Sprintf("heartbeat %s is stale (reading %d)", buildinfo.TS(in.HeartbeatAt), st.StaleCount))
		}
		if st.StaleCount < StaleReadingsToKill {
			break
		}
		switch {
		case in.Maintenance:
			p.Notes = append(p.Notes, "frozen under a fresh maintenance flag: not killed")
		case in.PID == 0:
			p.Notes = append(p.Notes, "frozen but no PID: not killed")
		default:
			p.Kill, p.KillPID, p.KillAlert = true, in.PID, AlertKilledFrozen
			st.StaleCount, st.StalePID, st.LastStaleAt = 0, 0, time.Time{}
			p.Notes = append(p.Notes, fmt.Sprintf("frozen (stale heartbeat on two checks in a row): killing pid %d", in.PID))
		}

	default:
		p.Notes = append(p.Notes, "service in a transitional state: no action")
	}
	p.State = st
	return p
}

// GateUnwritable is applied when the state could not be written: nothing is started or killed, so a bad state
// file can never cause a restart loop; the state alert is raised instead.
func GateUnwritable(p Plan) Plan {
	if p.Start || p.Kill {
		p.Notes = append(p.Notes, "state file not writable: start or kill withheld")
	}
	p.Start, p.Kill, p.KillPID, p.KillAlert = false, false, 0, ""
	p.Alerts = append(append([]AlertKind(nil), p.Alerts...), AlertStateUnwritable)
	return p
}

// istDate returns the IST calendar date of t.
func istDate(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2006-01-02")
}

// MorningDue reports whether the morning check should run now: at or after MorningHour IST, and not yet done on
// this IST date.
func MorningDue(now time.Time, lastDate string) bool {
	if now.In(buildinfo.IST()).Hour() < MorningHour {
		return false
	}
	return istDate(now) != lastDate
}

// MorningDate is the value to store in State.LastMorningCheck after a completed morning check.
func MorningDate(now time.Time) string { return istDate(now) }

// FallbackAllowed reports whether a direct mail of kind may be sent now. With a writable state the limit is
// one per FallbackRepeat (a time in the future, from a clock step, does not block). Without one, only in the
// FallbackSlot after MorningHour IST.
func FallbackAllowed(kind AlertKind, now time.Time, st State, stateWritable bool) bool {
	if !stateWritable {
		l := now.In(buildinfo.IST())
		slotStart := time.Date(l.Year(), l.Month(), l.Day(), MorningHour, 0, 0, 0, buildinfo.IST())
		return !l.Before(slotStart) && l.Before(slotStart.Add(FallbackSlot))
	}
	last, ok := st.Alerts[string(kind)]
	if !ok || last.IsZero() || last.After(now) {
		return true
	}
	return now.Sub(last) >= FallbackRepeat
}

// RunRow is the part of a backup run row the morning check reads.
type RunRow struct {
	Status    string
	Reason    string
	StartedAt time.Time // zero if not started
}

// DestInput is one scheduled destination for the morning check.
type DestInput struct {
	Name     string // "cloud" | "nas"
	Schedule string
	// Rows are the destination's backup rows started at or after LastDue, plus its RUNNING rows.
	Rows []RunRow
}

// DestResult is the morning-check verdict for one destination.
type DestResult struct {
	Name   string
	Due    time.Time // zero if the schedule is unreadable
	Missed bool
	Why    string
}

// LastDue returns when a backup with schedule spec was last due at or before now.
func LastDue(spec string, now time.Time) (time.Time, error) {
	sp, err := schedule.Parse(spec)
	if err != nil {
		return time.Time{}, err
	}
	return schedule.Latest(sp, now), nil
}

// firstUploadReason is the status_reason of a pass that stopped because the first upload continues the next
// night (status.ReasonAllowed). Such a pass is progress, not a missed backup (build step 11).
const firstUploadReason = "first_upload"

// EvaluateDest decides whether destination d missed its last due backup at now. installedAt (zero if unknown)
// before the due time is required for a miss: nothing was due before the program was installed. serviceAlive
// is "running with a fresh heartbeat": a RUNNING row then means the backup is still making progress (P95).
func EvaluateDest(d DestInput, now, installedAt time.Time, serviceAlive bool) DestResult {
	res := DestResult{Name: d.Name}
	due, err := LastDue(d.Schedule, now)
	if err != nil {
		res.Missed, res.Why = true, "schedule unreadable: "+err.Error()
		return res
	}
	res.Due = due
	if !installedAt.IsZero() && installedAt.After(due) {
		res.Why = "installed after the last due time"
		return res
	}
	running, firstUpload := false, false
	for _, r := range d.Rows {
		st := status.Status(r.Status)
		started := !r.StartedAt.IsZero() && !r.StartedAt.Before(due)
		if started && status.IsGood("backup", st) {
			res.Why = "good run since " + buildinfo.TS(due)
			return res
		}
		if st == status.Running {
			running = true
		}
		if started && r.Reason == firstUploadReason {
			firstUpload = true
		}
	}
	switch {
	case running && serviceAlive:
		res.Why = "backup still running with a fresh heartbeat"
	case firstUpload:
		res.Why = "first upload continues"
	default:
		res.Missed, res.Why = true, "no good run since "+buildinfo.TS(due)
	}
	return res
}

// MergeMissed adds this morning's missed destinations to the recorded ones, keeping each one's earliest due time.
// A destination with an unreadable schedule is recorded at now.
func MergeMissed(recorded map[string]time.Time, results []DestResult, now time.Time) map[string]time.Time {
	out := make(map[string]time.Time, len(recorded)+len(results))
	for k, v := range recorded {
		out[k] = v
	}
	for _, r := range results {
		if !r.Missed {
			continue
		}
		due := r.Due
		if due.IsZero() {
			due = now
		}
		if old, ok := out[r.Name]; !ok || due.Before(old) {
			out[r.Name] = due
		}
	}
	return out
}

// StillMissed returns the recorded destinations that are still configured and have no good run started at or
// after their recorded due time. When it returns an empty map the missed alert is resolved.
func StillMissed(recorded map[string]time.Time, rows map[string][]RunRow, configured map[string]bool) map[string]time.Time {
	out := map[string]time.Time{}
	for name, due := range recorded {
		if !configured[name] {
			continue
		}
		good := false
		for _, r := range rows[name] {
			if !r.StartedAt.IsZero() && !r.StartedAt.Before(due) && status.IsGood("backup", status.Status(r.Status)) {
				good = true
				break
			}
		}
		if !good {
			out[name] = due
		}
	}
	return out
}

// MissedVars builds the mail variables of the one combined missed-backup mail (P8): a single destination is
// named by "target"; several are listed in "last_good" with their due times.
func MissedVars(results []DestResult) map[string]string {
	var missed []DestResult
	for _, r := range results {
		if r.Missed {
			missed = append(missed, r)
		}
	}
	sort.Slice(missed, func(i, j int) bool { return missed[i].Name < missed[j].Name })
	when := func(r DestResult) string {
		if r.Due.IsZero() {
			return "its schedule could not be read"
		}
		return r.Due.In(buildinfo.IST()).Format("02 Jan 2006 15:04") + " IST"
	}
	switch len(missed) {
	case 0:
		return nil
	case 1:
		return map[string]string{
			"target":    missed[0].Name,
			"last_good": "its scheduled time (" + when(missed[0]) + ")",
		}
	default:
		parts := make([]string, len(missed))
		for i, r := range missed {
			parts[i] = faults.TargetPhrase(r.Name) + ": " + when(r)
		}
		names := make([]string, len(missed))
		for i, r := range missed {
			names[i] = r.Name
		}
		return map[string]string{
			"target":    strings.Join(names, ","),
			"last_good": "their scheduled times (" + strings.Join(parts, "; ") + ")",
		}
	}
}
