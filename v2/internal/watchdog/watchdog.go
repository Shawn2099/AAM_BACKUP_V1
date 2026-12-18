// Package watchdog is `aam watchdog`: a short-lived pass run by Task Scheduler as SYSTEM every 10 minutes and at
// boot (ARCHITECTURE s14). It starts a stopped service at most once per 24 h, kills a frozen one, runs the
// morning missed-backup check and mails alerts. Every decision is in decide.go (pure); this file only gathers
// facts and applies the results.
package watchdog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// DefaultMaxRuntime bounds one pass. The task's own limit is 5 minutes (setup.WatchdogTimeLimit); each mail
// is one attempt of at most 15 s.
const DefaultMaxRuntime = 3 * time.Minute

// eventID is the Application Event Log id of watchdog entries.
const eventID = 300

// WinOps is the Windows surface the watchdog uses. SystemWin is the real one.
type WinOps interface {
	QueryService(name string) (winsys.ServiceInfo, error)
	StartService(name string) error
	TerminateProcess(pid uint32) error
	EventLog(id int, typ, msg string) error
}

// Notifier is the part of *notify.Notifier the watchdog uses. RaiseAndMail and OneOff return an error wrapping
// notify.ErrNotSent when the mail did not go out, so the watchdog can send it directly instead.
type Notifier interface {
	RaiseAndMail(ctx context.Context, e notify.Event) error
	CloseKey(ctx context.Context, key, note string) error
	OneOff(ctx context.Context, kind, code string, vars map[string]string, runID *int64) error
	Flush(ctx context.Context) error
}

// Deps holds the dependencies of Run.
type Deps struct {
	Paths      paths.Paths
	Now        func() time.Time
	Win        WinOps
	LoadConfig func(path string) (*config.Config, error)
	OpenDB     func(ctx context.Context) (*store.DB, error)
	// Secrets and MailSend let the real notifier send mail as SYSTEM (fixes R2). Required unless Notify is set.
	Secrets  func() (secrets.Secrets, error)
	MailSend func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result
	EventLog notify.EventLogWriter
	// Notify replaces the real notifier (tests).
	Notify Notifier
	// Fallback sends direct mail when the database or settings cannot be used.
	Fallback    FallbackSender
	ServiceName string
	MaxRuntime  time.Duration
	Log         *slog.Logger
	// Report, when set, receives the one-line summary of the pass (Summary) at its end. The CLI prints it for a
	// hand-run `aam watchdog` (L6); the scheduled task's runs print nothing anyone reads.
	Report func(line string)
}

// ErrWiring is returned when Run is called without the parts it needs to act or to mail.
var ErrWiring = errors.New("watchdog: not wired")

// Run executes one watchdog pass. It returns an error only for missing wiring; every other problem is
// logged and, where it matters, alerted.
func Run(ctx context.Context, d Deps) error {
	if d.Log == nil {
		d.Log = applog.Discard()
	}
	if d.Win == nil {
		d.Log.Error("watchdog has no Windows interface: nothing can be started or killed", applog.KeyEvent, applog.EvWatchdog)
		return fmt.Errorf("%w: no Windows interface", ErrWiring)
	}
	if d.Notify == nil && (d.Secrets == nil || d.MailSend == nil) {
		_ = d.Win.EventLog(eventID, "ERROR", "The watchdog cannot send email (no email setup). It does not send alerts")
		d.Log.Error("watchdog has no secrets or mail sender: alerts cannot be sent", applog.KeyEvent, applog.EvWatchdog)
		return fmt.Errorf("%w: no secrets or mail sender", ErrWiring)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.LoadConfig == nil {
		d.LoadConfig = config.Load
	}
	if d.OpenDB == nil {
		d.OpenDB = func(ctx context.Context) (*store.DB, error) {
			db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: d.Paths.Root, Now: d.Now})
			return db, err
		}
	}
	if d.Fallback == nil {
		d.Fallback = DefaultFallback{Path: d.Paths.LastGoodAlerts(), Timeout: 15 * time.Second}
	}
	if d.ServiceName == "" {
		d.ServiceName = winsys.ServiceName
	}
	if d.MaxRuntime <= 0 {
		d.MaxRuntime = DefaultMaxRuntime
	}
	runCtx, cancel := context.WithTimeout(ctx, d.MaxRuntime)
	defer cancel()

	p := &pass{d: d, ctx: runCtx, now: d.Now()}
	p.run()
	return nil
}

// pass is the state of one Run.
type pass struct {
	d        Deps
	ctx      context.Context
	now      time.Time
	st       State
	prevRun  time.Time // the previous pass (State.LastRun as loaded, before this pass updated it); P226 c
	writable bool
	alerts   []AlertKind
	missed   []DestResult
	// morningRan: the morning check completed this pass; its date is recorded only once the missed alert (if
	// any) was stored by notify or sent directly, so a failed delivery is retried on the next pass.
	morningRan      bool
	missedDelivered bool
	// window is the configured night window (2.1 B7), set when the settings are read; the zero value (not read
	// yet) means the default. It places the morning check and the fallback mail slot.
	window schedule.NightWindow
}

func (p *pass) info(msg string, args ...any) {
	p.d.Log.Info(msg, append([]any{applog.KeyEvent, applog.EvWatchdog}, args...)...)
}

func (p *pass) warn(msg string, args ...any) {
	p.d.Log.Warn(msg, append([]any{applog.KeyEvent, applog.EvWatchdog}, args...)...)
}

func (p *pass) event(typ, msg string) {
	if err := p.d.Win.EventLog(eventID, typ, msg); err != nil {
		p.warn("event log write failed", "err", err.Error())
	}
}

func (p *pass) addAlert(k AlertKind) {
	for _, a := range p.alerts {
		if a == k {
			return
		}
	}
	p.alerts = append(p.alerts, k)
}

func (p *pass) run() {
	statePath := p.d.Paths.WatchdogState()

	// 1. State. A file that cannot be parsed is replaced by a fresh one first (with LastStart = now, so the reset
	// can never give an extra start); if that cannot be written, alert only. A file that cannot be read (locked,
	// access denied) is left alone: its content is unknown, so this pass starts and kills nothing and saves
	// nothing (review finding E).
	st, loadErr := LoadState(statePath)
	p.writable = true
	reset, unreadable := false, false
	switch {
	case loadErr == nil:
	case errors.Is(loadErr, ErrStateUnreadable):
		unreadable = true
		p.writable = false
		p.warn("watchdog state unreadable: nothing started or killed this pass, file left as it is", "err", loadErr.Error())
	default:
		reset = true
		st.LastStart = p.now
		p.warn("watchdog state corrupt: writing a fresh one", "err", loadErr.Error())
		if err := SaveState(statePath, st); err != nil {
			p.writable = false
			p.warn("watchdog state not writable", "err", err.Error())
		}
	}

	// A fresh state after a parse error has no last run: the previous pass is unknown, never "long ago".
	if !reset {
		p.prevRun = st.LastRun
	}

	// 2. Facts.
	in := Input{Now: p.now, State: st, StateReset: reset, StateUnreadable: unreadable}
	fi, flagErr := sched.ReadMaintenanceFlag(p.d.Paths, p.now)
	var flagTime time.Time
	if flagErr != nil {
		if lfi, err := os.Lstat(p.d.Paths.MaintenanceFlag()); err == nil {
			flagTime = lfi.ModTime()
		}
	}
	in.Maintenance = MaintenanceActive(fi.Fresh, flagErr, flagTime, p.now, sched.MaintenanceFlagMaxAge)
	if flagErr != nil {
		p.warn("maintenance flag exists but cannot be read", "err", flagErr.Error(), "treated_as_present", in.Maintenance)
	}
	svc, qErr := p.d.Win.QueryService(p.d.ServiceName)
	if qErr != nil {
		p.warn("service query failed", "err", qErr.Error())
		p.event("WARN", "The watchdog could not read the state of AAM Backup: "+qErr.Error())
	} else {
		in.QueryOK, in.Service, in.StartType, in.PID = true, svc.State, svc.StartType, svc.Pid
	}
	if at, err := readHeartbeat(p.d.Paths.Heartbeat()); err == nil {
		in.HeartbeatOK, in.HeartbeatAt = true, at
	}
	plan := Decide(in)
	for _, n := range plan.Notes {
		p.info(n)
	}

	// 3. Write the state before acting, so a crash or failure after a start can never repeat it.
	if p.writable {
		if err := SaveState(statePath, plan.State); err != nil {
			p.writable = false
			p.warn("watchdog state not writable", "err", err.Error())
		}
	}
	if !p.writable {
		plan = GateUnwritable(plan)
		p.event("ERROR", "The watchdog cannot read or write its state file. It does not start or stop AAM Backup")
	}
	p.st = plan.State
	for _, a := range plan.Alerts {
		p.addAlert(a)
	}

	// 4. Act.
	started, startFailed, killed := false, false, false
	if plan.Start {
		if err := p.d.Win.StartService(p.d.ServiceName); err != nil && isAlreadyRunning(err) {
			// Windows recovery or delayed auto-start won the race between the read and the start: not a failure,
			// and not a start by the watchdog either (#80 L2): no "started the service" event. The attempt still
			// counts as the day's start (the state is already written).
			started = true
			p.info("service was already running")
		} else if err != nil {
			p.addAlert(AlertStartFailed)
			startFailed = true
			p.warn("service start failed", "err", err.Error())
			p.event("ERROR", "The watchdog could not start AAM Backup: "+err.Error())
		} else {
			started = true
			p.info("service started")
			p.event("WARN", "The watchdog started AAM Backup, which was stopped (one time in 24 hours at most)")
		}
	}
	if plan.Start || plan.Kill {
		// F16: the inputs of a pass that acts, in one line.
		p.info("watchdog acts", "start", plan.Start, "kill", plan.Kill, "kill_pid", plan.KillPID, "alert", string(plan.KillAlert),
			"service_state", in.Service, "pid", in.PID, "heartbeat_ok", in.HeartbeatOK, "heartbeat_at", buildinfo.TS(in.HeartbeatAt),
			"heartbeat_age_s", int64(p.now.Sub(in.HeartbeatAt)/time.Second), "maintenance", in.Maintenance)
	}
	if plan.Kill && p.kill(plan.KillPID, in, plan) {
		killed = true
		// The kill mail is kept in the state until it has gone out, through notify or directly (finding D).
		if p.st.PendingMail == nil {
			p.st.PendingMail = map[string]time.Time{}
		}
		p.st.PendingMail[string(plan.KillAlert)] = p.now
		if p.writable {
			if err := SaveState(statePath, p.st); err != nil {
				p.warn("watchdog state not writable after the kill", "err", err.Error())
			}
		}
	}

	// 5. Settings and database: closing, morning check and mail.
	cfg, cfgErr := p.d.LoadConfig(p.d.Paths.Config())
	p.window = cfg.Window() // B7: the configured night window; the default when the settings are unreadable (cfg nil)
	// The database part ends DeliverReserve before the pass, so the alerts below still have time (P306).
	dbCtx, cancelDB := p.databaseContext()
	defer cancelDB()
	var db *store.DB
	if cfgErr != nil {
		p.warn("settings unreadable", "err", cfgErr.Error())
		p.addAlert(AlertConfigInvalid)
	} else if opened, timedOut, err := p.openDB(dbCtx); err != nil {
		if DBOpenAlert(errors.Is(err, store.ErrNotMigrated), in.Maintenance) {
			p.dbFailed(err, timedOut)
		} else {
			// Upgrade in progress, or a new program whose migration the service has not run yet (finding J).
			p.info("database not opened: upgrade in progress or not yet migrated by the service; database work skipped", "err", err.Error())
		}
	} else {
		db = opened
		defer func() { _ = db.Close() }()
	}

	var ntf Notifier
	if db != nil {
		ntf = p.d.Notify
		if ntf == nil {
			ntf = notify.New(notify.Deps{
				DB:       db,
				Config:   func() *config.Config { return cfg },
				Secrets:  p.d.Secrets,
				Send:     p.d.MailSend,
				EventLog: p.d.EventLog,
				Paths:    p.d.Paths,
				Now:      p.d.Now,
				Log:      p.d.Log,
			})
		}
		if readErr := p.databaseWork(dbCtx, db, ntf, cfg, plan); readErr != nil {
			p.dbFailed(readErr, store.IsTimeout(readErr) || dbCtx.Err() != nil)
		} else {
			p.st.DBTimeouts, p.st.DBTimeoutSince = 0, time.Time{} // the database answered (P306)
		}
	}
	p.deliver(db, ntf)
	p.deliverPending(ntf)
	if p.morningRan && (len(p.missed) == 0 || p.missedDelivered) {
		p.st.LastMorningCheck = MorningDate(p.now)
	}

	// Nobody else sends mail while the service is stopped: send what it left queued. Not while it runs (nor
	// under a maintenance flag, when an upgrade may start it): the service flushes then. The send claim in notify
	// (A3) keeps the two processes from mailing one incident twice even if they overlap.
	if ntf != nil && qErr == nil && svc.State == winsys.StateStopped && !started && !in.Maintenance {
		if err := ntf.Flush(p.ctx); err != nil {
			p.warn("flush of queued mail failed", "err", err.Error())
		}
	}

	// 6. Final state: morning date, missed record, direct-mail times.
	if p.writable {
		if err := SaveState(statePath, p.st); err != nil {
			p.warn("watchdog state not writable at the end of the pass", "err", err.Error())
		}
	}

	// 7. The one-line summary for a hand-run `aam watchdog` (L6).
	if p.d.Report != nil {
		p.d.Report(Summary(PassSummary{
			QueryOK:      in.QueryOK,
			Service:      in.Service,
			HeartbeatOK:  in.HeartbeatOK,
			HeartbeatAge: p.now.Sub(in.HeartbeatAt),
			Maintenance:  in.Maintenance,
			Started:      started,
			StartFailed:  startFailed,
			Killed:       killed,
			Alerts:       p.alerts,
		}))
	}
}

// errServiceAlreadyRunning is ERROR_SERVICE_ALREADY_RUNNING.
const errServiceAlreadyRunning = 1056

func isAlreadyRunning(err error) bool {
	if errors.Is(err, winsys.ErrAlreadyRunning) {
		return true
	}
	code, ok := winsys.ErrnoOf(err)
	return ok && code == errServiceAlreadyRunning
}

// kill re-reads the service and terminates pid only if it is still the service's process and still running or
// stopping. It reports whether the kill happened.
func (p *pass) kill(pid uint32, in Input, plan Plan) bool {
	info, err := p.d.Win.QueryService(p.d.ServiceName)
	if err != nil {
		p.warn("kill skipped: service state unreadable", "pid", pid, "err", err.Error())
		return false
	}
	if info.Pid != pid || (info.State != winsys.StateRunning && info.State != winsys.StateStopPending) {
		p.warn("kill skipped: the service changed since it was read", "pid", pid, "now_pid", info.Pid, "now_state", info.State)
		return false
	}
	if err := p.d.Win.TerminateProcess(pid); err != nil {
		p.warn("kill failed", "pid", pid, "err", err.Error())
		p.event("ERROR", fmt.Sprintf("The watchdog could not stop the frozen AAM Backup process (process id %d): %v", pid, err))
		return false
	}
	p.info("service process killed", "pid", pid, "alert", string(plan.KillAlert), "heartbeat_at", buildinfo.TS(in.HeartbeatAt), "service_state", in.Service)
	p.event("WARN", fmt.Sprintf("The watchdog stopped the frozen AAM Backup process (process id %d)", pid))
	return true
}

// Incident keys owned by the watchdog.
var (
	keySVC01        = notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	keySVC03        = notify.IncidentKey("service", "", "", faults.CodeSVC03, "") // older builds raised it
	keyMissed       = notify.IncidentKey("stale", "", "", faults.CodeSYS03, missedExtra)
	keyStateProblem = notify.IncidentKey("service", "", "", faults.CodeSYS15, stateExtra)
)

const (
	missedExtra = "morning"
	stateExtra  = "watchdog_state"
)

// databaseContext is the context of the database part of the pass: it ends DeliverReserve (at most a quarter of
// the pass) before the pass itself, so a database that does not answer never takes the time of the alert mails
// and the state save (P306).
func (p *pass) databaseContext() (context.Context, context.CancelFunc) {
	dl, ok := p.ctx.Deadline()
	if !ok {
		return context.WithCancel(p.ctx)
	}
	return context.WithDeadline(p.ctx, dl.Add(-min(DeliverReserve, p.d.MaxRuntime/4)))
}

// openDB opens the database within DBOpenLimit (and within parent). timedOut says that it did not answer in
// time (P306): a timeout error, or the limit ran out, and the database was not found missing or damaged.
func (p *pass) openDB(parent context.Context) (db *store.DB, timedOut bool, err error) {
	ctx, cancel := context.WithTimeout(parent, DBOpenLimit)
	defer cancel()
	db, err = p.d.OpenDB(ctx)
	if err == nil {
		return db, false, nil
	}
	damaged := errors.Is(err, store.ErrCorruptNoBackup) || errors.Is(err, store.ErrNoDatabase)
	return nil, store.IsTimeout(err) || (ctx.Err() != nil && !damaged), err
}

// dbFailed handles a database that could not be opened or read this pass (SYS11). A timeout alerts only when
// it keeps failing (DBTimeoutAlert, P306); any other failure alerts at once. Without a writable state the
// timeouts cannot be counted, so a timeout then alerts at once too.
func (p *pass) dbFailed(err error, timedOut bool) {
	if timedOut && p.writable {
		st, alert := DBTimeoutAlert(p.st, p.prevRun, p.now)
		p.st = st
		if !alert {
			p.warn("database did not answer in time: no alert yet, the next pass tries again", "err", err.Error(),
				"timeouts_in_a_row", st.DBTimeouts, "since", buildinfo.TS(st.DBTimeoutSince))
			return
		}
		p.warn("database unreadable: it did not answer in time on several passes in a row", "err", err.Error(),
			"timeouts_in_a_row", st.DBTimeouts, "since", buildinfo.TS(st.DBTimeoutSince))
	} else {
		p.warn("database unreadable", "err", err.Error(), "timeout", timedOut)
	}
	p.addAlert(AlertDBUnreadable)
}

// databaseWork closes resolved watchdog incidents and runs the morning check, all within ctx (the database part
// of the pass, databaseContext). It returns the first error of a
// database read that the work needed (the caller alerts SYS11 for it), or nil.
func (p *pass) databaseWork(ctx context.Context, db *store.DB, ntf Notifier, cfg *config.Config, plan Plan) error {
	if plan.ServiceHealthy {
		for _, k := range []string{keySVC01, keySVC03} {
			if err := ntf.CloseKey(ctx, k, "service_ok"); err != nil {
				p.warn("closing service alert failed", "key", k, "err", err.Error())
			}
		}
	}
	if p.writable {
		if err := ntf.CloseKey(ctx, keyStateProblem, "state_ok"); err != nil {
			p.warn("closing state alert failed", "err", err.Error())
		}
	}

	// The clock (PB1, PB2): while a clock episode is open and the service is healthy the morning check waits for
	// the episode to end (MorningGated). A state that cannot be read never gates and never tolerates.
	cs, csErr := db.ClockState(ctx)
	if csErr != nil {
		p.warn("clock state unreadable: morning check not deferred", "err", csErr.Error())
	}
	if MorningGated(cs.EpisodeOpen(), csErr == nil, plan.ServiceHealthy) {
		p.info("clock episode open: morning check deferred until the clock is right")
		return nil
	}
	// A recorded due time dated in the future was written while the clock was ahead: it is dropped (PB2). The
	// morning check below closes the alert when nothing else is missed.
	if kept, dropped := DropFutureMissed(p.st.MissedDue, p.now, csErr == nil && cs.ToleratesFutureStamps(p.now)); dropped {
		p.info("missed record dated in the future dropped (written while the clock was ahead)")
		p.st.MissedDue = kept
	}

	// Only scheduled destinations can stay missed: one switched to "manual" or "off" leaves the record (P165).
	configured := map[string]bool{"cloud": cfg.DestScheduled("cloud"), "nas": cfg.DestScheduled("nas")}
	var readErr error

	// Resolve the open missed alert once every destination it named has a good run since its due time.
	if len(p.st.MissedDue) > 0 {
		rows := map[string][]RunRow{}
		for name, due := range p.st.MissedDue {
			if !configured[name] {
				continue
			}
			r, err := db.BackupRowsSince(ctx, name, due)
			if err != nil {
				p.warn("reading runs failed", "target", name, "err", err.Error())
				readErr = err
				break
			}
			rows[name] = toRunRows(r)
		}
		if readErr == nil {
			p.st.MissedDue = StillMissed(p.st.MissedDue, rows, configured)
			if len(p.st.MissedDue) == 0 {
				p.info("missed backups resolved")
				if err := ntf.CloseKey(ctx, keyMissed, "good_run"); err != nil {
					p.warn("closing missed alert failed", "err", err.Error())
				}
			}
		}
	}

	if readErr == nil && MorningDue(p.now, p.st.LastMorningCheck, p.window) {
		results, err := p.morningCheck(ctx, db, cfg, plan.ServiceHealthy)
		if err != nil {
			p.warn("morning check could not read the database", "err", err.Error())
			readErr = err
		} else {
			p.morningRan = true
			for _, r := range results {
				p.info("morning check", "target", r.Name, "missed", r.Missed, "why", r.Why)
			}
			p.st.MissedDue = MergeMissed(p.st.MissedDue, results, p.now)
			if MissedVars(results) != nil {
				p.missed = results
				p.addAlert(AlertMissed)
			} else if len(p.st.MissedDue) == 0 {
				// Covers an open alert whose record was lost with the state file.
				if err := ntf.CloseKey(ctx, keyMissed, "good_run"); err != nil {
					p.warn("closing missed alert failed", "err", err.Error())
				}
			}
		}
	}
	return readErr
}

// morningCheck evaluates every scheduled destination (cloud; NAS if configured).
func (p *pass) morningCheck(ctx context.Context, db *store.DB, cfg *config.Config, serviceAlive bool) ([]DestResult, error) {
	var installedAt time.Time
	if t, err := db.GetTime(ctx, store.KeyInstalledAt); err != nil {
		return nil, err
	} else if t != nil {
		installedAt = *t
	}
	// A destination whose schedule is "manual" or "off" has no due time and is never missed (P165).
	var dests []DestInput
	if cfg.DestScheduled("cloud") {
		dests = append(dests, DestInput{Name: "cloud", Schedule: cfg.Cloud.Schedule})
	}
	if cfg.DestScheduled("nas") {
		dests = append(dests, DestInput{Name: "nas", Schedule: cfg.NAS.Schedule})
	}
	out := make([]DestResult, 0, len(dests))
	for _, dest := range dests {
		dest.PrevPass = p.prevRun
		dest.Window = cfg.Window()
		if _, err := LastDue(dest.Schedule, p.now); err == nil {
			// Rows from OffNightsWalk nights back: the off-night count (P225) reads them; the rest of
			// EvaluateDest filters by the last due time itself.
			since := NightsLookBack(dest.Schedule, p.now)
			if since.IsZero() {
				since, _ = LastDue(dest.Schedule, p.now)
			}
			rows, err := db.BackupRowsSince(ctx, dest.Name, since)
			if err != nil {
				return nil, err
			}
			dest.Rows = toRunRows(rows)
			dest.DeadlineGrace = runner.HardKillGrace
			// The floor is the tick's own: the later of the install time and the schedule's last change.
			if t, err := db.GetTime(ctx, store.KeyScheduleChangedAt("backup", dest.Name)); err != nil {
				return nil, err
			} else if t != nil {
				dest.Floor = *t
			}
		}
		out = append(out, EvaluateDest(dest, p.now, installedAt, serviceAlive))
	}
	return out, nil
}

func toRunRows(rows []store.Run) []RunRow {
	out := make([]RunRow, 0, len(rows))
	for _, r := range rows {
		rr := RunRow{FY: r.FY, Status: r.Status, ScheduledFor: r.ScheduledFor, EnqueuedAt: r.EnqueuedAt}
		if r.StatusReason != nil {
			rr.Reason = *r.StatusReason
		}
		if r.StartedAt != nil {
			rr.StartedAt = *r.StartedAt
		}
		rr.DeadlineAt = r.DeadlineAt
		out = append(out, rr)
	}
	return out
}

// deliver sends this pass's alerts: through notify (stored, then sent) when the database is usable, otherwise
// directly, at most once per day per kind. Database and settings problems always go directly. When notify
// stored an alert but could not mail it (settings, stored password, SMTP: notify.ErrNotSent), the direct mail
// is tried as well (finding D); the stored incident is still retried later.
func (p *pass) deliver(db *store.DB, ntf Notifier) {
	for _, k := range p.alerts {
		p.event("WARN", "watchdog alert: "+string(k)+" ("+k.Code()+")")
		delivered := false
		if ntf == nil || k == AlertDBUnreadable || k == AlertConfigInvalid {
			delivered = p.fallback(k)
		} else if err := p.viaNotify(db, ntf, k); err == nil {
			delivered = true
		} else if errors.Is(err, notify.ErrNotSent) {
			p.warn("alert stored but not mailed: sending directly too", "alert", string(k), "err", err.Error())
			p.fallback(k)
			// Stored counts as delivered for the morning date: the stored incident's mail is retried.
			delivered = true
		} else {
			p.warn("alert through notify failed: sending directly", "alert", string(k), "err", err.Error())
			delivered = p.fallback(k)
		}
		if k == AlertMissed {
			p.missedDelivered = delivered
		}
	}
}

// deliverPending sends the kill mails still in State.PendingMail (finding D): through notify, else directly
// (daily limit per kind). A sent mail is removed; one older than PendingMailMaxAge is dropped. Without a
// writable state a sent mail could not be removed and would go again every pass, so nothing is tried then.
func (p *pass) deliverPending(ntf Notifier) {
	if len(p.st.PendingMail) == 0 || !p.writable {
		return
	}
	try, drop := PendingDue(p.st.PendingMail, p.now)
	for _, k := range drop {
		p.warn("kill mail not delivered within a day: dropped", "alert", string(k))
		delete(p.st.PendingMail, string(k))
	}
	for _, k := range try {
		p.event("WARN", "watchdog alert: "+string(k)+" ("+k.Code()+")")
		sent := false
		if ntf != nil {
			// A warning, one mail per kill, no open incident left behind (so no RESOLVED mail either).
			err := ntf.OneOff(p.ctx, "WARNING", k.Code(), nil, nil)
			if err == nil {
				sent = true
			} else {
				p.warn("kill mail through notify not sent: sending directly", "alert", string(k), "err", err.Error())
			}
		}
		if !sent {
			sent = p.fallback(k)
		}
		if sent {
			delete(p.st.PendingMail, string(k))
		}
	}
}

func (p *pass) viaNotify(db *store.DB, ntf Notifier, k AlertKind) error {
	switch k {
	case AlertMissed:
		ev := notify.Event{Code: k.Code(), Extra: missedExtra, Vars: MissedVars(p.missed)}
		if !p.writable {
			// The morning check repeats every pass without a state file: raise only while not yet mailed.
			return p.raiseOnce(db, ntf, keyMissed, ev)
		}
		return ntf.RaiseAndMail(p.ctx, ev)
	case AlertStateUnwritable:
		return p.raiseOnce(db, ntf, keyStateProblem, notify.Event{Code: k.Code(), Extra: stateExtra})
	case AlertFrozenAgain:
		return p.raiseOnce(db, ntf, keySVC03, notify.Event{Code: k.Code()})
	default: // AlertStoppedAgain, AlertStartFailed, AlertStartStuck
		return p.raiseOnce(db, ntf, keySVC01, notify.Event{Code: k.Code()})
	}
}

// raiseOnce raises ev unless its incident is already open and mailed. A raised but unmailed incident is raised
// again, which retries the mail; nothing else would while the service is down.
func (p *pass) raiseOnce(db *store.DB, ntf Notifier, key string, ev notify.Event) error {
	if inc, err := db.GetIncident(p.ctx, key); err == nil && inc != nil && inc.ClosedAt == nil && inc.FirstMailedAt != nil {
		return nil
	}
	return ntf.RaiseAndMail(p.ctx, ev)
}

// fallback sends k directly when the daily limit allows; it reports whether a mail went out.
func (p *pass) fallback(k AlertKind) bool {
	if !FallbackAllowed(k, p.now, p.st, p.writable, p.window) {
		return false
	}
	if err := p.d.Fallback.Send(p.ctx, k.Code(), p.now); err != nil {
		p.warn("direct alert mail failed", "alert", string(k), "err", err.Error())
		p.event("ERROR", "The watchdog could not send the alert email "+string(k)+": "+err.Error())
		return false
	}
	if p.st.Alerts == nil {
		p.st.Alerts = map[string]time.Time{}
	}
	p.st.Alerts[string(k)] = p.now
	p.info("direct alert mail sent", "alert", string(k))
	return true
}

type heartbeatJSON struct {
	At string `json:"at"`
}

// readHeartbeat reads Root\run\heartbeat ({"at": RFC3339, ...}, written by core/sched every minute).
func readHeartbeat(path string) (time.Time, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, err
	}
	var hb heartbeatJSON
	if err := json.Unmarshal(raw, &hb); err != nil {
		return time.Time{}, err
	}
	return buildinfo.ParseTS(strings.TrimSpace(hb.At))
}
