package setup

import (
	"context"
	"os"
	"time"

	"aam/internal/winsys"
)

// UninstallOptions controls setup.Uninstall (20 s6.10).
type UninstallOptions struct {
	KeepData    bool
	Purge       bool
	StopWait    time.Duration
	CurrentUser func() string
}

// Uninstall stops and removes the watchdog task, service, firewall rule, and optionally purges Root and
// the setup-created service account (20 s6.10). Best-effort: tries remaining steps even if one fails.
func Uninstall(ctx context.Context, d Deps, keepData, purge bool) Result {
	return UninstallWithOptions(ctx, d, UninstallOptions{KeepData: keepData, Purge: purge})
}

// UninstallWithOptions is the full form of Uninstall with StopWait and CurrentUser options.
func UninstallWithOptions(ctx context.Context, d Deps, opts UninstallOptions) Result {
	if d.Win == nil {
		d.Win = RealWin{}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if opts.StopWait <= 0 {
		opts.StopWait = 5*time.Minute + 30*time.Second
	}
	by := "setup"
	if opts.CurrentUser != nil {
		by = opts.CurrentUser()
	}

	var steps []StepResult
	if !d.Win.IsElevated() {
		steps = append(steps, StepResult{Name: "elevation", State: "failed", Detail: "administrator rights required"})
		return Result{Exit: 3, Steps: steps, Report: formatReport(steps)}
	}

	exitCode := 0
	record := func(name string, err error) {
		if err != nil {
			exitCode = 1
			steps = append(steps, StepResult{Name: name, State: "failed", Detail: err.Error()})
			return
		}
		steps = append(steps, StepResult{Name: name, State: "done"})
	}

	_ = writeMaintenanceFlag(d.Paths.MaintenanceFlag(), "uninstall", by, d.Now())

	// Delete watchdog task BEFORE stopping/deleting the service so watchdog cannot restart it (20 s6.10 step 3).
	record("task", RemoveWatchdogTask(d.Win))
	record("stop_service", d.Win.StopService(winsys.ServiceName, opts.StopWait))
	record("delete_service", d.Win.DeleteService(winsys.ServiceName))
	record("firewall", RemoveFirewall(ctx, d.Win))

	if opts.Purge && !opts.KeepData {
		record("event_source", d.Win.RemoveEventSource(winsys.EventSource))
		// Older installs created a dedicated account; current installs run as Local System and have none.
		// DeleteLocalUser returns nil when the account does not exist.
		if winsys.LegacyServiceAccount != "" { // empty in a lab: there is no lab legacy account
			record("legacy_service_account", d.Win.DeleteLocalUser(winsys.LegacyServiceAccount))
		}
		record("purge_root", os.RemoveAll(d.Paths.Root))
	}

	return Result{Exit: exitCode, Steps: steps, Report: formatReport(steps)}
}
