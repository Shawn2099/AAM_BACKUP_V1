// Package maint is the daily maintenance job (spec 07 s3.2, s6.15). This file holds the job driver,
// its wiring and the result types; the FY steps live in fyactions.go.
package maint

import (
	"context"
	"io"
	"log/slog"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/clockwatch"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/fy"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/source"
	"aam/internal/store"
)

// Deps is the maintenance job wiring (07 s3.2).
type Deps struct {
	Store  *store.DB
	Notify MaintNotifier
	Clock  *clockcheck.Checker
	// ClockWatch applies the clock verdict (P188), shared with the runner and the scheduler. Nil: New builds one
	// over Clock (clockcheck.New() when Clock is nil too).
	ClockWatch *clockwatch.Watcher
	Source     MaintSourceFS
	Config     func() *config.Config
	Paths      paths.Paths
	Now        func() time.Time
	Log        *slog.Logger
	DiskFree   func(path string) (int64, error)
	Purge      func(dir string, age time.Duration, now time.Time) ([]string, error)
}

// Job is the maintenance job driver (07 s3.2).
type Job struct {
	d Deps
}

// Result is the outcome of Job.Run (07 s3.2). Status is "SUCCESS" or "FAILED" only.
type Result struct {
	Status string
	Fault  string
	Clock  clockcheck.Result
	Steps  []StepResult
}

// StepResult is one executed step of Job.Run (logged, not stored).
type StepResult struct {
	Name string
	OK   bool
	Err  string
}

// MaintNotifier is the notification surface maintenance uses (07 s3.2, 13).
type MaintNotifier interface {
	Raise(ctx context.Context, ev notify.Event) error
	CloseKey(ctx context.Context, key, reason string) error
	CloseFor(ctx context.Context, target, fyName string, classes []string, reason string) ([]string, error)
}

// MaintSourceFS creates FY folders in the source (09 s6.9).
type MaintSourceFS interface {
	CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error)
}

// SettingsGetter is satisfied by *store.DB and *store.Tx (07 s3.2).
type SettingsGetter interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
}

// Status values of Result.Status (03 s4.1). Exported so the runner maps a Result to its row.
const (
	StatusSuccess = "SUCCESS"
	StatusFailed  = "FAILED"
)

// Step names used in StepResult.Name.
const (
	stepClock      = "clock"
	stepFYFolders  = "fy_folders"
	stepFYDeadline = "fy_deadline"
)

// New returns the maintenance job driver (07 s3.2).
func New(d Deps) *Job {
	if d.ClockWatch == nil {
		checker := d.Clock
		if checker == nil {
			checker = clockcheck.New()
		}
		wd := clockwatch.Deps{Store: d.Store, Measure: checker, Now: d.Now, Log: d.Log}
		if d.Notify != nil {
			wd.Notify = d.Notify
		}
		d.ClockWatch = clockwatch.New(wd)
	}
	return &Job{d: d}
}

// Run executes the daily maintenance steps for row (07 s6.15).
func (j *Job) Run(ctx context.Context, row store.Run) Result {
	now := j.now()
	cfg := j.cfg()
	var res Result

	clk, clockErr := j.checkClock(ctx, row, now)
	res.Clock = clk
	res.Steps = append(res.Steps, StepResult{Name: stepClock, OK: clockErr == nil, Err: errText(clockErr)})
	if clockErr != nil {
		res.Fault = faults.CodeSYS13
	}
	if res.Fault == "" && clk.Kind == clockcheck.KindSkewed {
		res.Fault = faults.CodeCLK03
	}

	// Step 2: DB backup, never gated on clock trust.
	// Retention and the pruning of old database backups use the same gate as the NAS version purge
	// (guard.PurgeAllowed): only a clock confirmed by internet time (R2-3, R2-11).
	purgeOK, _ := guard.PurgeAllowed(string(clk.Kind))
	code, err := j.backupDB(ctx, now, purgeOK)
	res.Steps = append(res.Steps, StepResult{Name: stepDBBackup, OK: err == nil, Err: errText(err)})
	if err != nil && res.Fault == "" {
		res.Fault = code
	}

	// Step 3: retention, only on a clock confirmed by internet time (a purge must not use a wrong date).
	if purgeOK {
		err := j.purgeOld(ctx, now)
		res.Steps = append(res.Steps, StepResult{Name: stepRetention, OK: err == nil, Err: errText(err)})
		if err != nil && res.Fault == "" {
			res.Fault = faults.CodeSYS13
		}
	}

	fyOK := clk.AllowsFYActions()
	deadlineOK := clk.AllowsDeadlineAction()

	// Step 4: FY folders (fy mode and fyOK only, 07 s6.15 step 4).
	if cfg != nil && cfg.Source.Mode == fy.ModeFY && fyOK {
		err := j.createFYFolders(ctx, now, cfg)
		res.Steps = append(res.Steps, StepResult{Name: stepFYFolders, OK: err == nil, Err: errText(err)})
		if err != nil && res.Fault == "" {
			res.Fault = faults.CodeFY03
		}
		if err == nil {
			j.closeKey(ctx, "system:-:-:"+faults.CodeFY03, "condition_gone")
		}
	}

	// Step 5: previous-FY deadline per target (fy mode and deadlineOK only, 07 s6.15 step 5).
	if cfg != nil && cfg.Source.Mode == fy.ModeFY && deadlineOK {
		err := j.checkDeadlines(ctx, now, cfg, deadlineOK)
		res.Steps = append(res.Steps, StepResult{Name: stepFYDeadline, OK: err == nil, Err: errText(err)})
		if err != nil && res.Fault == "" {
			res.Fault = faults.CodeSYS13
		}
	}

	res.Status = StatusSuccess
	if res.Fault != "" {
		res.Status = StatusFailed
	}
	j.log().Info("maintenance", "status", res.Status, "fault", res.Fault, "clock", clk.Kind, "steps", len(res.Steps))
	return res
}

// checkClock runs step 1 (07 s6.15) through the shared clock watcher (P188): the newest run start (row
// excluded) gives the year-step facts of a result without internet time. The watcher writes clock_last and
// clock_state and raises or closes the clock incidents (one mail per episode, P164). A SKEWED result is not an
// error here; Run turns it into AAM-CLK-03. The error is always nil (kept for the step record).
func (j *Job) checkClock(ctx context.Context, row store.Run, now time.Time) (clockcheck.Result, error) {
	last, err := j.lastStarted(ctx, row.ID)
	if err != nil {
		// Fail closed: without history an offline clock is UNVERIFIED and not plausible (clockcheck s6.1).
		j.log().Warn("clock_history_unreadable", "err", err.Error())
		last = time.Time{}
	}
	return j.d.ClockWatch.Check(ctx, now, last, clockcheck.ForFY), nil
}

// lastStarted returns the newest run start in the database, ignoring the row with excludeID (27 s3.1,
// store.MaxStartedAt). Zero time means no history.
func (j *Job) lastStarted(ctx context.Context, excludeID int64) (time.Time, error) {
	last, err := j.d.Store.MaxStartedAt(ctx, excludeID)
	if err != nil || last == nil {
		return time.Time{}, err
	}
	return *last, nil
}

// closeKey closes an incident key; a failure is logged, never fails maintenance.
func (j *Job) closeKey(ctx context.Context, key, reason string) {
	if j.d.Notify == nil {
		return
	}
	if err := j.d.Notify.CloseKey(ctx, key, reason); err != nil {
		j.log().Warn("close_key_failed", "key", key, "err", err.Error())
	}
}

// now returns the caller's wall clock (Deps.Now, or the real clock when unset).
func (j *Job) now() time.Time {
	if j.d.Now != nil {
		return j.d.Now()
	}
	return time.Now()
}

// cfg returns the current configuration, or nil when no provider is wired.
func (j *Job) cfg() *config.Config {
	if j.d.Config == nil {
		return nil
	}
	return j.d.Config()
}

// log returns the job logger, or a logger that discards everything when none is wired.
func (j *Job) log() *slog.Logger {
	if j.d.Log != nil {
		return j.d.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// errText is the error text of a step, "" for nil.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
