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
func (RealWin) ApplyACL(c context.Context, a [][]string) error { return winsys.ApplyACL(c, a) }
func (RealWin) ApplyACLLimit(c context.Context, a [][]string, l time.Duration) error {
	return winsys.ApplyACLLimit(c, a, l)
}
func (RealWin) SystemCanCreateFolders(p string) (bool, error) {
	return winsys.SystemCanCreateFolders(p)
}
func (RealWin) RegisterEventSource(s string) error         { return winsys.RegisterEventSource(s) }
func (RealWin) RemoveEventSource(s string) error           { return winsys.RemoveEventSource(s) }
func (RealWin) InstallService(sp winsys.InstallSpec) error { return winsys.InstallService(sp) }
func (RealWin) SetRecovery(n string, a []winsys.RecoveryAction, r time.Duration, b bool) error {
	return winsys.SetRecovery(n, a, r, b)
}
func (RealWin) StartService(n string) error {
	if err := winsys.StartService(n); !errors.Is(err, winsys.ErrAlreadyRunning) {
		return err
	}
	return nil // already running is success for setup, as before (#80 L2)
}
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
const RestartNeededNote = "AAM Backup still uses the old settings. The new settings start after a restart. To restart, open Settings on the dashboard. At the end, press \"Restart AAM Backup\"."

// ErrAnswersRequired is the error of a first install (no config.toml) started without --answers.
var ErrAnswersRequired = errors.New("A first install needs an answers file (there is no config.toml yet). Run: aam install --answers <file>")

// ErrAdminPasswordRequired is the error of a first install whose answers have no admin_password (P198): without
// it the dashboard has no login to fix anything with. A re-run keeps the stored one.
var ErrAdminPasswordRequired = errors.New("A first install needs admin_password in the answers file. A second run does not need it.")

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
		return fail("elevation", fmt.Errorf("this command needs administrator rights"), 3)
	}
	steps = append(steps, StepResult{Name: "elevation", State: "done"})

	// 1. Read answers if provided, and merge them into the existing config.toml (B1). Everything that can
	// refuse the answers runs here, before anything is created or written.
	var (
		hasAnswers bool
		ans        Answers
		oldCfg     *config.Config // the existing config.toml; nil on a first install
		cfg        *config.Config
	)
	if o.AnswersPath != "" {
		var err error
		ans, err = ReadAnswers(o.AnswersPath)
		if err != nil {
			return fail("answers", err, 1)
		}
		hasAnswers = true
		base, first, err := LoadBase(d.Paths.Config())
		if err != nil {
			return fail("config", err, 1) // never the defaults over an existing file (B1, #60)
		}
		if first {
			// P198: a first install needs the admin password, or the dashboard has no login.
			if ans.AdminPassword == "" {
				return fail("answers", ErrAdminPasswordRequired, ExitAnswersRequired)
			}
			if err := ans.CheckFirstInstall(); err != nil {
				return fail("answers", err, 1)
			}
		} else {
			oldCfg = &base
		}
		c, err := ans.Apply(base)
		if err != nil {
			return fail("answers", err, 1)
		}
		if s := lab.Active(); s != nil {
			// A lab dashboard listens on the lab port only (lab key dashboard_port); the source may not be a
			// production folder.
			c.Dashboard.Listen = s.Listen(c.Dashboard.Listen)
			if err := lab.CheckPath("source.path", c.Source.Path); err != nil {
				return fail("answers", err, 1)
			}
		}
		// The merged settings are checked now, so a bad value stops before the secrets are written (Save
		// checks them again).
		if probs := configErrors(&c); len(probs) > 0 {
			return fail("config", &config.Invalid{Problems: probs}, 1)
		}
		if oldCfg != nil && c.Source.Mode != oldCfg.Source.Mode {
			if err := checkModeSwitch(ctx, d.Paths.Root, oldCfg, &c); err != nil {
				return fail("source_mode", err, 1)
			}
		}
		cfg = &c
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
	// #55: the owner of the data folder is reset after the grants; a failed owner step is a warning (P197).
	ownerStep, ownerWarned, err := applyRootACL(ctx, d.Win, d.Paths.Root)
	if err != nil {
		return fail("acl_root", err, 1)
	}
	steps = append(steps, StepResult{Name: "acl", State: "done"}, ownerStep)
	warned = warned || ownerWarned

	// 4. Secrets, probes, then config, DB and the dashboard passwords. The probes run on the stored secrets.
	// A failed check never stops the install (P197): it is reported and raised on the dashboard.
	if hasAnswers {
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
		warned = warned || cloudFault != ""

		// B1: config.toml is the existing file with the answers merged in (a first install writes it from the
		// defaults), so a wrong bucket is corrected by running install again with that one key, and the
		// dashboard's settings stay. The old file is the diff base: an unchanged config is not rewritten, and
		// Save keeps one .bak. A re-run records the change in config_changes (actor setup, #60), like a
		// dashboard save; a first install records none (D-151: the install floor is installed_at).
		var (
			changes []config.Change
			db      *store.DB
			rec     config.Recorder
		)
		if oldCfg != nil {
			changes = config.Diff(oldCfg, cfg)
			settingsChanged = len(changes) > 0
			if settingsChanged {
				if db, _, err = store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: d.Paths.Root, Now: d.Now}); err != nil {
					return fail("store", err, 1)
				}
				rec = setupRecorder{db: db}
			}
		}
		if err := config.Save(ctx, d.Paths.Config(), oldCfg, cfg, "setup", rec, d.Now()); err != nil {
			if db != nil {
				_ = db.Close()
			}
			return fail("config", err, 1)
		}
		steps = append(steps, changeSteps(changes)...)
		if err := ApplyParentACL(ctx, d.Win, cfg.Source.Path); err != nil {
			if db != nil {
				_ = db.Close()
			}
			return fail("acl_source_parent", err, 1)
		}
		if db == nil {
			if db, _, err = store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: d.Paths.Root, Now: d.Now}); err != nil {
				return fail("store", err, 1)
			}
		}
		seedInstallTargets(ctx, db, cfg, d.Now())
		if probesRan {
			recordCloudCheck(ctx, db, cloudFault, d.Now())
		}
		pwSteps, pwErr := setDashboardPasswords(ctx, db, ans)
		_ = db.Close()
		if pwErr != nil {
			return fail("dashboard_password", pwErr, 1)
		}
		steps = append(steps, StepResult{Name: "config_db", State: "done"})
		steps = append(steps, pwSteps...)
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
	// B5, P197: a failed firewall rule is a warning; the dashboard still works on this server.
	if err := EnsureFirewall(ctx, d.Win, cfg.Dashboard.Listen); err != nil {
		steps = append(steps, StepResult{Name: "firewall", State: "warning", Detail: FirewallWarning(cfg.Dashboard.Listen) + ": " + err.Error()})
		warned = true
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

// configErrors returns the error-severity problems of cfg, as config.Save checks them.
func configErrors(cfg *config.Config) []config.Problem {
	var errs []config.Problem
	for _, p := range config.Validate(cfg, config.DefaultEnv()) {
		if p.Severity == config.SevError {
			errs = append(errs, p)
		}
	}
	return errs
}

// checkModeSwitch reads what the database knows of each destination that stays configured and applies
// ModeSwitchRefusal (#19). A database that cannot be read refuses the change: the layout cannot be proven.
func checkModeSwitch(ctx context.Context, root string, oldCfg, newCfg *config.Config) error {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: root})
	if err != nil {
		return fmt.Errorf("The answers change source_mode from %q to %q. AAM Backup cannot read the database to check what the destinations (NAS and cloud) hold (%v). Setup changed nothing.",
			oldCfg.Source.Mode, newCfg.Source.Mode, err)
	}
	defer func() { _ = db.Close() }()
	type dest struct {
		target string
		d      DestLayout
	}
	dests := []dest{{"cloud", DestLayout{
		Where: "the cloud storage " + strings.TrimSuffix(oldCfg.Cloud.Bucket+"/"+oldCfg.Cloud.Prefix, "/"),
		Moved: oldCfg.Cloud.Bucket != newCfg.Cloud.Bucket || oldCfg.Cloud.Prefix != newCfg.Cloud.Prefix,
	}}}
	if oldCfg.NAS != nil && newCfg.NAS != nil {
		dests = append(dests, dest{"nas", DestLayout{
			Where: "the NAS folder " + oldCfg.NAS.Path,
			Moved: !strings.EqualFold(strings.TrimRight(oldCfg.NAS.Path, `\`), strings.TrimRight(newCfg.NAS.Path, `\`)),
		}})
	}
	list := make([]DestLayout, 0, len(dests))
	for _, x := range dests {
		stored, _, err := db.GetSetting(ctx, store.KeySourceMode(x.target))
		if err != nil {
			return fmt.Errorf("The answers change source_mode. AAM Backup cannot read the stored layout of %s (%v). Setup changed nothing.", x.d.Where, err)
		}
		id, _, err := db.GetSetting(ctx, store.KeyAdoptedMarkerID(x.target))
		if err != nil {
			return fmt.Errorf("The answers change source_mode. AAM Backup cannot read the backup marker of %s (%v). Setup changed nothing.", x.d.Where, err)
		}
		x.d.Stored, x.d.Adopted = stored, id != ""
		list = append(list, x.d)
	}
	return ModeSwitchRefusal(oldCfg.Source.Mode, newCfg.Source.Mode, list)
}

// setupRecorder writes the config_changes row of an answers re-run (#60), as the dashboard's settingsRecorder
// does for a settings save.
type setupRecorder struct{ db *store.DB }

func (r setupRecorder) RecordConfigChange(ctx context.Context, rc config.ConfigChangeRecord) error {
	changes := make([]store.Change, 0, len(rc.Diff))
	for _, c := range rc.Diff {
		changes = append(changes, store.Change{Key: c.Key, OldValue: c.Old, NewValue: c.New})
	}
	jobs := make([]store.JobTarget, 0, len(rc.ScheduleJobs))
	for _, jt := range rc.ScheduleJobs {
		jobs = append(jobs, store.JobTarget{Job: jt.Job, Target: jt.Target})
	}
	return r.db.RecordConfigChange(ctx, store.ConfigChangeRecord{
		At: rc.At, Actor: rc.Actor, Changes: changes, ScheduleJobs: jobs, ClearDBRestored: rc.ClearDBRestored,
	})
}

// changeSteps lists each changed key of a re-run in the report, with its old and new value (B1). The
// healthcheck URL carries its check's secret token and is never printed (doctor row 35 does the same).
func changeSteps(changes []config.Change) []StepResult {
	out := make([]StepResult, 0, len(changes))
	for _, c := range changes {
		o, n := c.Old, c.New
		if c.Key == "notifications.healthcheck_url" {
			o, n = setOrEmpty(o), setOrEmpty(n)
		}
		out = append(out, StepResult{Name: "setting", State: "changed", Detail: fmt.Sprintf("%s: \"%s\" -> \"%s\"", c.Key, o, n)})
	}
	return out
}

func setOrEmpty(v string) string {
	if v == "" {
		return "(empty)"
	}
	return "(set)"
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
