// Package watchdog implements the scheduled-task service monitor (rules 0-4).
package watchdog

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/winsys"
)

// WinOps abstracts Windows SCM/process/EventLog operations for watchdog.
type WinOps interface {
	QueryService(name string) (winsys.ServiceInfo, error)
	StartService(name string) error
	TerminateProcess(pid uint32) error
	EventLog(id int, typ, msg string) error
}

// Notifier abstracts notify.Raise / CloseKey for watchdog.
type Notifier interface {
	Raise(ctx context.Context, e notify.Event) error
	CloseKey(ctx context.Context, key, note string) error
}

// Constants holds watchdog thresholds (03 s9).
type Constants struct {
	OverdueGrace          time.Duration
	HeartbeatStaleKill    time.Duration
	WatchdogMaxRuntime    time.Duration
	StopPendingKill       time.Duration
	MaintenanceFlagMaxAge time.Duration
	FailureRepeat         time.Duration
	FallbackMailTimeout   time.Duration
	HeartbeatMissingRuns  int
	ServiceStartsPerHour  int
	ServiceName           string
}

// DefaultConstants returns production watchdog constants (03 s9).
func DefaultConstants() Constants {
	return Constants{
		OverdueGrace:          4 * time.Hour,
		HeartbeatStaleKill:    30 * time.Minute,
		WatchdogMaxRuntime:    60 * time.Second,
		StopPendingKill:       10 * time.Minute,
		MaintenanceFlagMaxAge: 2 * time.Hour,
		FailureRepeat:         24 * time.Hour,
		FallbackMailTimeout:   15 * time.Second,
		HeartbeatMissingRuns:  2,
		ServiceStartsPerHour:  3,
		ServiceName:           winsys.ServiceName,
	}
}

// Deps holds dependencies for Run.
type Deps struct {
	Paths      paths.Paths
	Now        func() time.Time
	Win        WinOps
	LoadConfig func(path string) (*config.Config, error)
	OpenDB     func(ctx context.Context) (*store.DB, error)
	Notify     Notifier
	Fallback   FallbackSender
	Constants  Constants
	Log        *slog.Logger
}

type heartbeatJSON struct {
	At string `json:"at"`
}

// Run executes one watchdog pass (rules 0-4) and never returns an error.
func Run(ctx context.Context, d Deps) {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = applog.Discard()
	}
	if d.Constants.WatchdogMaxRuntime <= 0 {
		d.Constants = DefaultConstants()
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
		d.Fallback = DefaultFallback{
			Path:    d.Paths.LastGoodAlerts(),
			Timeout: d.Constants.FallbackMailTimeout,
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, d.Constants.WatchdogMaxRuntime)
	defer cancel()

	now := d.Now()

	// Rule 0: fresh maintenance.flag -> exit without writing state.
	if fi, err := sched.ReadMaintenanceFlag(d.Paths, now); err == nil && fi.Fresh {
		d.Log.Info("maintenance.flag active; watchdog skipping", applog.KeyEvent, applog.EvWatchdog)
		return
	}

	st, stErr := LoadState(d.Paths.WatchdogState())
	if stErr != nil {
		d.Log.Warn("watchdog state load error", applog.KeyEvent, applog.EvWatchdog, "err", stErr.Error())
	}
	st.LastRun = now

	var (
		pendingRaise *notify.Event
		serviceOK    bool
	)

	// Rules 1 & 2: SCM & heartbeat.
	if d.Win != nil {
		svc, err := d.Win.QueryService(d.Constants.ServiceName)
		if err != nil {
			d.Log.Error("QueryService failed", applog.KeyEvent, applog.EvWatchdog, "err", err.Error())
			_ = d.Win.EventLog(300, "WARN", "watchdog QueryService failed: "+err.Error())
		} else if svc.State != winsys.StateNotInstalled {
			if svc.State != winsys.StateStopPending {
				st.StopPendingSince = time.Time{}
			}
			switch svc.State {
			case winsys.StateStopped:
				st.HeartbeatMissing = 0
				if svc.StartType == "automatic" {
					recentStarts := trimSince(st.Starts, now.Add(-time.Hour))
					if len(recentStarts) >= d.Constants.ServiceStartsPerHour {
						pendingRaise = &notify.Event{Code: faults.CodeSVC03}
					} else {
						if err := d.Win.StartService(d.Constants.ServiceName); err != nil {
							d.Log.Error("StartService failed", applog.KeyEvent, applog.EvWatchdog, "err", err.Error())
						} else {
							st.Starts = append(st.Starts, now)
							_ = d.Win.EventLog(300, "WARN", "watchdog started service")
						}
					}
				}
			case winsys.StateStopPending:
				st.HeartbeatMissing = 0
				if st.StopPendingSince.IsZero() {
					st.StopPendingSince = now
				} else if now.Sub(st.StopPendingSince) > d.Constants.StopPendingKill && svc.Pid > 0 {
					_ = d.Win.TerminateProcess(svc.Pid)
					st.Kills = append(st.Kills, now)
					st.StopPendingSince = time.Time{}
					_ = d.Win.EventLog(300, "WARN", fmt.Sprintf("watchdog killed stuck STOP_PENDING pid %d", svc.Pid))
					pendingRaise = &notify.Event{Code: faults.CodeSVC02}
				}
			case winsys.StateRunning:
				hbTime, hbErr := readHeartbeatTime(d.Paths.Heartbeat())
				if hbErr != nil {
					if os.IsNotExist(hbErr) {
						st.HeartbeatMissing++
						if st.HeartbeatMissing >= d.Constants.HeartbeatMissingRuns && svc.Pid > 0 {
							_ = d.Win.TerminateProcess(svc.Pid)
							st.Kills = append(st.Kills, now)
							st.HeartbeatMissing = 0
							_ = d.Win.EventLog(300, "WARN", fmt.Sprintf("watchdog killed pid %d: heartbeat missing", svc.Pid))
							pendingRaise = &notify.Event{Code: faults.CodeSVC04}
						}
					}
				} else {
					st.HeartbeatMissing = 0
					if now.Sub(hbTime) > d.Constants.HeartbeatStaleKill && svc.Pid > 0 {
						_ = d.Win.TerminateProcess(svc.Pid)
						st.Kills = append(st.Kills, now)
						_ = d.Win.EventLog(300, "WARN", fmt.Sprintf("watchdog killed pid %d: stale heartbeat", svc.Pid))
						pendingRaise = &notify.Event{Code: faults.CodeSVC04}
					} else {
						serviceOK = true
					}
				}
			}
		}
	}

	// Rule 4 gate: config + DB health.
	cfg, cfgErr := d.LoadConfig(d.Paths.Config())
	if cfgErr != nil {
		sendFallbackWithCooldown(runCtx, d, &st, faults.CodeSYS12, now)
		_ = SaveState(d.Paths.WatchdogState(), st, now)
		return
	}

	db, dbErr := d.OpenDB(runCtx)
	if dbErr != nil {
		sendFallbackWithCooldown(runCtx, d, &st, faults.CodeSYS11, now)
		_ = SaveState(d.Paths.WatchdogState(), st, now)
		return
	}
	defer func() { _ = db.Close() }()

	// Deliver queued service incidents/closes now that DB is open.
	ntf := d.Notify
	if ntf == nil {
		ntf = notify.New(notify.Deps{DB: db, Config: func() *config.Config { return cfg }, Paths: d.Paths, Now: d.Now, Log: d.Log})
	}
	if pendingRaise != nil {
		_ = ntf.Raise(runCtx, *pendingRaise)
	}
	if serviceOK {
		for _, code := range []string{faults.CodeSVC01, faults.CodeSVC02, faults.CodeSVC03, faults.CodeSVC04} {
			_ = ntf.CloseKey(runCtx, notify.IncidentKey("service", "", "", code, ""), "service_ok")
		}
	}

	// Rule 3: Overdue check for enabled targets.
	installedAt, _ := db.GetTime(runCtx, store.KeyInstalledAt)
	var instTime time.Time
	if installedAt != nil {
		instTime = *installedAt
	}
	checkTarget := func(name string, maxHours int) {
		var lastGood time.Time
		if lg, err := db.LastGoodForTarget(runCtx, name); err == nil && lg != nil && lg.StartedAt != nil {
			lastGood = *lg.StartedAt
		}
		openInc := false
		tCopy := name
		if incs, err := db.OpenIncidents(runCtx, &tCopy); err == nil {
			for _, inc := range incs {
				if inc.Kind == "ACTION" && notify.HasRepeatCadence(inc.Class, inc.Kind) {
					openInc = true
					break
				}
			}
		}
		if od, _ := Overdue(OverdueTarget{
			Name:         name,
			LastGood:     lastGood,
			InstalledAt:  instTime,
			Period:       24 * time.Hour,
			MaxHours:     time.Duration(maxHours) * time.Hour,
			OpenIncident: openInc,
		}, now, d.Constants.OverdueGrace); od {
			_ = ntf.Raise(runCtx, notify.Event{
				Code:   faults.CodeSYS03,
				Target: name,
				Vars:   map[string]string{"target": faults.TargetPhrase(name)},
			})
		}
	}
	checkTarget("cloud", cfg.Cloud.MaxHours)
	if cfg.NAS != nil {
		checkTarget("nas", cfg.NAS.MaxHours)
	}

	_ = SaveState(d.Paths.WatchdogState(), st, now)
}

func sendFallbackWithCooldown(ctx context.Context, d Deps, st *State, code string, now time.Time) {
	if last, ok := st.FallbackSent[code]; ok && now.Sub(last) < d.Constants.FailureRepeat {
		return
	}
	if err := d.Fallback.Send(ctx, code, now); err != nil {
		d.Log.Error("fallback mail failed", applog.KeyEvent, applog.EvWatchdog, applog.KeyCode, code, "err", err.Error())
		return
	}
	st.FallbackSent[code] = now
	if d.Win != nil {
		_ = d.Win.EventLog(300, "WARN", "watchdog sent fallback mail: "+code)
	}
}

func readHeartbeatTime(path string) (time.Time, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, err
	}
	var hb heartbeatJSON
	if err := json.Unmarshal(raw, &hb); err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, hb.At)
}
