package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/snap"
	"aam/internal/lab"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// executeSeams are the composition seams Execute uses. Production leaves the zero value (the real wiring); the
// lifecycle tests set it to fake the clock checker, the cloud target, disk space and shadow copies.
var executeSeams composeSeams

// serviceAccepts is what the running service takes from the SCM. Pre-shutdown is the one that lets a backup
// stop cleanly when Windows restarts or shuts down (P219, R4-14).
const serviceAccepts = winsys.AcceptStop | winsys.AcceptShutdown | winsys.AcceptPreshutdown

// Options configures RunLifecycle for testing or production.
type Options struct {
	Paths paths.Paths
	Now   func() time.Time
	// Mono is the machine's running time, the partner of Now (lab.MonoFunc). Nil: the process's own
	// monotonic clock.
	Mono     func() time.Duration
	EventLog interface {
		Info(id int, msg string) error
		Warning(id int, msg string) error
		Error(id int, msg string) error
	}
	SkipChdir bool
	// EnsureFirewall makes the dashboard's firewall rule match the live listen address (R4-4). Nil skips it
	// (tests, and any caller that must not touch the firewall); RunService sets the real one.
	EnsureFirewall func(ctx context.Context, listen string) error
}

// Execute runs the Windows service lifecycle (steps 1-8 + stop).
func Execute(opts Options, _ []string, r <-chan winsys.ChangeRequest, s chan<- winsys.Status) (svcSpecific bool, code uint32) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	el := opts.EventLog
	if el == nil {
		el = winsys.EventLogAdapter{}
	}

	var curState = winsys.StateStartPending
	var cp uint32 = 1
	sendStatus := func(st winsys.Status) {
		curState = st.State
		s <- st
	}
	sendPending := func(waitHint time.Duration) {
		cp++
		sendStatus(winsys.Status{
			State:      winsys.StateStartPending,
			CheckPoint: cp,
			WaitHint:   uint32(waitHint / time.Millisecond),
		})
	}
	abortStartup := func() (bool, uint32) {
		sendStatus(winsys.Status{State: winsys.StateStopPending, CheckPoint: 1, WaitHint: 5000})
		_ = el.Info(101, "service stopped during startup")
		sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 0})
		return false, 0
	}
	pollControlDuringStart := func() (stop bool) {
		for {
			select {
			case req, ok := <-r:
				if !ok {
					return false
				}
				switch req.Cmd {
				case winsys.CmdStop, winsys.CmdShutdown, winsys.CmdPreshutdown:
					return true
				case winsys.CmdInterrogate:
					sendStatus(winsys.Status{State: curState, CheckPoint: cp, WaitHint: 30000})
				}
			default:
				return false
			}
		}
	}

	sendStatus(winsys.Status{State: winsys.StateStartPending, CheckPoint: 1, WaitHint: 30000})

	// Step 1: chdir, applog, SeBackupPrivilege.
	if !opts.SkipChdir {
		if err := os.Chdir(opts.Paths.Bin); err != nil {
			_ = el.Error(194, "cannot use program folder: "+err.Error())
			sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 1, ServiceSpecific: true})
			return true, 1
		}
	}
	log, logCloser, lerr := applog.Open(opts.Paths.LogsDir(), applog.Options{Prefix: "aam", Now: nowFn})
	if lerr != nil {
		log = applog.Discard()
		logCloser = io.NopCloser(nil)
		_ = el.Error(193, "app log not opened: "+lerr.Error())
	}
	defer func() { _ = logCloser.Close() }()
	// F7: a Go fatal error prints to stderr, which a service does not have. Point it at logs\crash-*.txt.
	if cf, cerr := applog.OpenCrashFile(opts.Paths.LogsDir(), nowFn()); cerr != nil {
		log.Warn("crash output file not opened", applog.KeyEvent, applog.EvStartupStep, "err", cerr.Error())
	} else {
		if serr := debug.SetCrashOutput(cf, debug.CrashOptions{}); serr != nil {
			log.Warn("crash output not set", applog.KeyEvent, applog.EvStartupStep, "err", serr.Error())
		}
		applog.PruneEmptyCrashFiles(opts.Paths.LogsDir(), filepath.Base(cf.Name()))
		defer func() {
			// Release the runtime's copy of the handle too, so the file can be removed once Execute returns.
			_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
			_ = cf.Close()
		}()
	}
	log = log.With("pid", os.Getpid(), "proc", "service")
	labS := lab.Active()
	if labS != nil {
		log.Warn(labS.Banner(), applog.KeyEvent, applog.EvStartupStep, "lab_file", labS.File, "service", labS.ServiceName)
		labS.SetFaultHandler(func(err error) {
			if err != nil {
				log.Error("LAB BUILD clock offset file unreadable", applog.KeyEvent, applog.EvStartupStep, "file", labS.ClockOffsetFile, "err", err.Error())
			} else {
				log.Warn("LAB BUILD clock offset file readable again", applog.KeyEvent, applog.EvStartupStep, "file", labS.ClockOffsetFile)
			}
		})
	}
	log.Info("service starting", applog.KeyEvent, applog.EvStartupStep, "step", 1, "version", buildinfo.Version)
	if err := winsys.EnablePrivilege("SeBackupPrivilege"); err != nil {
		log.Warn("privilege enable failed", applog.KeyEvent, applog.EvStartupStep, "privilege", "SeBackupPrivilege", "err", err.Error())
	}
	if pollControlDuringStart() {
		return abortStartup()
	}

	// Step 2: config.LoadAndValidate + secrets.Open.
	sendPending(30 * time.Second)
	cfg, probs, cfgErr := config.LoadAndValidate(opts.Paths.Config(), config.DefaultEnv())
	if cfgErr != nil {
		msg := cfgErr.Error()
		if len(probs) > 0 {
			msg = probs[0].Msg
		}
		log.Error("config invalid", applog.KeyEvent, applog.EvStartupStep, "step", 2, "err", msg)
		_ = el.Error(190, msg)
		sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 5, ServiceSpecific: true})
		return true, 5
	}
	for _, p := range probs {
		log.Warn("config warning", applog.KeyEvent, applog.EvStartupStep, "step", 2, "warning", p.Msg)
	}
	// A lab (lab file active) moves the dashboard to the lab port and refuses a production source folder.
	labCfg, lerr := LabConfig(cfg)
	if lerr != nil {
		log.Error("lab config refused", applog.KeyEvent, applog.EvStartupStep, "step", 2, "err", lerr.Error())
		_ = el.Error(190, lerr.Error())
		sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 5, ServiceSpecific: true})
		return true, 5
	}
	cfg = labCfg
	sec := secrets.Open(opts.Paths.Secrets(), winsys.DPAPI{})
	if _, err := sec.Snapshot(); err != nil {
		log.Error("secrets unreadable at startup", applog.KeyEvent, applog.EvStartupStep, "step", 2, applog.KeyCode, faults.CodeSYS14, "err", err.Error())
	}
	if pollControlDuringStart() {
		return abortStartup()
	}

	// Step 3-5: store.Open (quick_check, auto-restore, reader-version, migrations).
	sendPending(30 * time.Second)
	db, rep, dbErr := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeService,
		Root: opts.Paths.Root,
		Now:  nowFn,
	})
	if dbErr != nil {
		if errors.Is(dbErr, store.ErrReaderVersion) {
			log.Error("database reader version refused", applog.KeyEvent, applog.EvStartupStep, "step", 4, "err", dbErr.Error())
			_ = el.Error(191, "database is newer than this program")
			sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 6, ServiceSpecific: true})
			return true, 6
		}
		log.Error("database open failed", applog.KeyEvent, applog.EvStartupStep, "step", 3, "err", dbErr.Error())
		_ = el.Error(192, dbErr.Error())
		sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 7, ServiceSpecific: true})
		return true, 7
	}
	defer func() { _ = db.Close() }()

	if rep.RestoredFrom != "" {
		log.Warn("database auto-restored", applog.KeyEvent, applog.EvDBRestore, "from", rep.RestoredFrom)
	}
	if len(rep.Applied) > 0 {
		log.Info("database migrations applied", applog.KeyEvent, applog.EvMigration, "applied", rep.Applied, "pre_backup", rep.PreMigration)
	}

	seams := executeSeams
	if opts.Mono != nil {
		seams.mono = opts.Mono
	}
	a, err := compose(opts.Paths, cfg, sec, log, db, nowFn, el, seams)
	if err != nil {
		log.Error("app composition failed", applog.KeyEvent, applog.EvStartupStep, "step", 5, "err", err.Error())
		sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 1, ServiceSpecific: true})
		return true, 1
	}
	if err := a.Notify.WriteLastGood(cfg); err != nil {
		log.Warn("WriteLastGood failed", applog.KeyEvent, applog.EvStartupStep, "step", 5, "err", err.Error())
	}
	// A restored database (AAM-SYS-10) is a warning: dashboard banner and log only, no mail (C1).
	if pollControlDuringStart() {
		return abortStartup()
	}

	// Step 6: Acquire backup.lock while servicing SCM and writing heartbeat, then Sweep.
	// The heartbeat of the previous process is read before this step overwrites it: the gap and the boot id
	// tell a reboot from a crash (F12).
	prevHB, prevHBErr := sched.ReadHeartbeat(opts.Paths)
	var lk *runner.Lock
	lockWaitLogged := false
	for {
		var lerr error
		lk, lerr = a.Runner.AcquireLock()
		if lerr == nil {
			break
		}
		if !errors.Is(lerr, runner.ErrLockHeld) {
			log.Error("lock acquire failed", applog.KeyEvent, applog.EvStartupStep, "step", 6, "err", lerr.Error())
			sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 1, ServiceSpecific: true})
			return true, 1
		}
		if !lockWaitLogged {
			lockWaitLogged = true
			log.Info("waiting for backup.lock", applog.KeyEvent, applog.EvStartupStep, "step", 6)
		}
		_ = sched.WriteHeartbeat(opts.Paths, nowFn(), a.PID, a.BootID)
		sendPending(2 * sched.TickInterval)

		t := time.NewTimer(sched.TickInterval)
		select {
		case req, ok := <-r:
			t.Stop()
			if ok && (req.Cmd == winsys.CmdStop || req.Cmd == winsys.CmdShutdown || req.Cmd == winsys.CmdPreshutdown) {
				return abortStartup()
			}
			if ok && req.Cmd == winsys.CmdInterrogate {
				sendStatus(winsys.Status{State: curState, CheckPoint: cp, WaitHint: uint32(2 * sched.TickInterval / time.Millisecond)})
			}
		case <-t.C:
		}
	}
	defer func() { _ = lk.Release() }()

	flagPurpose := ""
	if info, ferr := sched.ReadMaintenanceFlag(opts.Paths, nowFn()); ferr == nil && info.Fresh {
		flagPurpose = info.Purpose
	}
	// R3-6: after an auto-restore the ledger may lack snapshots made since the last backup. Report the
	// unledgered ones in one WARN; deleting stays forbidden (only ledger IDs are ever deleted).
	if rep.RestoredFrom != "" {
		warnUnledgered(context.Background(), log, a.SnapMgr)
	}
	if _, err := a.Runner.Sweep(context.Background(), flagPurpose); err != nil {
		log.Error("startup sweep failed", applog.KeyEvent, applog.EvStartupStep, "step", 6, "err", err.Error())
	}

	// Step 7: Delete maintenance.flag if present.
	if err := os.Remove(opts.Paths.MaintenanceFlag()); err != nil && !os.IsNotExist(err) {
		log.Warn("delete maintenance.flag failed", applog.KeyEvent, applog.EvStartupStep, "step", 7, "err", err.Error())
	}

	// Step 8: the dashboard's certificate and server first (a failure disables the dashboard for this
	// run only), then report Running, Event Log 100, start sched + runner + web goroutines.
	if opts.EnsureFirewall != nil {
		sendPending(30 * time.Second)
		fwCtx, fwCancel := context.WithTimeout(context.Background(), 20*time.Second)
		if err := opts.EnsureFirewall(fwCtx, a.Config().Dashboard.Listen); err != nil {
			log.Warn("dashboard firewall rule not updated", applog.KeyEvent, applog.EvStartupStep, "step", 8, "err", err.Error())
		}
		fwCancel()
	}
	dash, dashCert, dashOK := a.dashboardSetup(log)
	sendStatus(winsys.Status{
		State:   winsys.StateRunning,
		Accepts: serviceAccepts,
	})
	_ = el.Info(100, fmt.Sprintf("service started %s", buildinfo.Version))
	startAttrs := []any{applog.KeyEvent, applog.EvServiceStart, "version", buildinfo.Version,
		"commit", buildinfo.Commit, "built", buildinfo.BuildDate, "boot_id", a.BootID, "pid", a.PID,
		"root", opts.Paths.Root, "source", cfg.Source.Path, "nas", cfg.NAS != nil, "dashboard", dashOK,
		"rclone", opts.Paths.RcloneExe()}
	if sum, mt, ferr := config.FileFingerprint(opts.Paths.Config()); ferr == nil {
		startAttrs = append(startAttrs, "config_sha256", sum, "config_mtime", buildinfo.TS(mt))
	} else {
		startAttrs = append(startAttrs, "config_fingerprint_err", ferr.Error())
	}
	if prevHBErr == nil {
		startAttrs = append(startAttrs, "last_heartbeat_at", buildinfo.TS(prevHB.At), "last_pid", prevHB.PID, "last_boot_id", prevHB.BootID, "last_version", prevHB.Version)
	} else if os.IsNotExist(prevHBErr) {
		startAttrs = append(startAttrs, "last_heartbeat", "none")
	} else {
		startAttrs = append(startAttrs, "last_heartbeat_err", prevHBErr.Error())
	}
	log.Info("service started", startAttrs...)

	schedCtx, cancelSched := context.WithCancel(context.Background())
	workCtx, cancelWork := context.WithCancel(context.Background())
	webCtx, cancelWeb := context.WithCancel(context.Background())
	panicCh := make(chan struct{}, 2)

	var wg sync.WaitGroup
	guard := func(name string, fn func()) { guardGo(&wg, log, el, panicCh, name, fn) }

	guard("sched", func() { a.Sched.Run(schedCtx) })
	guard("runner", func() { _ = a.Runner.Run(workCtx) })
	if dashOK {
		guard("web", func() { serveDashboard(webCtx, dash, dashCert, log, sched.TickInterval, a.dashAlerts(), el, a.dashboardPort) })
	}

	var exitCode uint32
	var budget = StopGrace + StopWriteSlack
	stopReason := "scm_closed"

loop:
	for {
		select {
		case req, ok := <-r:
			if !ok {
				break loop
			}
			switch req.Cmd {
			case winsys.CmdInterrogate:
				sendStatus(winsys.Status{
					State:   winsys.StateRunning,
					Accepts: serviceAccepts,
				})
			case winsys.CmdStop:
				stopReason = "service_stop"
				budget = StopGrace + StopWriteSlack
				break loop
			case winsys.CmdPreshutdown:
				// P219, R4-14: Windows gives a pre-shutdown stop 180 s by default (a plain shutdown control only a few
				// seconds), so it gets the same clean stop as a service stop: the run rows end ABANDONED "stop".
				stopReason = "preshutdown"
				budget = PreshutdownStopGrace + PreshutdownSlack
				break loop
			case winsys.CmdShutdown:
				stopReason = "shutdown"
				budget = ShutdownStopGrace + ShutdownSlack
				break loop
			}
		case <-a.restartCh:
			exitCode = RestartExitCode
			stopReason = "restart_requested"
			budget = StopGrace + StopWriteSlack
			break loop
		case <-panicCh:
			exitCode = 8
			stopReason = "panic"
			budget = StopGrace + StopWriteSlack
			break loop
		}
	}

	// Stop sequence.
	sendStatus(winsys.Status{
		State:      winsys.StateStopPending,
		CheckPoint: 1,
		WaitHint:   uint32(budget / time.Millisecond),
	})
	cancelSched()
	cancelWork()
	cancelWeb() // web Shutdown: in-flight requests finish, bounded (26 s6.7 step 4)

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	timer := time.NewTimer(budget)
	clean := true
	select {
	case <-done:
		timer.Stop()
	case <-timer.C:
		clean = false
		attrs := []any{applog.KeyEvent, applog.EvServiceStop, "reason", stopReason, "budget_s", int(budget / time.Second)}
		attrs = append(attrs, runningRowsAttrs(db, stopDBTimeout)...)
		log.Warn("stop budget elapsed with work still running", attrs...)
	}

	_ = el.Info(101, "service stopped ("+stopReason+")")
	log.Info("service stopped", applog.KeyEvent, applog.EvServiceStop, "reason", stopReason, "code", exitCode,
		"budget_s", int(budget/time.Second), "clean", clean)
	sendStatus(winsys.Status{
		State:           winsys.StateStopped,
		ExitCode:        exitCode,
		ServiceSpecific: exitCode != 0,
	})
	return exitCode != 0, exitCode
}

// warnUnledgered logs one WARN listing shadow copies that are in no ledger row (R3-6). Report only.
func warnUnledgered(ctx context.Context, log *slog.Logger, m *snap.Manager) {
	un, err := m.Unledgered(ctx)
	if err != nil {
		log.Warn("snapshot check after database restore failed", applog.KeyEvent, applog.EvStartupStep, "step", 6, "err", err.Error())
		return
	}
	if len(un) == 0 {
		return
	}
	ids := make([]string, 0, len(un))
	for _, s := range un {
		ids = append(ids, s.ID+" "+s.Volume+" "+s.CreatedAt.UTC().Format(time.RFC3339))
	}
	log.Warn("shadow copies not in the restored database; not deleted", applog.KeyEvent, applog.EvDBRestore, "count", len(un), "snapshots", ids)
}

// eventErrorLog is the Event Log surface the panic guard writes to.
type eventErrorLog interface {
	Error(id int, msg string) error
}

// guardGo runs fn in a goroutine counted by wg. A panic is logged with its stack (the worker's own stack when the
// runner raised a *runner.WorkerPanic, #48), written to the Event Log (102) and signalled on panicCh, so the
// service stops with exit code 8 and leaves evidence.
func guardGo(wg *sync.WaitGroup, log *slog.Logger, el eventErrorLog, panicCh chan<- struct{}, name string, fn func()) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			if rec := recover(); rec != nil {
				stack := debug.Stack()
				var wp *runner.WorkerPanic
				if e, ok := rec.(error); ok && errors.As(e, &wp) {
					stack = wp.Stack
				}
				log.Error("goroutine panic", applog.KeyEvent, applog.EvPanic, "goroutine", name, "panic", rec, "stack", string(stack))
				_ = el.Error(102, fmt.Sprintf("service panic in %s: %v", name, rec))
				select {
				case panicCh <- struct{}{}:
				default:
				}
			}
		}()
		fn()
	}()
}

// stopDBTimeout bounds the one database read of the stop path, so a stuck database cannot hold the stop.
const stopDBTimeout = 5 * time.Second

// runningRowsAttrs reads the still-running rows for the stop log line. The read has its own short timeout.
func runningRowsAttrs(db interface {
	Running(context.Context) ([]store.Run, error)
}, timeout time.Duration) []any {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	rows, err := db.Running(ctx)
	if err != nil {
		return []any{"running_rows_err", err.Error()}
	}
	ids := make([]int64, 0, len(rows))
	for _, rw := range rows {
		ids = append(ids, rw.ID)
	}
	return []any{"running_rows", ids}
}
