package setup

import (
	"fmt"

	"aam/internal/winsys"
)

// EnsureAccount creates or updates the local service account and grants required LSA rights.
func EnsureAccount(w WinOps, account string) (password string, err error) {
	if account == "" {
		account = winsys.ServiceAccount
	}
	pw, err := winsys.RandomPassword(32)
	if err != nil {
		return "", fmt.Errorf("generate password: %w", err)
	}
	exists, err := w.UserExists(account)
	if err != nil {
		return "", err
	}
	if !exists {
		if err := w.CreateLocalUser(account, pw, "AAM Backup service account"); err != nil {
			return "", err
		}
	} else {
		if err := w.SetLocalPassword(account, pw); err != nil {
			return "", err
		}
	}
	for _, right := range []string{"SeServiceLogonRight", "SeBackupPrivilege", "SeDenyInteractiveLogonRight", "SeDenyRemoteInteractiveLogonRight"} {
		if err := w.AddAccountRight(account, right); err != nil {
			return "", err
		}
	}
	if err := w.VerifyLogon(account, pw); err != nil {
		return "", err
	}
	return pw, nil
}
