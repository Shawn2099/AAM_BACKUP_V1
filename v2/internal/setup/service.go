package setup

import (
	"time"

	"aam/internal/winsys"
)

// EnsureService installs or updates the AamBackup Windows service and its recovery actions.
func EnsureService(w WinOps, exePath, account, password string) error {
	sp := winsys.InstallSpec{
		Name:        winsys.ServiceName,
		DisplayName: "AAM Backup Service",
		Description: "Automated unattended cloud and NAS backup service.",
		BinaryPath:  exePath,
		Account:     account,
		Password:    password,
		Delayed:     true,
	}
	if err := w.InstallService(sp); err != nil {
		return err
	}
	actions := []winsys.RecoveryAction{
		{Type: "restart", Delay: time.Minute},
		{Type: "restart", Delay: 5 * time.Minute},
		{Type: "restart", Delay: 15 * time.Minute},
	}
	return w.SetRecovery(winsys.ServiceName, actions, 24*time.Hour, true)
}

// RemoveService stops and deletes the AamBackup Windows service.
func RemoveService(w WinOps) error {
	_ = w.StopService(winsys.ServiceName, 30*time.Second)
	return w.DeleteService(winsys.ServiceName)
}
