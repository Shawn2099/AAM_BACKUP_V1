//go:build windows

package winsys

import "golang.org/x/sys/windows"

// Drives lists the fixed, removable and mapped network drives, in letter order. CD drives and RAM disks are left
// out. It reads nothing from the drives themselves, so an empty card reader does not stall it.
func Drives() ([]Drive, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	var out []Drive
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		switch windows.GetDriveType(p) {
		case windows.DRIVE_FIXED:
			out = append(out, Drive{Root: root, Kind: "fixed"})
		case windows.DRIVE_REMOVABLE:
			out = append(out, Drive{Root: root, Kind: "removable"})
		case windows.DRIVE_REMOTE:
			out = append(out, Drive{Root: root, Kind: "network"})
		}
	}
	return out, nil
}
