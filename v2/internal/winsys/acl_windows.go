//go:build windows

package winsys

import (
	"context"
	"time"

	"golang.org/x/sys/windows"
)

// AccountSID resolves a Windows account name (e.g. .\AamBackupSvc) to its string SID.
func AccountSID(account string) (string, error) {
	sid, _, _, err := windows.LookupSID("", stripLocalPrefix(account))
	if err != nil {
		return "", err
	}
	return sid.String(), nil
}

// SetKeyACL restricts a TLS private key file to SYSTEM, Administrators, and the service account.
func SetKeyACL(path string) error {
	sid, err := AccountSID(ServiceAccount)
	if err != nil {
		return err
	}
	return ApplyACL(context.Background(), ACLKeyArgv(path, sid))
}

// ACLText returns `icacls <path>` output.
func ACLText(path string) (string, error) {
	res := RunSystemTool(context.Background(), "icacls", []string{path}, 15*time.Second)
	if res.SpawnErr != nil {
		return "", res.SpawnErr
	}
	return res.Stdout + res.Stderr, nil
}
