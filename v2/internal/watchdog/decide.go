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
	// StaleMinGap: a stale reading less than this after the previous one neither counts nor resets the count.
	// Two passes seconds apart (catch-up after wake next to a repetition, a hand-run pass, the boot trigger)
	// would otherwise both see the same old heartbeat and kill a healthy service (review finding A).
	StaleMinGap = 5 * time.Minute
	// PassGapMax: a pass more than this after the previous pass (wake from sleep, catch-up, boot, clock jump) is
	// "after a long gap": its stale reading only starts a new count, it never completes one (review finding A).
	PassGapMax = 15 * time.Minute
	// FutureHeartbeatMax: a heartbeat dated more than this in the future, and unchanged since the previous
	// pass, is stale: the service has not written since the clock went back (review finding L).
	FutureHeartbeatMax = 30 * time.Minute
	// FrozenKillLimit: the watchdog kills a frozen service at most once in this period. A second freeze in the
	// period is alerted (SVC03) and left alone, so a heartbeat that cannot be written (disk full, permissions)
	// does not cause a kill every 20 minutes (review finding I).
	FrozenKillLimit = 24 * time.Hour
	// StopPendingKill: STOP_PENDING longer than this is treated as frozen (ARCHITECTURE s14).
	StopPendingKill = 10 * time.Minute
	// StoppedGrace: the watchdog acts on a STOPPED service (start, or "stopped again" alert) only after it has
	// been seen stopped for this long. Windows recovery restarts after 1, 5 and 15 minutes and the delayed
	// auto-start runs a few minutes after boot; during those waits the SCM reports STOPPED (review finding H).
	StoppedGrace = 16 * time.Minute
	// StartPendingAlert: START_PENDING longer than this is alerted, never killed: startup may be migrating a
	// large database (review finding N).
	StartPendingAlert = 30 * time.Minute
	// StartLimit: the watchdog starts the service at most once in this period (P94, P102).
	StartLimit = 24 * time.Hour
	// MorningHour: the morning check runs on the first pass at or after this IST hour, once a day (P102), with
	// the default night window. It is MorningAfter after the window's end (2.1 B7): MorningMinute gives it for
	// the configured window.
	MorningHour = 7
	// MorningAfter: the morning check follows the night window's end by this much (2.1 B7: 07:00 for 06:00).
	MorningAfter = time.Hour
	// FallbackRepeat: a direct (fallback) mail of one kind is sent at most once in this period.
	FallbackRepeat = 24 * time.Hour
	// FallbackSlot: with no writable state the fallback limit cannot be stored, so direct mail is sent only in
	// this slot after MorningHour IST. It is longer than one 10-minute task period, so a late pass cannot miss
	// it; two passes in it give two mails, which is better than none for a critical alert (review finding K).
	FallbackSlot = 15 * time.Minute
	// PendingMailMaxAge: a kill mail not delivered within this period is dropped (review finding D).
	PendingMailMaxAge = 24 * time.Hour
)

// AlertKind names one watchdog alert. It is also the key of State.Alerts.
type AlertKind string

const (
	// AlertStoppedAgain: the service is stopped again within 24 h of a watchdog start; not started (SVC01).
	AlertStoppedAgain AlertKind = "stopped_again"
	// AlertStartFailed: the watchdog's start attempt failed (SVC01).
	AlertStartFailed AlertKind = "start_failed"
	// AlertStartStuck: the service has been in START_PENDING over StartPendingAlert; not killed (SVC01).
	AlertStartStuck AlertKind = "start_stuck"
	// AlertKilledFrozen: the running service had a stale heartbeat twice in a row and was killed (SVC04).
	AlertKilledFrozen AlertKind = "killed_frozen"
	// AlertFrozenAgain: frozen again within FrozenKillLimit of a watchdog kill; not killed (SVC03).
	AlertFrozenAgain AlertKind = "frozen_again"
	// AlertKilledStopPending: the service was in STOP_PENDING over 10 minutes and was killed (SVC02).
	AlertKilledStopPending AlertKind = "killed_stop_pending"
	// AlertMissed: the morning check found destinations with no good backup since they were last due (SYS03).
	AlertMissed AlertKind = "missed"
	// AlertDBUnreadable: the database could not be opened or read (SYS11).
	AlertDBUnreadable AlertKind = "db_unreadable"
	// AlertConfigInvalid: the settings file could not be loaded (SYS12).
	AlertConfigInvalid AlertKind = "config_invalid"
	// AlertStateUnwritable: the state file cannot be read or written, so nothing is started or killed (SYS15).
	AlertStateUnwritable AlertKind = "state_unwritable"
)

// Code returns the fault code used for kind's mail.
func (k AlertKind) Code() string {
	switch k {
	case AlertStoppedAgain, AlertStartFailed, AlertStartStuck:
		return faults.CodeSVC01
	case AlertKilledFrozen:
		return faults.CodeSVC04
	case AlertFrozenAgain:
		return faults.CodeSVC03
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

// IsKillAlert reports whether k reports a kill: a one-off WARNING mail, retried from State.PendingMail.
func (k AlertKind) IsKillAlert() bool {
	return k == AlertKilledFrozen || k == AlertKilledStopPending
}

// Input is everything the service decision looks at, gathered by the shell.
type Input struct {
	Now time.Time
	// Maintenance: a fresh maintenance.flag exists, or one exists that cannot be read (MaintenanceActive).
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
	// StateReset: the state file could not be parsed and a fresh one was written this pass. No start this pass,
	// so a file that keeps going bad cannot cause a restart loop.
	StateReset bool
	// StateUnreadable: the state file exists but could not be read (locked, access denied). Its content is
	// unknown, so nothing is started or killed this pass and the file is not overwritten (review finding E).
	StateUnreadable bool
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
	// HeartbeatFresh: the heartbeat is at most StaleAfter old (or dated in the future within the limits of
	// HeartbeatFresh).
	HeartbeatFresh bool
	// State must be written before Start or Kill is carried out.
	State State
	// Notes explain the decision for the log.
	Notes []string
}

// HeartbeatFresh reports whether a heartbeat read at now is fresh. A missing or unreadable heartbeat is not
// fresh. A heartbeat dated in the future (the clock went back) is fresh, unless it is more than
// FutureHeartbeatMax ahead and has the same value as on the previous pass (prevSeen): then the service has not
// written since, and a frozen service would otherwise go unnoticed for as long as the clock step (finding L).
func HeartbeatFresh(ok bool, at, now, prevSeen time.Time) bool {
	if !ok {
		return false
	}
	d := now.Sub(at)
	if d >= 0 {
		return d <= StaleAfter
	}
	return -d <= FutureHeartbeatMax || !at.Equal(prevSeen)
}

// recentWithin reports whether last is within limit of now. A time in the future (clock went back) counts as
// recent, unless it is more than limit ahead: then it is ignored, so a large backward clock step cannot block
// for ever.
func recentWithin(last, now time.Time, limit time.Duration) bool {
	if last.IsZero() {
		return false
	}
	d := now.Sub(last)
	if d >= 0 {
		return d < limit
	}
	return -d <= limit
}

// recentStart reports whether last is a watchdog start within StartLimit of now.
func recentStart(last, now time.Time) bool { return recentWithin(last, now, StartLimit) }

// MaintenanceActive decides whether the maintenance flag counts as present (review finding F). A flag that
// was read counts when fresh. A flag that exists but cannot be read counts as present (fail closed: an upgrade
// may be writing it), unless its file time is known and older than the flag's maximum age, so a stuck,
// unreadable old file cannot block the watchdog for ever.
func MaintenanceActive(fresh bool, readErr error, modTime time.Time, now time.Time, maxAge time.Duration) bool {
	if readErr == nil {
		return fresh
	}
	if modTime.IsZero() {
		return true
	}
	age := now.Sub(modTime)
	return age < maxAge && age > -maxAge
}

// A database that does not answer in time (a saturated disk: the domain-controller promotion of 2026-12-14
// kept it 100 % busy for about 30 minutes) is not damaged. The watchdog alerts SYS11 for it only when it keeps
// failing: DBTimeoutAlertPasses passes in a row, or for DBTimeoutAlertAfter (P306). Passes run every 10 minutes.
const (
	DBTimeoutAlertPasses = 3
	DBTimeoutAlertAfter  = 30 * time.Minute
	// DBOpenLimit bounds the database open (its quick_check) within the pass (DefaultMaxRuntime), so a slow disk
	// leaves the pass time to save its state and send a mail. The 2026-12-14 open used up the whole pass, and the
	// alert mail after it failed with the same expired deadline.
	DBOpenLimit = 90 * time.Second
	// DeliverReserve is the end of the pass that the database part (open, closing, morning check) never uses: the
	// alerts and the state save always have it, also when every database read hangs on a slow disk. Without it a
	// slow read after a fast open used up the pass, and the SYS11 mail of the third timeout failed on the same
	// expired deadline. It is at most a quarter of the pass (a shorter MaxRuntime in tests).
	DeliverReserve = 45 * time.Second
)

// DBTimeoutAlert records one pass whose database did not answer in time and reports whether SYS11 is alerted
// now (P306). prevRun is the previous pass: after a long gap (PassGapMax: the server was off, or the first
// pass) the timeouts are not in a row, so the count starts again.
func DBTimeoutAlert(st State, prevRun, now time.Time) (State, bool) {
	out := st.clone()
	longGap := prevRun.IsZero() || prevRun.After(now) || now.Sub(prevRun) > PassGapMax
	if longGap || out.DBTimeouts <= 0 || out.DBTimeoutSince.IsZero() || out.DBTimeoutSince.After(now) {
		out.DBTimeouts, out.DBTimeoutSince = 0, now
	}
	out.DBTimeouts++
	return out, out.DBTimeouts >= DBTimeoutAlertPasses || now.Sub(out.DBTimeoutSince) >= DBTimeoutAlertAfter
}

// DBOpenAlert decides whether a failed database open is alerted (SYS11). Not while a fresh maintenance flag
// says an upgrade is running, and not for a database the new program has not migrated yet: the service
// migrates it when it starts (review finding J). A damaged or unreadable database is alerted.
func DBOpenAlert(notMigrated, maintenance bool) bool {
	return !notMigrated && !maintenance
}

// Decide is the service rule of one pass (stopped, frozen, stop-pending, start-pending).
func Decide(in Input) Plan {
	now := in.Now
	st := in.State.clone()
	prevRun := in.State.LastRun
	st.LastRun = now
	// A pass long after the previous one (or the first, or one after the clock went back) never completes a
	// stale count.
	longGap := prevRun.IsZero() || prevRun.After(now) || now.Sub(prevRun) > PassGapMax
	var hb time.Time // the heartbeat value of this pass; zero when missing or unreadable
	if in.HeartbeatOK {
		hb = in.HeartbeatAt
	}
	p := Plan{HeartbeatFresh: HeartbeatFresh(in.HeartbeatOK, in.HeartbeatAt, now, in.State.LastHeartbeatAt)}
	st.LastHeartbeatAt = hb

	if !in.QueryOK {
		p.Notes = append(p.Notes, "AAM Backup state is not known. The watchdog does not start or stop AAM Backup")
		p.State = st
		return p
	}
	if in.Service != winsys.StateStopPending {
		st.StopPendingSince = time.Time{}
	}
	if in.Service != winsys.StateStopped {
		st.StoppedSince = time.Time{}
	}
	if in.Service != winsys.StateStartPending {
		st.StartPendingSince = time.Time{}
	}
	if in.Service != winsys.StateRunning {
		st.resetStale()
	}

	switch in.Service {
	case winsys.StateNotInstalled:
		p.Notes = append(p.Notes, "AAM Backup is not installed")

	case winsys.StateStopped:
		if st.StoppedSince.IsZero() || st.StoppedSince.After(now) {
			st.StoppedSince = now
		}
		switch {
		case in.StartType != "automatic":
			p.Notes = append(p.Notes, "AAM Backup is stopped, start type "+in.StartType+". The watchdog does not start AAM Backup with this start type")
		case in.Maintenance:
			p.Notes = append(p.Notes, "AAM Backup is stopped and the maintenance flag is on. The watchdog does not start AAM Backup")
		case in.StateReset:
			p.Notes = append(p.Notes, "The watchdog made a new state file in this check. It starts AAM Backup in the next check")
		case now.Sub(st.StoppedSince) < StoppedGrace:
			p.Notes = append(p.Notes, "AAM Backup is stopped since "+buildinfo.TS(st.StoppedSince)+". The watchdog waits for Windows recovery or the delayed start")
		case recentStart(st.LastStart, now):
			p.Alerts = append(p.Alerts, AlertStoppedAgain)
			p.Notes = append(p.Notes, "AAM Backup stopped again within 24 hours of the watchdog start at "+buildinfo.TS(st.LastStart)+". The watchdog does not start AAM Backup again")
		default:
			p.Start = true
			st.LastStart = now
			p.Notes = append(p.Notes, "AAM Backup is stopped since "+buildinfo.TS(st.StoppedSince)+". The watchdog starts AAM Backup (one time in 24 hours at most)")
		}

	case winsys.StateStartPending:
		if st.StartPendingSince.IsZero() || st.StartPendingSince.After(now) {
			st.StartPendingSince = now
			p.Notes = append(p.Notes, "AAM Backup is starting: first time the watchdog sees this")
			break
		}
		if now.Sub(st.StartPendingSince) <= StartPendingAlert {
			p.Notes = append(p.Notes, "AAM Backup is starting since "+buildinfo.TS(st.StartPendingSince))
			break
		}
		p.Alerts = append(p.Alerts, AlertStartStuck)
		p.Notes = append(p.Notes, "AAM Backup is starting since "+buildinfo.TS(st.StartPendingSince)+". The watchdog sent an alert and does not stop AAM Backup (the start can be a database update)")

	case winsys.StateStopPending:
		if st.StopPendingSince.IsZero() || st.StopPendingSince.After(now) {
			st.StopPendingSince = now
			p.Notes = append(p.Notes, "AAM Backup is stopping: first time the watchdog sees this")
			break
		}
		if now.Sub(st.StopPendingSince) <= StopPendingKill {
			p.Notes = append(p.Notes, "AAM Backup is stopping since "+buildinfo.TS(st.StopPendingSince))
			break
		}
		switch {
		case in.Maintenance:
			p.Notes = append(p.Notes, "AAM Backup is stopping for more than 10 minutes and the maintenance flag is on. The watchdog does not stop the AAM Backup process")
		case in.PID == 0:
			p.Notes = append(p.Notes, "AAM Backup is stopping for more than 10 minutes and has no process id. The watchdog does not stop the AAM Backup process")
		default:
			p.Kill, p.KillPID, p.KillAlert = true, in.PID, AlertKilledStopPending
			st.StopPendingSince = time.Time{}
			p.Notes = append(p.Notes, fmt.Sprintf("AAM Backup is stopping for more than 10 minutes. The watchdog stops the AAM Backup process (process id %d)", in.PID))
		}

	case winsys.StateRunning:
		if p.HeartbeatFresh {
			st.resetStale()
			p.ServiceHealthy = true
			break
		}
		what := "the heartbeat is missing or not readable"
		if in.HeartbeatOK {
			what = "heartbeat " + buildinfo.TS(in.HeartbeatAt) + " is stale"
			if in.HeartbeatAt.After(now) {
				what = "heartbeat " + buildinfo.TS(in.HeartbeatAt) + " is dated in the future and has not changed"
			}
		}
		switch {
		case st.StaleCount == 0 || st.StalePID != in.PID || longGap ||
			st.LastStaleAt.IsZero() || st.LastStaleAt.After(now) || now.Sub(st.LastStaleAt) > StaleChainMax ||
			!st.StaleHeartbeatAt.Equal(hb):
			// A new count: first reading, another process, a pass after a long gap, an old or future previous
			// reading, or a heartbeat that moved since that reading (the service is alive, only slow).
			st.StaleCount, st.StalePID, st.LastStaleAt, st.StaleHeartbeatAt = 1, in.PID, now, hb
			if longGap && prevRun.IsZero() {
				p.Notes = append(p.Notes, fmt.Sprintf("%s (stale reading 1)", what))
			} else if longGap {
				p.Notes = append(p.Notes, fmt.Sprintf("%s (stale reading 1: first pass after a gap since %s)", what, buildinfo.TS(prevRun)))
			} else {
				p.Notes = append(p.Notes, fmt.Sprintf("%s (stale reading 1)", what))
			}
		case now.Sub(st.LastStaleAt) < StaleMinGap:
			p.Notes = append(p.Notes, fmt.Sprintf("%s: too soon after the stale reading at %s, not counted", what, buildinfo.TS(st.LastStaleAt)))
		default:
			st.StaleCount++
			st.LastStaleAt = now
			p.Notes = append(p.Notes, fmt.Sprintf("%s, unchanged since the previous reading (stale reading %d)", what, st.StaleCount))
		}
		if st.StaleCount < StaleReadingsToKill {
			break
		}
		switch {
		case in.Maintenance:
			p.Notes = append(p.Notes, "AAM Backup is frozen and the maintenance flag is on. The watchdog does not stop the AAM Backup process")
		case in.PID == 0:
			p.Notes = append(p.Notes, "AAM Backup is frozen and has no process id. The watchdog does not stop the AAM Backup process")
		case recentWithin(st.LastFrozenKill, now, FrozenKillLimit):
			p.Alerts = append(p.Alerts, AlertFrozenAgain)
			p.Notes = append(p.Notes, "AAM Backup is frozen again within 24 hours of the watchdog stop at "+buildinfo.TS(st.LastFrozenKill)+". The watchdog sent an alert and does not stop the AAM Backup process")
		default:
			p.Kill, p.KillPID, p.KillAlert = true, in.PID, AlertKilledFrozen
			st.LastFrozenKill = now
			st.resetStale()
			p.Notes = append(p.Notes, fmt.Sprintf("AAM Backup is frozen (%s on two checks, at least 5 minutes apart). The watchdog stops the AAM Backup process (process id %d)", what, in.PID))
		}

	default:
		p.Notes = append(p.Notes, "AAM Backup is changing state (start or stop). The watchdog does nothing")
	}
	if in.StateUnreadable && (p.Start || p.Kill) {
		p.Start, p.Kill, p.KillPID, p.KillAlert = false, false, 0, ""
		p.Notes = append(p.Notes, "The watchdog cannot read its state file. It does not start or stop AAM Backup")
	}
	p.State = st
	return p
}

// PendingDue splits the undelivered kill mails into those to try now and those too old to send (dropped).
// A time in the future (clock went back) is kept and tried.
func PendingDue(pending map[string]time.Time, now time.Time) (try, drop []AlertKind) {
	keys := make([]string, 0, len(pending))
	for k := range pending {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		at := pending[k]
		if !at.After(now) && now.Sub(at) > PendingMailMaxAge {
			drop = append(drop, AlertKind(k))
			continue
		}
		try = append(try, AlertKind(k))
	}
	return try, drop
}

// GateUnwritable is applied when the state could not be written: nothing is started or killed, so a bad state
// file can never cause a restart loop; the state alert is raised instead.
func GateUnwritable(p Plan) Plan {
	if p.Start || p.Kill {
		p.Notes = append(p.Notes, "The watchdog cannot write its state file. It does not start or stop AAM Backup")
	}
	p.Start, p.Kill, p.KillPID, p.KillAlert = false, false, 0, ""
	p.Alerts = append(append([]AlertKind(nil), p.Alerts...), AlertStateUnwritable)
	return p
}

// istDate returns the IST calendar date of t.
func istDate(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2006-01-02")
}

// MorningMinute is the IST minute of the day of the morning check for night window w: MorningAfter after the
// window's end (07:00 for the default 06:00; 2.1 B7). window.end is at most 07:00, so it stays on the same day.
// The zero window, which no valid config gives, means the default.
func MorningMinute(w schedule.NightWindow) int {
	if w == (schedule.NightWindow{}) {
		w = schedule.DefaultWindow()
	}
	return w.EndHour*60 + w.EndMin + int(MorningAfter/time.Minute)
}

// MorningDue reports whether the morning check should run now: at or after MorningMinute(w) IST, and not yet done
// on this IST date.
func MorningDue(now time.Time, lastDate string, w schedule.NightWindow) bool {
	l := now.In(buildinfo.IST())
	if l.Hour()*60+l.Minute() < MorningMinute(w) {
		return false
	}
	return istDate(now) != lastDate
}

// MorningDate is the value to store in State.LastMorningCheck after a completed morning check.
func MorningDate(now time.Time) string { return istDate(now) }

// FallbackAllowed reports whether a direct mail of kind may be sent now. With a writable state the limit is
// one per FallbackRepeat (a time in the future, from a clock step, does not block). Without one, only in the
// FallbackSlot after the morning check's time for night window w (MorningMinute).
func FallbackAllowed(kind AlertKind, now time.Time, st State, stateWritable bool, w schedule.NightWindow) bool {
	if !stateWritable {
		l := now.In(buildinfo.IST())
		slotStart := time.Date(l.Year(), l.Month(), l.Day(), 0, MorningMinute(w), 0, 0, buildinfo.IST())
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
	FY           string // the year folder of the pass ("" when unknown)
	Status       string
	Reason       string
	StartedAt    time.Time // zero if not started
	ScheduledFor time.Time // the occurrence's due time; zero if unknown
	EnqueuedAt   time.Time // when the row was queued; zero if unknown (P225: queued in time or late)
	// DeadlineAt is the row's run deadline (runs.deadline_at); nil when none was set. A RUNNING or QUEUED row is
	// progress only while this is not over (#46).
	DeadlineAt *time.Time
}

// inBudget reports whether a RUNNING or QUEUED row may still count as progress at now: it has no deadline, or
// the deadline plus grace is not over (#46). A row left RUNNING from an earlier night, or queued last night
// behind a job that never finished, is past its deadline and is "seen, no progress".
func inBudget(r RunRow, now time.Time, grace time.Duration) bool {
	return r.DeadlineAt == nil || !now.After(r.DeadlineAt.Add(grace))
}

// DestInput is one scheduled destination for the morning check.
type DestInput struct {
	Name     string // "cloud" | "nas"
	Schedule string
	// Rows are the destination's backup rows started at or after LastDue, its RUNNING rows, and its QUEUED rows
	// scheduled at or after LastDue (store.BackupRowsSince).
	Rows []RunRow
	// Floor is when the destination's schedule began counting: the later of the install time and the time its
	// schedule was last changed (the tick's own floor). Nights due at or before it are not looked at (P225). Zero
	// when unknown.
	Floor time.Time
	// PrevPass is the time of the watchdog's previous pass (State.LastRun, read before this pass updated it).
	// Zero when unknown. A single not-run night is excused only when this is older than the night's due time:
	// the server was really off then (P226 c).
	PrevPass time.Time
	// DeadlineGrace is how long past its deadline a run may still be working (the runner's HardKillGrace). It is
	// added to a RUNNING or QUEUED row's DeadlineAt before the row stops counting as progress (#46).
	DeadlineGrace time.Duration
	// Window is the configured night window (cfg.Window(), 2.1 B7). It tells a MISSED budget row queued in time
	// from one queued after the night's stop (P225). The zero value, which no valid config gives, means the
	// default window 23:00-06:00.
	Window schedule.NightWindow
}

// DestResult is the morning-check verdict for one destination.
type DestResult struct {
	Name   string
	Due    time.Time // zero if the schedule is unreadable
	Missed bool
	Why    string
	// OffNights are the nights, oldest first, that no backup attempted before this morning, counted back from
	// the last due time (P225). Set only with 2 or more of them, the case that is mailed. A single night is not
	// mailed when the server was off (P226 c).
	OffNights []time.Time
	// MissedYears are the open years that did not progress (P201), sorted. Empty when the destination is fine,
	// when no year could be seen, or when the schedule is unreadable.
	MissedYears []string
}

// LastDue returns when a backup with schedule spec was last due at or before now.
func LastDue(spec string, now time.Time) (time.Time, error) {
	sp, err := schedule.Parse(spec)
	if err != nil {
		return time.Time{}, err
	}
	return schedule.Latest(sp, now), nil
}

// reasonTimeLimit is the status_reason of a PARTIAL pass that stopped at the night's time limit (P190).
const reasonTimeLimit = "time_limit"

// EvaluateDest decides whether destination d missed its last due backup at now, per open year (P201). The open
// years are the years of the passes the destination has rows for since the due time (a RETIRED year is not open).
// A year progressed when it has a good row started since the due time, a PARTIAL time_limit row, or a MISSED
// budget row of the occurrence (the time ran out; the dashboard shows it, and P201 mails it after 3 nights). A
// destination is fine only if every open year progressed. installedAt (zero if unknown) before the due time is
// required for a miss: nothing was due before the program was installed. serviceAlive is "running with a fresh
// heartbeat": a RUNNING row then means the year's backup is still making progress (P95), and a QUEUED row of an
// occurrence due at or after the due time means it waits behind another job (finding B). A PARTIAL first_upload
// pass since the due time is progress too (build step 11). With no year row at all the destination missed.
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
	// P225: nights that no backup attempted, counted back from the last due time. They do not depend on whether
	// the tick has already written its late MISSED rows, so the verdict is the same before and after the tick.
	if off := OffNights(d, now, installedAt, serviceAlive); len(off) > 0 {
		switch {
		case len(off) >= OffNightsMail:
			res.Missed, res.OffNights = true, off
			res.Why = fmt.Sprintf("%d nights not run since %s", len(off), buildinfo.TS(off[0]))
			return res
		case !d.PrevPass.IsZero() && d.PrevPass.Before(due):
			res.Why = "one night not run while the server was off; the next night catches up (P225)"
			return res
		}
	}
	type yearState struct{ good, progress, retired, seen bool }
	years := map[string]*yearState{}
	get := func(fy string) *yearState {
		y := years[fy]
		if y == nil {
			y = &yearState{}
			years[fy] = y
		}
		return y
	}
	anyGood := false
	for _, r := range d.Rows {
		st := status.Status(r.Status)
		started := !r.StartedAt.IsZero() && !r.StartedAt.Before(due)
		scheduled := !r.ScheduledFor.IsZero() && !r.ScheduledFor.Before(due)
		if st == status.Retired {
			if started || scheduled {
				get(r.FY).retired = true
			}
			continue
		}
		y := get(r.FY)
		switch {
		case started && status.IsGood("backup", st):
			y.good, y.progress, y.seen = true, true, true
			anyGood = true
		case started && st == status.Partial && (r.Reason == reasonTimeLimit || r.Reason == status.ReasonFirstUpload):
			y.progress, y.seen = true, true
		case st == status.Missed && r.Reason == "budget" && (started || scheduled):
			y.progress, y.seen = true, true
		case st == status.Running && serviceAlive && inBudget(r, now, d.DeadlineGrace):
			y.progress, y.seen = true, true
		case st == status.Queued && scheduled && serviceAlive && inBudget(r, now, d.DeadlineGrace):
			y.progress, y.seen = true, true
		case started || scheduled || st == status.Running:
			y.seen = true // an attempt that did not progress
		}
	}
	var missed []string
	open := 0
	for fy, y := range years {
		if !y.seen || (y.retired && !y.good) {
			continue
		}
		open++
		if !y.progress {
			missed = append(missed, fy)
		}
	}
	sort.Strings(missed)
	switch {
	case open == 0:
		res.Missed, res.Why = true, "no good run since "+buildinfo.TS(due)
	case len(missed) > 0:
		res.Missed = true
		res.MissedYears = namedYears(missed)
		res.Why = "no progress since " + buildinfo.TS(due) + " for " + strings.Join(missed, ", ")
	case anyGood:
		res.Why = "good run since " + buildinfo.TS(due)
	default:
		res.Why = "every open year progressed (time limit, running, queued or first upload) since " + buildinfo.TS(due)
	}
	return res
}

const (
	// OffNightsMail: this many nights in a row that no backup attempted (the server was off, a weekend included)
	// are mailed once, the next morning (P225). One night is caught up the next night.
	OffNightsMail = 2
	// OffNightsWalk: the walk back from the last due time looks at no more than this many nights.
	OffNightsWalk = 14
)

// dueTimes returns up to n due times of spec at or before now, newest first.
func dueTimes(spec string, now time.Time, n int) []time.Time {
	sp, err := schedule.Parse(spec)
	if err != nil {
		return nil
	}
	var out []time.Time
	t := schedule.Latest(sp, now)
	for len(out) < n {
		if len(out) > 0 && !t.Before(out[len(out)-1]) {
			break // the schedule has no earlier occurrence
		}
		out = append(out, t)
		t = schedule.Latest(sp, t.Add(-time.Second))
	}
	return out
}

// NightsLookBack is the oldest due time the morning check needs rows from (OffNightsWalk nights back), or zero
// when the schedule cannot be read.
func NightsLookBack(spec string, now time.Time) time.Time {
	ds := dueTimes(spec, now, OffNightsWalk)
	if len(ds) == 0 {
		return time.Time{}
	}
	return ds[len(ds)-1]
}

// OffNights returns the nights, oldest first, that no backup attempted: the walk starts at the last due time and
// goes back while the night was not attempted, to at most OffNightsWalk nights, and stops at a night due at or
// before the floor (the later of installedAt and d.Floor). A night counts as attempted when a row of that night
// started in [due, next due), when its row is RUNNING or QUEUED while the service is alive, or when it is a
// MISSED budget row that was queued in time (the night ran out of time, P201: AAM-RUN-03 handles it). It is not
// attempted when it has no row, only a gap row, or only a MISSED budget or QUEUED row queued after the night's stop
// (a service that started late, P223; a QUEUED row is judged like the MISSED budget row it becomes, #112). A QUEUED
// row queued in time stays an attempt even past its deadline, as its MISSED budget form does. "The server was off"
// and "the service was not running" cannot be told apart in the rows; they are treated alike (the watchdog starts a stopped service, so only a server that is off
// stays without a run). A row of any other kind in the night (FAILED, PARTIAL, a retry) is an attempt.
func OffNights(d DestInput, now, installedAt time.Time, serviceAlive bool) []time.Time {
	dues := dueTimes(d.Schedule, now, OffNightsWalk)
	floor := d.Floor
	if installedAt.After(floor) {
		floor = installedAt
	}
	w := d.Window
	if w == (schedule.NightWindow{}) {
		w = schedule.DefaultWindow()
	}
	var off []time.Time
	for i, due := range dues {
		if !floor.IsZero() && !due.After(floor) {
			break
		}
		var next time.Time // zero: open ended (the last due time)
		if i > 0 {
			next = dues[i-1]
		}
		attempted := false
		for _, r := range d.Rows {
			inNight := !r.ScheduledFor.IsZero() && !r.ScheduledFor.Before(due) && (next.IsZero() || r.ScheduledFor.Before(next))
			startedIn := !r.StartedAt.IsZero() && !r.StartedAt.Before(due) && (next.IsZero() || r.StartedAt.Before(next))
			st := status.Status(r.Status)
			switch {
			case startedIn:
				attempted = true
			case i == 0 && st == status.Running && serviceAlive:
				attempted = true // a long run that began before the due time is still making progress (P95)
			case !inNight:
			case st == status.Retired:
			case st == status.Missed && r.Reason == "gap":
			case (st == status.Queued || st == status.Missed && r.Reason == "budget") && !r.EnqueuedAt.IsZero() && !schedule.QueuedInTime(w, due, r.EnqueuedAt):
				// Queued after the night's stop: a night not run (P225). A QUEUED row is judged like the MISSED budget
				// row the runner turns it into (#112): the real service does not wake the runner when it queues, so the
				// morning check may see either form, and the answer must not depend on which.
			case (st == status.Running || st == status.Queued) && !serviceAlive:
			default:
				attempted = true
			}
			if attempted {
				break
			}
		}
		if attempted {
			break
		}
		off = append(off, due)
	}
	for i, j := 0, len(off)-1; i < j; i, j = i+1, j-1 {
		off[i], off[j] = off[j], off[i]
	}
	return off
}

// namedYears drops the empty year name (a row with no year recorded).
func namedYears(fys []string) []string {
	var out []string
	for _, f := range fys {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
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

// StillMissed returns the recorded destinations that are still configured and where, since their recorded due
// time, some open year still has no good run (P201: a year that only hit its time limit stays open here; the
// alert closes on a good night). With no year row at all it needs one good run, as before. When it returns an
// empty map the missed alert is resolved.
func StillMissed(recorded map[string]time.Time, rows map[string][]RunRow, configured map[string]bool) map[string]time.Time {
	out := map[string]time.Time{}
	for name, due := range recorded {
		if !configured[name] {
			continue
		}
		good := map[string]bool{}
		seen := map[string]bool{}
		retired := map[string]bool{}
		anyGood := false
		for _, r := range rows[name] {
			st := status.Status(r.Status)
			started := !r.StartedAt.IsZero() && !r.StartedAt.Before(due)
			scheduled := !r.ScheduledFor.IsZero() && !r.ScheduledFor.Before(due)
			switch {
			case st == status.Retired:
				if started || scheduled {
					retired[r.FY] = true
				}
			case started && status.IsGood("backup", st):
				good[r.FY], seen[r.FY], anyGood = true, true, true
			case started || scheduled:
				seen[r.FY] = true
			}
		}
		still := !anyGood
		for fy := range seen {
			if !good[fy] && !retired[fy] {
				still = true
			}
		}
		if still {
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
		at := r.Due
		if len(r.OffNights) > 0 {
			at = r.OffNights[0] // the first night not run
		}
		return at.In(buildinfo.IST()).Format("02 Jan 2006 15:04") + " IST"
	}
	switch len(missed) {
	case 0:
		return nil
	case 1:
		return map[string]string{
			"target":    missed[0].Name,
			"last_good": "its scheduled time (" + when(missed[0]) + yearsNote(missed[0]) + ")",
		}
	default:
		parts := make([]string, len(missed))
		for i, r := range missed {
			parts[i] = faults.TargetPhrase(r.Name) + ": " + when(r) + yearsNote(r)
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

// yearsNote names the years that did not progress (P201), or the nights not run (P225), for the missed-backup
// mail. The nights go inside the existing last_good phrase: no new template variable.
func yearsNote(r DestResult) string {
	if len(r.OffNights) > 0 {
		days := make([]string, len(r.OffNights))
		for i, n := range r.OffNights {
			days[i] = n.In(buildinfo.IST()).Format("Mon 2 Jan")
		}
		return "; nights not run: " + strings.Join(days, ", ")
	}
	if len(r.MissedYears) == 0 {
		return ""
	}
	return "; not backed up: " + strings.Join(r.MissedYears, ", ")
}

// MorningGated reports whether the morning check is deferred this pass (PB1; P160, P164, P188). While a clock
// episode is open every time the check uses (the date, the last due time, the stamps it writes) comes from a
// clock known to be wrong, and the clock mail (AAM-CLK-03) already says backups are paused. Deferred means: no
// morning check, no resolving of the recorded misses, and LastMorningCheck is not written; service care goes on.
// The gate needs the clock state to be known (episodeKnown: read and parsed; otherwise a duplicate mail is
// better than silence) and the service to be healthy (only a live service rechecks the clock, so a stale open
// episode must not silence the watchdog). After the episode closes the next pass runs the normal check (P225).
func MorningGated(episodeOpen, episodeKnown, serviceHealthy bool) bool {
	return episodeOpen && episodeKnown && serviceHealthy
}

// DropFutureMissed returns recorded without the destinations whose due time is dated more than
// schedule.FutureTolerance ahead of now, and whether any was dropped (PB2). Such a due time was recorded while
// the clock was ahead: no run can ever be "since" it, so the missed alert would never resolve and later real
// misses would be suppressed. tolerate is schedule.ClockState.ToleratesFutureStamps (no episode open, clock not
// behind last good); without it nothing is dropped. recorded is not changed.
func DropFutureMissed(recorded map[string]time.Time, now time.Time, tolerate bool) (map[string]time.Time, bool) {
	out := make(map[string]time.Time, len(recorded))
	dropped := false
	for k, v := range recorded {
		if schedule.IgnoreFutureStamp(v, now, tolerate) {
			dropped = true
			continue
		}
		out[k] = v
	}
	return out, dropped
}

// PassSummary is what one pass saw and did, for the one-line summary of a hand-run `aam watchdog` (L6, CLI flow
// findings 2026-12-04).
type PassSummary struct {
	QueryOK      bool
	Service      winsys.State
	HeartbeatOK  bool
	HeartbeatAge time.Duration // now minus the heartbeat time; negative when the heartbeat is dated ahead
	Maintenance  bool
	Started      bool // the service was started (or was already starting) this pass
	StartFailed  bool
	Killed       bool
	Alerts       []AlertKind // raised this pass ("missed" when the morning check found a missed backup)
}

// Summary is the one line printed by a hand-run `aam watchdog`, for example
// "Watchdog: service running, heartbeat 1 min old; nothing to do."
func Summary(s PassSummary) string {
	var b strings.Builder
	b.WriteString("Watchdog: ")
	if s.QueryOK {
		b.WriteString("service " + serviceWord(s.Service))
	} else {
		b.WriteString("AAM Backup state not readable")
	}
	switch {
	case !s.HeartbeatOK:
		b.WriteString(", no heartbeat")
	case s.HeartbeatAge < 0:
		b.WriteString(", heartbeat dated ahead of the clock")
	default:
		fmt.Fprintf(&b, ", heartbeat %d min old", int(s.HeartbeatAge/time.Minute))
	}
	if s.Maintenance {
		b.WriteString(", maintenance flag present")
	}
	acted := false
	if s.Started {
		b.WriteString("; started AAM Backup")
		acted = true
	}
	if s.StartFailed {
		b.WriteString("; could not start AAM Backup")
		acted = true
	}
	if s.Killed {
		b.WriteString("; stopped the frozen AAM Backup process")
		acted = true
	}
	if len(s.Alerts) > 0 {
		names := make([]string, len(s.Alerts))
		for i, a := range s.Alerts {
			names[i] = string(a)
		}
		b.WriteString("; alerts: " + strings.Join(names, ", "))
		acted = true
	}
	if !acted {
		b.WriteString("; nothing to do")
	}
	b.WriteString(".")
	return b.String()
}

func serviceWord(s winsys.State) string {
	switch s {
	case winsys.StateRunning:
		return "running"
	case winsys.StateStopped:
		return "stopped"
	case winsys.StateStartPending:
		return "starting"
	case winsys.StateStopPending:
		return "stopping"
	case winsys.StatePaused:
		return "paused"
	case winsys.StateNotInstalled:
		return "not installed"
	}
	return "in an unknown state"
}
