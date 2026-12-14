package setup

import (
	"time"

	"aam/internal/lab"
	"aam/internal/winsys"
)

// RecoveryActions is the service failure recovery set (P94): restart after 1, 5 and 15 minutes, then take no
// action, so the service stays down after the third restart and the watchdog reports it.
func RecoveryActions() []winsys.RecoveryAction {
	return []winsys.RecoveryAction{
		{Type: "restart", Delay: time.Minute},
		{Type: "restart", Delay: 5 * time.Minute},
		{Type: "restart", Delay: 15 * time.Minute},
		{Type: "none"},
	}
}

// RecoveryResetPeriod is how long the service must run without failing before the failure count resets.
const RecoveryResetPeriod = 24 * time.Hour

// EnsureService installs or updates the AamBackup Windows service and its recovery actions. It always runs the
// service as Local System (winsys.ServiceAccount, no password), including on upgrade.
//
// In a lab (lab file active, build tag testseams) the service has its lab name (winsys.ServiceName was set
// by app.LabInit), a lab display name, and the lab file named in its own environment, so the service process
// reads the same lab file.
func EnsureService(w WinOps, exePath string) error {
	sp := winsys.InstallSpec{
		Name:        winsys.ServiceName,
		DisplayName: "AAM Backup Service",
		Description: "AAM Backup copies files to the NAS and to the cloud without a person.",
		BinaryPath:  exePath,
		Account:     winsys.ServiceAccount,
		Delayed:     true,
	}
	s := lab.Active()
	if s != nil {
		sp.DisplayName = "AAM Backup LAB " + s.Lane
		sp.Description = s.Banner() + " (test build; not a production install)."
	}
	if err := w.InstallService(sp); err != nil {
		return err
	}
	if s != nil {
		if err := labServiceEnv(winsys.ServiceName, []string{s.EnvLine}); err != nil {
			return err
		}
	}
	return w.SetRecovery(winsys.ServiceName, RecoveryActions(), RecoveryResetPeriod, true)
}

// labServiceEnv writes the service's environment (a variable so tests can capture it).
var labServiceEnv = winsys.SetServiceEnvironment

// RemoveService stops and deletes the AamBackup Windows service.
func RemoveService(w WinOps) error {
	_ = w.StopService(winsys.ServiceName, 30*time.Second)
	return w.DeleteService(winsys.ServiceName)
}
