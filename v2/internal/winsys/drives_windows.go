//go:build windows

package winsys

import "golang.org/x/sys/windows"

// Drives lists the fixed drives (the hard disks of this PC), in letter order. Removable drives (USB sticks,
// card readers), mapped network drives, CD drives and RAM disks are left out: a backup source on a USB stick
// or on the network is not a safe place for the data of the firm (2.1, B4). It reads nothing from the drives
// themselves, so an empty card reader does not stall it.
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
		if kind, ok := browsableKind(windows.GetDriveType(p)); ok {
			out = append(out, Drive{Root: root, Kind: kind})
		}
	}
	return out, nil
}

// browsableKind is the Kind of a drive type that the folder browser lists: only a fixed drive.
func browsableKind(driveType uint32) (string, bool) {
	if driveType == windows.DRIVE_FIXED {
		return "fixed", true
	}
	return "", false
}
