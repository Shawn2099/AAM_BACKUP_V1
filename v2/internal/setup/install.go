// Package setup implements install, uninstall, and Windows provisioning.
package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"aam/internal/config"
	"aam/internal/lab"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// WinOps abstracts winsys operations for setup (real in production, fake in tests).
type WinOps interface {
	IsElevated() bool
	// UserExists reports whether a local Windows account exists (read only: AAM never deletes one, P248).
	UserExists(account string) (bool, error)
	ApplyACL(ctx context.Context, argvs [][]string) error
	RegisterEventSource(source string) error
	RemoveEventSource(source string) error
	InstallService(sp winsys.InstallSpec) error
	SetRecovery(name string, actions []winsys.RecoveryAction, reset time.Duration, onNonCrash bool) error
	StartService(name string) error
	StopService(name string, wait time.Duration) error
	DeleteService(name string) error
	QueryService(name string) (winsys.ServiceInfo, error)
	QueryServiceConfig(name string) (winsys.ServiceConfig, error)
	QueryTask(name string) (winsys.TaskInfo, error)
	RegisterTask(spec winsys.TaskSpec) error
	DeleteTask(name string) error
	QueryFirewall(ruleName string) (winsys.FirewallRuleInfo, error)
	RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult
	// LongPathsEnabled and EnableLongPaths read and set the Windows long-path setting (P245).
	LongPathsEnabled() (bool, error)
	EnableLongPaths() error
}

// RealWin implements WinOps using package winsys.
type RealWin struct{}

func (RealWin) IsElevated() bool                               { return winsys.IsElevated() }
func (RealWin) UserExists(a string) (bool, error)              { return winsys.UserExists(a) }
func (RealWin) ApplyACL(c context.Context, a [][]string) error { return winsys.ApplyACL(c, a) }
func (RealWin) RegisterEventSource(s string) error             { return winsys.RegisterEventSource(s) }
func (RealWin) RemoveEventSource(s string) error               { return winsys.RemoveEventSource(s) }
func (RealWin) InstallService(sp winsys.InstallSpec) error     { return winsys.InstallService(sp) }
func (RealWin) SetRecovery(n string, a []winsys.RecoveryAction, r time.Duration, b bool) error {
	return winsys.SetRecovery(n, a, r, b)
}
func (RealWin) StartService(n string) error                 { return winsys.StartService(n) }
func (RealWin) StopService(n string, w time.Duration) error { return winsys.StopService(n, w) }
func (RealWin) DeleteService(n string) error                { return winsys.DeleteService(n) }
func (RealWin) QueryService(n string) (winsys.ServiceInfo, error) {
	return winsys.QueryService(n)
}
func (RealWin) QueryServiceConfig(n string) (winsys.ServiceConfig, error) {
	return winsys.QueryServiceConfig(n)
}
func (RealWin) QueryTask(n string) (winsys.TaskInfo, error) { return winsys.QueryTask(n) }
func (RealWin) RegisterTask(sp winsys.TaskSpec) error       { return winsys.RegisterTask(sp) }
func (RealWin) DeleteTask(n string) error                   { return winsys.DeleteTask(n) }
func (RealWin) QueryFirewall(n string) (winsys.FirewallRuleInfo, error) {
	return winsys.QueryFirewall(n)
}
func (RealWin) RunSystemTool(ctx context.Context, n string, a []string, l time.Duration) winsys.ToolResult {
	return winsys.RunSystemTool(ctx, n, a, l)
}
func (RealWin) LongPathsEnabled() (bool, error) { return winsys.LongPathsEnabled() }
func (RealWin) EnableLongPaths() error          { return winsys.EnableLongPaths() }

// Deps holds dependencies for Install / Uninstall.
type Deps struct {
	Win     WinOps
	Paths   paths.Paths
	Secrets *secrets.Store
	Now     func() time.Time
	// Probes runs the install probes; nil is RunProbes. Tests inject a fake so that no port is dialled and
	// no tool is started.
	Probes func(ctx context.Context, d ProbeDeps, in ProbeInput) ProbeReport
}

// ExitAnswersRequired is Install's exit code when a first install has no answers file (the CLI's usage code).
const ExitAnswersRequired = 2

// RestartNeededNote is the install report line of a re-run that changed settings while the service kept
// running (P227). The installer does not restart the service.
const RestartNeededNote = "The service kept running with the old settings. New settings take effect after a restart: use Settings → Restart on the dashboard."

// ErrAnswersRequired is the error of a first install (no config.toml) started without --answers.
var ErrAnswersRequired = errors.New("an answers file is required for a first install (no config.toml yet): aam install --answers <file>")

// ErrAdminPasswordRequired is the error of a first install whose answers have no admin_password (P198): without
// it the dashboard has no login to fix anything with. A re-run keeps the stored one.
var ErrAdminPasswordRequired = errors.New("admin_password is required in the answers file on a first install (no config.toml yet); it is optional on a re-run")

// Options configures Install.
type Options struct {
	AnswersPath string
	Quiet       bool
}

// StepResult records one setup step's outcome.
type StepResult struct {
	Name   string
	State  string // "done" | "unchanged" | "failed" | "skipped"
	Detail string
}

// Result is returned by Install and Uninstall.
type Result struct {
	Exit int
	// Warned is true when the install completed but a check failed (P197: exit stays 0; the CLI has no
	// "installed with warnings" code). The report and the dashboard carry the details.
	Warned bool
	Steps  []StepResult
	Report string
}

// Install performs idempotent first-install or re-run provisioning.
func Install(ctx context.Context, d Deps, o Options) Result {
	if d.Win == nil {
		d.Win = RealWin{}
	}
	if d.Now == nil {
		d.Now = time.Now
	}

	var (
		steps    []StepResult
		warned   bool   // a check failed; the install went on (P197)
		probeOut string // the probe section of the report, printed after the steps
		// P227: a re-run that changed config.toml. A running service keeps its old
		// settings until a restart, so the report says so.
		settingsChanged bool
	)
	fail := func(name string, err error, code int) Result {
		steps = append(steps, StepResult{Name: name, State: "failed", Detail: err.Error()})
		return Result{Exit: code, Steps: steps, Report: formatReport(steps) + probeOut}
	}

	// 0. Elevation check.
	if !d.Win.IsElevated() {
		return fail("elevation", fmt.Errorf("administrator rights required"), 3)
	}
	steps = append(steps, StepResult{Name: "elevation", State: "done"})

	// 1. Read answers if provided.
	var (
		hasAnswers bool
		ans        Answers
	)
	if o.AnswersPath != "" {
		var err error
		ans, err = ReadAnswers(o.AnswersPath)
		if err != nil {
			return fail("answers", err, 1)
		}
		hasAnswers = true
		// P198: a first install needs the admin password, or the dashboard has no login. Refused before
		// anything is created.
		if _, serr := os.Stat(d.Paths.Config()); os.IsNotExist(serr) && ans.AdminPassword == "" {
			return fail("answers", ErrAdminPasswordRequired, ExitAnswersRequired)
		}
		steps = append(steps, StepResult{Name: "answers", State: "done"})
	} else {
		// A first install has nothing to re-run from: say so instead of failing on the missing config.toml.
		if _, err := os.Stat(d.Paths.Config()); os.IsNotExist(err) {
			return fail("answers", ErrAnswersRequired, ExitAnswersRequired)
		}
		steps = append(steps, StepResult{Name: "answers", State: "skipped"})
	}

	// 2. Service account: always Local System (P52). Nothing is created; no password exists.
	steps = append(steps, StepResult{Name: "account", State: "done", Detail: winsys.ServiceAccount})

	// 3. Root dirs + ACLs.
	if err := d.Paths.EnsureDirs(); err != nil {
		return fail("dirs", err, 1)
	}
	if err := ApplyRootACL(ctx, d.Win, d.Paths.Root); err != nil {
		return fail("acl_root", err, 1)
	}
	steps = append(steps, StepResult{Name: "acl", State: "done"})

	// 4. Secrets, probes, then config, DB and the dashboard passwords. The probes run on the stored secrets.
	// A failed check never stops the install (P197): it is reported and raised on the dashboard.
	var cfg *config.Config
	if hasAnswers {
		c := ans.ToConfig()
		if s := lab.Active(); s != nil {
			// A lab dashboard listens on the lab port only (lab key dashboard_port); the source may not be a
			// production folder.
			c.Dashboard.Listen = s.Listen(c.Dashboard.Listen)
			if err := lab.CheckPath("source.path", c.Source.Path); err != nil {
				return fail("answers", err, 1)
			}
		}
		cfg = &c
		if d.Secrets != nil {
			if _, err := os.Stat(d.Paths.Secrets()); os.IsNotExist(err) {
				if err := d.Secrets.Create(); err != nil {
					return fail("secrets", err, 1)
				}
			}
			if err := ans.ApplySecrets(d.Secrets); err != nil {
				return fail("secrets", err, 1)
			}
			steps = append(steps, StepResult{Name: "secrets", State: "done"})
		}

		step, out, cloudFault, probesRan := runInstallProbes(ctx, d, ans, cfg)
		probeOut = out
		steps = append(steps, step)
		warned = cloudFault != ""

		// P197: with an answers file config.toml is always rewritten from the answers (a first install writes
		// it, a re-run replaces it), so a wrong bucket is corrected by running install again. The old file
		// is the diff base: an unchanged config is not rewritten, and Save keeps one .bak.
		var old *config.Config
		if _, err := os.Stat(d.Paths.Config()); err == nil {
			old, _ = config.Load(d.Paths.Config())
		}
		if old != nil && len(config.Diff(old, cfg)) > 0 {
			settingsChanged = true
		}
		// The database is opened below, so no config_changes row is written here (rec nil; the install
		// floor is installed_at). See D-151.
		if err := config.Save(ctx, d.Paths.Config(), old, cfg, "setup", nil, d.Now()); err != nil {
			return fail("config", err, 1)
		}
		if err := ApplyParentACL(ctx, d.Win, cfg.Source.Path); err != nil {
			return fail("acl_source_parent", err, 1)
		}
		db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: d.Paths.Root, Now: d.Now})
		if err != nil {
			return fail("store", err, 1)
		}
		seedInstallTargets(ctx, db, cfg, d.Now())
		if probesRan {
			recordCloudCheck(ctx, db, cloudFault, d.Now())
		}
		pwStep, pwErr := setDashboardPasswords(ctx, db, ans)
		_ = db.Close()
		if pwErr != nil {
			return fail("dashboard_password", pwErr, 1)
		}
		steps = append(steps, StepResult{Name: "config_db", State: "done"}, pwStep)
	} else {
		loaded, _, err := config.LoadAndValidate(d.Paths.Config(), config.DefaultEnv())
		if err != nil {
			return fail("config", err, 1)
		}
		cfg = loaded
		if s := lab.Active(); s != nil {
			c := *loaded
			c.Dashboard.Listen = s.Listen(c.Dashboard.Listen)
			cfg = &c
		}
		if db, _, derr := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: d.Paths.Root, Now: d.Now}); derr == nil {
			seedInstallTargets(ctx, db, cfg, d.Now())
			_ = db.Close()
		}
		steps = append(steps, StepResult{Name: "config_db", State: "unchanged"})
	}

	// 5. Windows objects: Event Log source, firewall, service, watchdog task.
	if err := d.Win.RegisterEventSource(winsys.EventSource); err != nil {
		return fail("event_source", err, 1)
	}
	if err := EnsureFirewall(ctx, d.Win, cfg.Dashboard.Listen); err != nil {
		return fail("firewall", err, 1)
	}
	// P211: say what an existing service was before it is reconfigured.
	steps = append(steps, ReportTakeover(d.Win)...)
	if err := EnsureService(d.Win, d.Paths.AamExe()); err != nil {
		return fail("service", err, 1)
	}
	if err := EnsureWatchdogTask(d.Win, d.Paths.AamExe(), d.Paths.RunDir(), d.Now()); err != nil {
		return fail("task", err, 1)
	}
	steps = append(steps, StepResult{Name: "windows_objects", State: "done"})

	// P211: remove stale services and tasks of older installs (the legacy account is only reported, P248). Warnings only.
	staleSteps, staleWarned := RemoveStale(d.Win)
	steps = append(steps, staleSteps...)
	warned = warned || staleWarned

	// P245: enable Windows long paths. A failed write is a warning only (P197).
	lpStep, lpWarned := EnsureLongPaths(d.Win)
	steps = append(steps, lpStep)
	warned = warned || lpWarned

	// 6. Start service if not running.
	svcInfo, err := d.Win.QueryService(winsys.ServiceName)
	if err == nil && svcInfo.State != winsys.StateRunning {
		if err := d.Win.StartService(winsys.ServiceName); err != nil {
			return fail("start_service", err, 1)
		}
		steps = append(steps, StepResult{Name: "start_service", State: "done"})
	} else {
		steps = append(steps, StepResult{Name: "start_service", State: "unchanged"})
		// P227: the running service has not read the new settings.
		if err == nil && svcInfo.State == winsys.StateRunning && settingsChanged {
			steps = append(steps, StepResult{Name: "restart_needed", State: "note", Detail: RestartNeededNote})
		}
	}

	return Result{Exit: 0, Warned: warned, Steps: steps, Report: formatReport(steps) + probeOut}
}

func seedInstallTargets(ctx context.Context, db *store.DB, cfg *config.Config, now time.Time) {
	targets := []string{"cloud"}
	if cfg != nil && cfg.NAS != nil {
		targets = append(targets, "nas")
	}
	_ = db.Write(ctx, func(tx *store.Tx) error {
		if _, ok, _ := tx.GetSetting(ctx, store.KeyInstalledAt); !ok {
			if err := tx.SetTime(ctx, store.KeyInstalledAt, now); err != nil {
				return err
			}
		}
		for _, tg := range targets {
			if _, ok, _ := tx.GetSetting(ctx, store.KeyBaselineSince(tg)); !ok {
				_ = tx.SetTime(ctx, store.KeyBaselineSince(tg), now)
			}
			if _, ok, _ := tx.GetSetting(ctx, store.KeyFirstRun(tg)); !ok {
				_ = tx.SetSetting(ctx, store.KeyFirstRun(tg), "1")
			}
		}
		return nil
	})
}

func formatReport(steps []StepResult) string {
	var sb strings.Builder
	for _, s := range steps {
		if s.Detail != "" {
			fmt.Fprintf(&sb, "%s: %s (%s)\n", s.Name, s.State, s.Detail)
		} else {
			fmt.Fprintf(&sb, "%s: %s\n", s.Name, s.State)
		}
	}
	return sb.String()
}
