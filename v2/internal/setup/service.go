package setup

import (
	"time"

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
func EnsureService(w WinOps, exePath string) error {
	sp := winsys.InstallSpec{
		Name:        winsys.ServiceName,
		DisplayName: "AAM Backup Service",
		Description: "Automated unattended cloud and NAS backup service.",
		BinaryPath:  exePath,
		Account:     winsys.ServiceAccount,
		Delayed:     true,
	}
	if err := w.InstallService(sp); err != nil {
		return err
	}
	return w.SetRecovery(winsys.ServiceName, RecoveryActions(), RecoveryResetPeriod, true)
}

// RemoveService stops and deletes the AamBackup Windows service.
func RemoveService(w WinOps) error {
	_ = w.StopService(winsys.ServiceName, 30*time.Second)
	return w.DeleteService(winsys.ServiceName)
}
