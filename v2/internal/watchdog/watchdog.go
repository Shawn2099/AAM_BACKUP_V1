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
	"aam/internal/core/sched"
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

// Notifier is the part of *notify.Notifier the watchdog uses.
type Notifier interface {
	Raise(ctx context.Context, e notify.Event) error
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
		_ = d.Win.EventLog(eventID, "ERROR", "watchdog has no mail wiring: alerts cannot be sent")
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
	writable bool
	alerts   []AlertKind
	missed   []DestResult
	// morningRan: the morning check completed this pass; its date is recorded only once the missed alert (if
	// any) was stored by notify or sent directly, so a failed delivery is retried on the next pass.
	morningRan      bool
	missedDelivered bool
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

	// 1. State. An unreadable file is replaced by a fresh one first; if that cannot be written, alert only.
	st, loadErr := LoadState(statePath)
	p.writable = true
	reset := false
	if loadErr != nil {
		reset = true
		p.warn("watchdog state unreadable: writing a fresh one", "err", loadErr.Error())
		if err := SaveState(statePath, st); err != nil {
			p.writable = false
			p.warn("watchdog state not writable", "err", err.Error())
		}
	}

	// 2. Facts.
	in := Input{Now: p.now, State: st, StateReset: reset}
	if fi, err := sched.ReadMaintenanceFlag(p.d.Paths, p.now); err != nil {
		p.warn("maintenance flag unreadable: treated as absent", "err", err.Error())
	} else {
		in.Maintenance = fi.Fresh
	}
	svc, qErr := p.d.Win.QueryService(p.d.ServiceName)
	if qErr != nil {
		p.warn("service query failed", "err", qErr.Error())
		p.event("WARN", "watchdog could not read the service state: "+qErr.Error())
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
		p.event("ERROR", "watchdog state file cannot be written: nothing is started or killed")
	}
	p.st = plan.State
	for _, a := range plan.Alerts {
		p.addAlert(a)
	}

	// 4. Act.
	started := false
	if plan.Start {
		if err := p.d.Win.StartService(p.d.ServiceName); err != nil && isAlreadyRunning(err) {
			// Windows recovery or delayed auto-start won the race between the read and the start: not a failure.
			// The attempt still counts as the day's start (the state is already written).
			started = true
			p.info("service was already starting or running", "err", err.Error())
		} else if err != nil {
			p.addAlert(AlertStartFailed)
			p.warn("service start failed", "err", err.Error())
			p.event("ERROR", "watchdog could not start the service: "+err.Error())
		} else {
			started = true
			p.info("service started")
			p.event("WARN", "watchdog started the stopped service (at most once per 24 h)")
		}
	}
	if plan.Kill && p.kill(plan.KillPID) {
		p.addAlert(plan.KillAlert)
	}

	// 5. Settings and database: closing, morning check and mail.
	cfg, cfgErr := p.d.LoadConfig(p.d.Paths.Config())
	var db *store.DB
	if cfgErr != nil {
		p.warn("settings unreadable", "err", cfgErr.Error())
		p.addAlert(AlertConfigInvalid)
	} else if opened, err := p.d.OpenDB(p.ctx); err != nil {
		p.warn("database unreadable", "err", err.Error())
		p.addAlert(AlertDBUnreadable)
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
		p.databaseWork(db, ntf, cfg, plan)
	}
	p.deliver(db, ntf)
	if p.morningRan && (len(p.missed) == 0 || p.missedDelivered) {
		p.st.LastMorningCheck = MorningDate(p.now)
	}

	// Nobody else sends mail while the service is stopped: send what it left queued. Not while it runs (nor
	// under a maintenance flag, when an upgrade may start it), so the two processes never send the same queued
	// mail (A3 is not yet in notify).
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
}

// errServiceAlreadyRunning is ERROR_SERVICE_ALREADY_RUNNING.
const errServiceAlreadyRunning = 1056

func isAlreadyRunning(err error) bool {
	code, ok := winsys.ErrnoOf(err)
	return ok && code == errServiceAlreadyRunning
}

// kill re-reads the service and terminates pid only if it is still the service's process and still running or
// stopping. It reports whether the kill happened.
func (p *pass) kill(pid uint32) bool {
	info, err := p.d.Win.QueryService(p.d.ServiceName)
	if err != nil || info.Pid != pid || (info.State != winsys.StateRunning && info.State != winsys.StateStopPending) {
		p.warn("kill skipped: the service changed since it was read", "pid", pid)
		return false
	}
	if err := p.d.Win.TerminateProcess(pid); err != nil {
		p.warn("kill failed", "pid", pid, "err", err.Error())
		p.event("ERROR", fmt.Sprintf("watchdog could not kill the frozen service (pid %d): %v", pid, err))
		return false
	}
	p.info("service process killed", "pid", pid)
	p.event("WARN", fmt.Sprintf("watchdog killed the frozen service (pid %d)", pid))
	return true
}

// Incident keys owned by the watchdog.
var (
	keySVC01        = notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	keySVC03        = notify.IncidentKey("service", "", "", faults.CodeSVC03, "") // older builds raised it
	keyMissed       = notify.IncidentKey("stale", "", "", faults.CodeSYS03, missedExtra)
	keyStateProblem = notify.IncidentKey("run_failed", "", "", faults.CodeSYS13, stateExtra)
)

const (
	missedExtra = "morning"
	stateExtra  = "watchdog_state"
)

// databaseWork closes resolved watchdog incidents and runs the morning check.
func (p *pass) databaseWork(db *store.DB, ntf Notifier, cfg *config.Config, plan Plan) {
	if plan.ServiceHealthy {
		for _, k := range []string{keySVC01, keySVC03} {
			if err := ntf.CloseKey(p.ctx, k, "service_ok"); err != nil {
				p.warn("closing service alert failed", "key", k, "err", err.Error())
			}
		}
	}
	if p.writable {
		if err := ntf.CloseKey(p.ctx, keyStateProblem, "state_ok"); err != nil {
			p.warn("closing state alert failed", "err", err.Error())
		}
	}

	configured := map[string]bool{"cloud": true, "nas": cfg.NAS != nil}
	readFailed := false

	// Resolve the open missed alert once every destination it named has a good run since its due time.
	if len(p.st.MissedDue) > 0 {
		rows := map[string][]RunRow{}
		for name, due := range p.st.MissedDue {
			if !configured[name] {
				continue
			}
			r, err := db.BackupRowsSince(p.ctx, name, due)
			if err != nil {
				p.warn("reading runs failed", "target", name, "err", err.Error())
				readFailed = true
				break
			}
			rows[name] = toRunRows(r)
		}
		if !readFailed {
			p.st.MissedDue = StillMissed(p.st.MissedDue, rows, configured)
			if len(p.st.MissedDue) == 0 {
				p.info("missed backups resolved")
				if err := ntf.CloseKey(p.ctx, keyMissed, "good_run"); err != nil {
					p.warn("closing missed alert failed", "err", err.Error())
				}
			}
		}
	}

	if !readFailed && MorningDue(p.now, p.st.LastMorningCheck) {
		results, err := p.morningCheck(db, cfg, plan.ServiceHealthy)
		if err != nil {
			p.warn("morning check could not read the database", "err", err.Error())
			readFailed = true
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
				if err := ntf.CloseKey(p.ctx, keyMissed, "good_run"); err != nil {
					p.warn("closing missed alert failed", "err", err.Error())
				}
			}
		}
	}
	if readFailed {
		p.addAlert(AlertDBUnreadable)
	}
}

// morningCheck evaluates every scheduled destination (cloud; NAS if configured).
func (p *pass) morningCheck(db *store.DB, cfg *config.Config, serviceAlive bool) ([]DestResult, error) {
	var installedAt time.Time
	if t, err := db.GetTime(p.ctx, store.KeyInstalledAt); err != nil {
		return nil, err
	} else if t != nil {
		installedAt = *t
	}
	dests := []DestInput{{Name: "cloud", Schedule: cfg.Cloud.Schedule}}
	if cfg.NAS != nil {
		dests = append(dests, DestInput{Name: "nas", Schedule: cfg.NAS.Schedule})
	}
	out := make([]DestResult, 0, len(dests))
	for _, dest := range dests {
		if due, err := LastDue(dest.Schedule, p.now); err == nil {
			rows, err := db.BackupRowsSince(p.ctx, dest.Name, due)
			if err != nil {
				return nil, err
			}
			dest.Rows = toRunRows(rows)
		}
		out = append(out, EvaluateDest(dest, p.now, installedAt, serviceAlive))
	}
	return out, nil
}

func toRunRows(rows []store.Run) []RunRow {
	out := make([]RunRow, 0, len(rows))
	for _, r := range rows {
		rr := RunRow{Status: r.Status}
		if r.StatusReason != nil {
			rr.Reason = *r.StatusReason
		}
		if r.StartedAt != nil {
			rr.StartedAt = *r.StartedAt
		}
		out = append(out, rr)
	}
	return out
}

// deliver sends this pass's alerts: through notify (stored, then sent) when the database is usable, otherwise
// directly, at most once per day per kind. Database and settings problems always go directly.
func (p *pass) deliver(db *store.DB, ntf Notifier) {
	for _, k := range p.alerts {
		p.event("WARN", "watchdog alert: "+string(k)+" ("+k.Code()+")")
		delivered := false
		if ntf == nil || k == AlertDBUnreadable || k == AlertConfigInvalid {
			delivered = p.fallback(k)
		} else if err := p.viaNotify(db, ntf, k); err != nil {
			p.warn("alert through notify failed: sending directly", "alert", string(k), "err", err.Error())
			delivered = p.fallback(k)
		} else {
			delivered = true
		}
		if k == AlertMissed {
			p.missedDelivered = delivered
		}
	}
}

func (p *pass) viaNotify(db *store.DB, ntf Notifier, k AlertKind) error {
	switch k {
	case AlertKilledFrozen, AlertKilledStopPending:
		// A warning, one mail per kill, no open incident left behind (so no RESOLVED mail either).
		return ntf.OneOff(p.ctx, "WARNING", k.Code(), nil, nil)
	case AlertMissed:
		ev := notify.Event{Code: k.Code(), Extra: missedExtra, Vars: MissedVars(p.missed)}
		if !p.writable {
			// The morning check repeats every pass without a state file: raise only while not yet mailed.
			return p.raiseOnce(db, ntf, keyMissed, ev)
		}
		return ntf.Raise(p.ctx, ev)
	case AlertStateUnwritable:
		return p.raiseOnce(db, ntf, keyStateProblem, notify.Event{Code: k.Code(), Extra: stateExtra})
	default: // AlertStoppedAgain, AlertStartFailed
		return p.raiseOnce(db, ntf, keySVC01, notify.Event{Code: k.Code()})
	}
}

// raiseOnce raises ev unless its incident is already open and mailed. A raised but unmailed incident is raised
// again, which retries the mail; nothing else would while the service is down.
func (p *pass) raiseOnce(db *store.DB, ntf Notifier, key string, ev notify.Event) error {
	if inc, err := db.GetIncident(p.ctx, key); err == nil && inc != nil && inc.ClosedAt == nil && inc.FirstMailedAt != nil {
		return nil
	}
	return ntf.Raise(p.ctx, ev)
}

// fallback sends k directly when the daily limit allows; it reports whether a mail went out.
func (p *pass) fallback(k AlertKind) bool {
	if !FallbackAllowed(k, p.now, p.st, p.writable) {
		return false
	}
	if err := p.d.Fallback.Send(p.ctx, k.Code(), p.now); err != nil {
		p.warn("direct alert mail failed", "alert", string(k), "err", err.Error())
		p.event("ERROR", "watchdog could not mail alert "+string(k)+": "+err.Error())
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
