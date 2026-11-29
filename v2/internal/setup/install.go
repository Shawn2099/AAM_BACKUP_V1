// Package setup implements install, uninstall, and Windows provisioning.
package setup

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// WinOps abstracts winsys operations for setup (real in production, fake in tests).
type WinOps interface {
	IsElevated() bool
	UserExists(account string) (bool, error)
	CreateLocalUser(account, password, comment string) error
	SetLocalPassword(account, password string) error
	DeleteLocalUser(account string) error
	AddAccountRight(account, right string) error
	VerifyLogon(account, password string) error
	AccountSID(account string) (string, error)
	ApplyACL(ctx context.Context, argvs [][]string) error
	RegisterEventSource(source string) error
	RemoveEventSource(source string) error
	InstallService(sp winsys.InstallSpec) error
	SetRecovery(name string, actions []winsys.RecoveryAction, reset time.Duration, onNonCrash bool) error
	StartService(name string) error
	StopService(name string, wait time.Duration) error
	DeleteService(name string) error
	QueryService(name string) (winsys.ServiceInfo, error)
	RegisterTask(spec winsys.TaskSpec) error
	DeleteTask(name string) error
	QueryFirewall(ruleName string) (winsys.FirewallRuleInfo, error)
	RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult
}

// RealWin implements WinOps using package winsys.
type RealWin struct{}

func (RealWin) IsElevated() bool                               { return winsys.IsElevated() }
func (RealWin) UserExists(a string) (bool, error)              { return winsys.UserExists(a) }
func (RealWin) CreateLocalUser(a, p, c string) error           { return winsys.CreateLocalUser(a, p, c) }
func (RealWin) SetLocalPassword(a, p string) error             { return winsys.SetLocalPassword(a, p) }
func (RealWin) DeleteLocalUser(a string) error                 { return winsys.DeleteLocalUser(a) }
func (RealWin) AddAccountRight(a, r string) error              { return winsys.AddAccountRight(a, r) }
func (RealWin) VerifyLogon(a, p string) error                  { return winsys.VerifyLogon(a, p) }
func (RealWin) AccountSID(a string) (string, error)            { return winsys.AccountSID(a) }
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
func (RealWin) RegisterTask(sp winsys.TaskSpec) error { return winsys.RegisterTask(sp) }
func (RealWin) DeleteTask(n string) error             { return winsys.DeleteTask(n) }
func (RealWin) QueryFirewall(n string) (winsys.FirewallRuleInfo, error) {
	return winsys.QueryFirewall(n)
}
func (RealWin) RunSystemTool(ctx context.Context, n string, a []string, l time.Duration) winsys.ToolResult {
	return winsys.RunSystemTool(ctx, n, a, l)
}

// Deps holds dependencies for Install / Uninstall.
type Deps struct {
	Win     WinOps
	Paths   paths.Paths
	Secrets *secrets.Store
	Now     func() time.Time
}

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
	Exit   int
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

	var steps []StepResult
	fail := func(name string, err error, code int) Result {
		steps = append(steps, StepResult{Name: name, State: "failed", Detail: err.Error()})
		return Result{Exit: code, Steps: steps, Report: formatReport(steps)}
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
		steps = append(steps, StepResult{Name: "answers", State: "done"})
	} else {
		steps = append(steps, StepResult{Name: "answers", State: "skipped"})
	}

	// 2. Service account.
	account := winsys.ServiceAccount
	if hasAnswers && ans.ServiceAccount != "" {
		account = ans.ServiceAccount
	}
	svcPass, err := EnsureAccount(d.Win, account)
	if err != nil {
		return fail("account", err, 1)
	}
	steps = append(steps, StepResult{Name: "account", State: "done", Detail: account})

	// 3. Root dirs + ACLs.
	if err := d.Paths.EnsureDirs(); err != nil {
		return fail("dirs", err, 1)
	}
	if err := ApplyRootACL(ctx, d.Win, d.Paths.Root, account); err != nil {
		return fail("acl_root", err, 1)
	}
	steps = append(steps, StepResult{Name: "acl", State: "done"})

	// 4. Config, secrets, DB.
	var cfg *config.Config
	if hasAnswers {
		c := ans.ToConfig()
		cfg = &c
		if _, err := os.Stat(d.Paths.Config()); os.IsNotExist(err) {
			// First install: the database is opened below, so no config_changes row is written here
			// (rec nil; the install floor is installed_at). See D-151.
			if err := config.Save(ctx, d.Paths.Config(), nil, cfg, "setup", nil, d.Now()); err != nil {
				return fail("config", err, 1)
			}
		}
		if d.Secrets != nil {
			if _, err := os.Stat(d.Paths.Secrets()); os.IsNotExist(err) {
				if err := d.Secrets.Create(); err != nil {
					return fail("secrets", err, 1)
				}
			}
			if err := ans.ApplySecrets(d.Secrets); err != nil {
				return fail("secrets", err, 1)
			}
		}
		if err := ApplyParentACL(ctx, d.Win, cfg.Source.Path, account); err != nil {
			return fail("acl_source_parent", err, 1)
		}
		db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: d.Paths.Root, Now: d.Now})
		if err != nil {
			return fail("store", err, 1)
		}
		_ = db.Write(ctx, func(tx *store.Tx) error {
			if _, ok, _ := tx.GetSetting(ctx, store.KeyInstalledAt); !ok {
				if err := tx.SetTime(ctx, store.KeyInstalledAt, d.Now()); err != nil {
					return err
				}
			}
			if _, ok, _ := tx.GetSetting(ctx, store.KeyBaselineSince("cloud")); !ok {
				_ = tx.SetTime(ctx, store.KeyBaselineSince("cloud"), d.Now())
			}
			if _, ok, _ := tx.GetSetting(ctx, store.KeyFirstRun("cloud")); !ok {
				_ = tx.SetSetting(ctx, store.KeyFirstRun("cloud"), "1")
			}
			return nil
		})
		_ = db.Close()
		steps = append(steps, StepResult{Name: "config_db", State: "done"})
	} else {
		loaded, _, err := config.LoadAndValidate(d.Paths.Config(), config.DefaultEnv())
		if err != nil {
			return fail("config", err, 1)
		}
		cfg = loaded
		steps = append(steps, StepResult{Name: "config_db", State: "unchanged"})
	}

	// 5. Windows objects: Event Log source, firewall, service, watchdog task.
	if err := d.Win.RegisterEventSource(winsys.EventSource); err != nil {
		return fail("event_source", err, 1)
	}
	if err := EnsureFirewall(ctx, d.Win, cfg.Dashboard.Listen); err != nil {
		return fail("firewall", err, 1)
	}
	if err := EnsureService(d.Win, d.Paths.AamExe(), account, svcPass); err != nil {
		return fail("service", err, 1)
	}
	if err := EnsureWatchdogTask(d.Win, d.Paths.AamExe(), d.Paths.RunDir(), d.Now()); err != nil {
		return fail("task", err, 1)
	}
	steps = append(steps, StepResult{Name: "windows_objects", State: "done"})

	// 6. Start service if not running.
	svcInfo, err := d.Win.QueryService(winsys.ServiceName)
	if err == nil && svcInfo.State != winsys.StateRunning {
		if err := d.Win.StartService(winsys.ServiceName); err != nil {
			return fail("start_service", err, 1)
		}
		steps = append(steps, StepResult{Name: "start_service", State: "done"})
	} else {
		steps = append(steps, StepResult{Name: "start_service", State: "unchanged"})
	}

	return Result{Exit: 0, Steps: steps, Report: formatReport(steps)}
}

// Uninstall stops and removes the service, scheduled task, firewall rule, and optionally purges Root/account.
func Uninstall(ctx context.Context, d Deps, keepData, purge bool) Result {
	if d.Win == nil {
		d.Win = RealWin{}
	}
	var steps []StepResult
	if !d.Win.IsElevated() {
		steps = append(steps, StepResult{Name: "elevation", State: "failed", Detail: "administrator rights required"})
		return Result{Exit: 3, Steps: steps, Report: formatReport(steps)}
	}
	_ = RemoveService(d.Win)
	_ = RemoveWatchdogTask(d.Win)
	_ = RemoveFirewall(ctx, d.Win)
	_ = d.Win.RemoveEventSource(winsys.EventSource)
	steps = append(steps, StepResult{Name: "windows_objects", State: "done"})

	if purge && !keepData {
		_ = d.Win.DeleteLocalUser(winsys.ServiceAccount)
		_ = os.RemoveAll(d.Paths.Root)
		steps = append(steps, StepResult{Name: "purge", State: "done"})
	}
	return Result{Exit: 0, Steps: steps, Report: formatReport(steps)}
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
