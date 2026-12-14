//go:build windows

package winsys

import (
	"context"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// AccountSID resolves a Windows account name (e.g. .\Admin) to its string SID.
func AccountSID(account string) (string, error) {
	sid, _, _, err := windows.LookupSID("", stripLocalPrefix(account))
	if err != nil {
		return "", err
	}
	return sid.String(), nil
}

// SetKeyACL restricts a TLS private key file to SYSTEM (the service) and Administrators.
func SetKeyACL(path string) error {
	return ApplyACL(context.Background(), ACLKeyArgv(path))
}

// OwnerSID returns the SID of the owner of a file or folder, for example S-1-5-32-544 (#55).
func OwnerSID(path string) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	if owner == nil {
		return "", fmt.Errorf("no owner on %s", path)
	}
	return owner.String(), nil
}

// ACLText returns `icacls <path>` output.
func ACLText(path string) (string, error) {
	res := RunSystemTool(context.Background(), "icacls", []string{path}, 15*time.Second)
	if res.SpawnErr != nil {
		return "", res.SpawnErr
	}
	return res.Stdout + res.Stderr, nil
}

// SystemCanCreateFolders reads the DACL of path and reports whether Local System may already create
// subfolders in it (SystemMayCreateFolders). It only reads; it never walks child objects.
func SystemCanCreateFolders(path string) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false, err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return false, err
	}
	if dacl == nil {
		return true, nil // a NULL DACL grants everyone full access
	}
	aces := make([]ACE, 0, dacl.AceCount)
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var a *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &a); err != nil {
			return false, err
		}
		if a.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE && a.Header.AceType != windows.ACCESS_DENIED_ACE_TYPE {
			continue // object and callback ACEs: not used on plain folders
		}
		sid := (*windows.SID)(unsafe.Pointer(&a.SidStart))
		aces = append(aces, ACE{
			Allow: a.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE,
			Flags: a.Header.AceFlags,
			Mask:  uint32(a.Mask),
			SID:   sid.String(),
		})
	}
	return SystemMayCreateFolders(aces), nil
}
