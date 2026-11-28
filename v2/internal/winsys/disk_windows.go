//go:build windows

package winsys

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// DiskFreeBytes returns the bytes free to the calling user on the volume holding path.
// path may be a local path (C:\) or a UNC path (\host\share, \host\share\folder); a bare
// UNC share is normalised first (WIN-035).
func DiskFreeBytes(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(normaliseDiskPath(path))
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, fmt.Errorf("winsys: free space of %s: %w", path, err)
	}
	return clampFreeBytes(free), nil
}
