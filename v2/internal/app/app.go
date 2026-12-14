// Package app is the composition root and Windows service lifecycle manager.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/audit"
	"aam/internal/core/clockwatch"
	"aam/internal/core/maint"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/snap"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/flowtrace"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/report"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

const (
	StopGrace         = 20 * time.Second
	StopWriteSlack    = 10 * time.Second
	ShutdownStopGrace = 10 * time.Second
	ShutdownSlack     = 5 * time.Second
	// PreshutdownStopGrace and PreshutdownSlack are the stop budget after a pre-shutdown control (P219, R4-14):
	// the same 30 s as a service stop, well inside the 180 s Windows allows by default.
	PreshutdownStopGrace = StopGrace
	PreshutdownSlack     = StopWriteSlack
	RestartExitCode      = 9
)

// App holds the composed long-lived service components.
type App struct {
	// mailSend is the send function of the notifier, also used by the dashboard's Send Test Email (nil = mail.Send).
	mailSend func(context.Context, mail.Settings, string, mail.Mail) mail.Result
	Paths   paths.Paths
	DB      *store.DB
	Secrets *secrets.Store
	Notify  *notify.Notifier
	Tool    *rclone.Tool
	Targets map[string]target.Target
	Runner  *runner.Runner
	Sched   *sched.Scheduler
	Log     *slog.Logger
	// ClockWatch is the one clock watcher of the scheduler, the runner and maintenance (P188).
	ClockWatch *clockwatch.Watcher

	Now      func() time.Time
	EventLog notify.EventLogWriter
	BootID   string
	PID      int
	// SnapMgr is the snapshot manager (also used by the runner).
	SnapMgr *snap.Manager

	cfg       atomic.Pointer[config.Config]
	startTime time.Time
	// uptime is this process's running time (the scheduler's startup grace clock); the dashboard's restart guard
	// reads it too (R1).
	uptime func() time.Duration

	restartMu sync.Mutex
	restartCh chan struct{}
}

// Foreground holds the subset of components used by foreground CLI commands.
type Foreground struct {
	Paths   paths.Paths
	DB      *store.DB
	Secrets *secrets.Store
	Notify  *notify.Notifier
	Tool    *rclone.Tool
	Targets map[string]target.Target
	Runner  *runner.Runner
	Log     *slog.Logger
}

// New composes all long-lived service components. The nas target (when [nas] is present) uses the
// app's own NAS wiring.
func New(p paths.Paths, cfg *config.Config, s *secrets.Store, log *slog.Logger, db *store.DB, nowFn func() time.Time, el notify.EventLogWriter) (*App, error) {
	return compose(p, cfg, s, log, db, nowFn, el, composeSeams{})
}

// compose builds the App. seams overrides the test seams (see composeSeams); its zero value keeps the
// production wiring. New and NewWithNASDeps both go through here.
func compose(p paths.Paths, cfg *config.Config, s *secrets.Store, log *slog.Logger, db *store.DB, nowFn func() time.Time, el notify.EventLogWriter, seams composeSeams) (*App, error) {
	if nowFn == nil {
		nowFn = time.Now
	}
	if log == nil {
		log = applog.Discard()
	}
	if el == nil {
		el = winsys.EventLogAdapter{}
	}

	a := &App{
		Paths:     p,
		DB:        db,
		Secrets:   s,
		Log:       log,
		Now:       nowFn,
		EventLog:  el,
		BootID:    winsys.BootID(),
		PID:       os.Getpid(),
		startTime: nowFn(),
		restartCh: make(chan struct{}, 1),
	}
	a.cfg.Store(cfg)

	// P281: a program from before named accounts writes only the settings hashes. Copy them to the users first.
	if db != nil {
		if changed, err := db.ReconcileSharedLogins(context.Background()); err != nil {
			log.Error("user reconcile failed", applog.KeyEvent, applog.EvStartupStep, "step", 5, "err", err.Error())
		} else if changed {
			log.Info("users updated from the old logins", applog.KeyEvent, applog.EvStartupStep, "step", 5)
		}
	}

	secFn := func() (secrets.Secrets, error) {
		if s == nil {
			return secrets.Secrets{}, secrets.ErrNotFound
		}
		return s.Snapshot()
	}

	mailSend := seams.mailSend
	if mailSend == nil {
		mailSend = MailSend() // nil (mail.Send) unless a lab names mail_ca
	}
	a.mailSend = mailSend
	a.Notify = notify.New(notify.Deps{
		DB:       db,
		Config:   a.Config,
		Secrets:  secFn,
		Send:     mailSend,
		HTTP:     notify.NewHealthcheckClient(cfg.Network.Proxy),
		EventLog: el,
		Protect:  winsys.Protect,
		Paths:    p,
		Now:      nowFn,
		Log:      log,
	})

	a.Tool = rclone.NewTool(p.RcloneExe(), nowFn, StopGrace, log).WithProxy(cfg.Network.Proxy)

	cloudTarget := seams.cloud
	if cloudTarget == nil {
		ct, err := CloudTarget(cloud.Options{
			Bucket:  cfg.Cloud.Bucket,
			Prefix:  cfg.Cloud.Prefix,
			Secrets: s,
		})
		if err != nil {
			return nil, err
		}
		cloudTarget = ct
	}
	a.Targets = map[string]target.Target{
		"cloud": cloudTarget,
	}
	if cfg.NAS != nil {
		nasSeams := seams.nas
		if nasSeams.DiskFree == nil {
			nasSeams.DiskFree = seams.diskFree
		}
		nasTarget, err := newNASTarget(cfg, s, db, log, nowFn, nasSeams)
		if err != nil {
			return nil, err
		}
		a.Targets["nas"] = nasTarget
	}

	// M4: the FY clock gate (07 s6.5 step 1) and the daily maintenance job (07 s6.14, s6.15) share one
	// clock checker. Maintenance rows run through maintJob (runner Deps.Maint).
	clk := seams.clock
	if clk == nil {
		clk = ClockChecker(nowFn, cfg.Network.Proxy)
	}
	// One clock watcher (P188) for the scheduler, the runner and maintenance: one episode, one mail. It only
	// reads the time. Mono is this process's running time; Go's monotonic clock does not follow Windows time
	// corrections. A lab service gets lab.MonoFunc() instead (seams.mono, H2): real running time plus the
	// lab's time-lapse skips, so a skip is not a clock jump and a recheck is due after 5 lab minutes.
	mono := seams.mono
	if mono == nil {
		monoStart := time.Now()
		mono = func() time.Duration { return time.Since(monoStart) }
	}
	// Scheduler uptime (startup grace): service.go always passes lab.MonoFunc(), so the seam is set in release too;
	// without it nowFn().Sub(a.startTime) would use
	// Go's monotonic reading, which a Windows date change does not move. A lab or fake clock moves the wall
	// reading, so with the seam set Uptime comes from it (review C2).
	monoAtCompose := mono()
	uptime := func() time.Duration { return nowFn().Sub(a.startTime) }
	if seams.mono != nil {
		uptime = func() time.Duration { return mono() - monoAtCompose }
	}
	a.uptime = uptime
	clockWatch := clockwatch.New(clockwatch.Deps{
		Store:   db,
		Notify:  a.Notify,
		Measure: clk,
		Now:     nowFn,
		Mono:    mono,
		Log:     log,
	})
	a.ClockWatch = clockWatch
	maintJob := maint.New(maint.Deps{
		Store:      db,
		Notify:     a.Notify,
		Clock:      clk,
		ClockWatch: clockWatch,
		Source:     maintSourceFS{},
		Config:     a.Config,
		Paths:      p,
		Now:        nowFn,
		Log:        log,
	})

	// The snapshot manager keeps its ledger in the database; it deletes only snapshots it recorded (P67, P151).
	var vss winsys.Snapshots = winsys.VSS{}
	if seams.snapshots != nil {
		vss = seams.snapshots
	}
	snapMgr := &snap.Manager{VSS: vss, Ledger: db, Now: nowFn, Log: log}

	// M6-C20c (D-218): the weekly_audit driver ("Verify Now", on its own snapshot, P118) and the weekly/monthly
	// report closure replace the M1 stubs.
	auditJob := audit.New(audit.Deps{
		Store:     db,
		Tool:      *a.Tool,
		Targets:   a.Targets,
		Notify:    a.Notify,
		Source:    auditSourceFS{},
		OddNames:  auditOddNames,
		Config:    a.Config,
		Now:       nowFn,
		Log:       log,
		Snapshots: snapMgr,
	})
	reportRun := func(ctx context.Context, kind report.Kind, scheduledFor time.Time) (string, string, string) {
		// Env is zero: the dashboard link falls back to the OS hostname and lookup, as the notifier does.
		return report.RunNoted(ctx, report.Deps{
			Store:      db,
			Config:     a.Config,
			Sender:     a.Notify,
			Env:        notify.URLEnv{},
			Now:        nowFn,
			AppVersion: buildinfo.Version,
			Log:        log,
		}, kind, scheduledFor)
	}

	// The trace "boot" is this process start (SIMULATION s3.1a): the machine boot ID alone would be shared by the
	// service, `aam run` and the watchdog, each restarting seq at 1.
	trace := flowtrace.New(p.TraceDir(), fmt.Sprintf("%s/pid%d/%s", a.BootID, a.PID, a.startTime.UTC().Format("20060102T150405.000Z")), nowFn, log)

	rnr, err := runner.New(runner.Deps{
		Store:      db,
		Tool:       a.Tool,
		Targets:    a.Targets,
		Notify:     a.Notify,
		Config:     a.Config,
		Paths:      p,
		Now:        nowFn,
		Log:        log,
		BootID:     a.BootID,
		PID:        a.PID,
		Clock:      clk,
		ClockWatch: clockWatch,
		Maint:      maintJob,
		Audit:      auditJob,
		Report:     reportRun,
		// nil keeps the real free-space call; tests inject seams.diskFree.
		DiskFree: seams.diskFree,
		Sleep:    seams.sleep,
		// Phase B: one source snapshot per run (core/snap over Windows VSS), the flow trace and the check nights.
		Snapshots:  runner.SnapManager(snapMgr),
		Trace:      trace,
		CheckNight: verify.IsCheckNight,
		// M2: G1, target guard, G3 and the daily verify are mandatory in production (review F1).
		EnableGuards: true,
		FlagPurpose: func() string {
			info, err := sched.ReadMaintenanceFlag(p, nowFn())
			if err != nil || !info.Fresh {
				return ""
			}
			return info.Purpose
		},
	})
	if err != nil {
		return nil, err
	}
	a.Runner = rnr

	a.SnapMgr = snapMgr
	a.Sched = sched.New(sched.Deps{
		Clock:  clockWatch,
		Store:  db,
		Runner: rnr,
		Notify: a.Notify,
		Paths:  p,
		Config: a.Config,
		Now:    nowFn,
		Uptime: uptime,
		PID:    a.PID,
		BootID: a.BootID,
		Log:    log,
	})

	return a, nil
}

// NewForeground builds the foreground subset (no scheduler, no web).
func NewForeground(p paths.Paths, cfg *config.Config, s *secrets.Store, log *slog.Logger, db *store.DB, nowFn func() time.Time) (*Foreground, error) {
	a, err := New(p, cfg, s, log, db, nowFn, nil)
	if err != nil {
		return nil, err
	}
	return &Foreground{
		Paths:   a.Paths,
		DB:      a.DB,
		Secrets: a.Secrets,
		Notify:  a.Notify,
		Tool:    a.Tool,
		Targets: a.Targets,
		Runner:  a.Runner,
		Log:     a.Log,
	}, nil
}

// Config returns the current live configuration snapshot.
func (a *App) Config() *config.Config {
	return a.cfg.Load()
}

// SetConfig atomically updates the live config and refreshes last_good_alerts.json.
func (a *App) SetConfig(c *config.Config) {
	lc, err := LabConfig(c)
	if err != nil {
		if a.Log != nil {
			a.Log.Error("lab config refused; the running configuration is kept", "err", err.Error())
		}
		return
	}
	c = lc
	a.cfg.Store(c)
	if a.Notify != nil {
		if err := a.Notify.WriteLastGood(c); err != nil && a.Log != nil {
			a.Log.Warn("WriteLastGood failed after SetConfig", applog.KeyEvent, applog.EvConfigSaved, "err", err.Error())
		}
	}
}

// RequestRestart triggers an asynchronous service stop with RestartExitCode (9).
func (a *App) RequestRestart() error {
	if a.Log != nil {
		a.Log.Info("restart requested", applog.KeyEvent, applog.EvServiceStop)
	}
	a.restartMu.Lock()
	defer a.restartMu.Unlock()
	select {
	case a.restartCh <- struct{}{}:
	default:
	}
	return nil
}
