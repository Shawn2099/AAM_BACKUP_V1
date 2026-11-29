//go:build windows

package winsys

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
)

// ResolveFinalPath returns the final real path of an existing file or folder. filepath.EvalSymlinks does
// not follow directory junctions on Windows, so the kernel is asked instead: the path is opened with backup
// semantics (so folders can be opened) and GetFinalPathNameByHandle returns the target with junctions,
// symlinks and 8.3 names resolved. Any failure is returned, so callers fail closed.
func ResolveFinalPath(p string) (string, error) {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)

	size := uint32(512)
	for {
		buf := make([]uint16, size)
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], size, 0)
		if err != nil {
			return "", err
		}
		if n < size {
			return stripDevicePrefix(windows.UTF16ToString(buf[:n]))
		}
		// The buffer was too small: n is the required size including the terminating NUL.
		size = n + 1
	}
}

// stripDevicePrefix turns a device-form final path into the ordinary form: the extended prefix
// followed by C:\x becomes C:\x, and the extended UNC prefix followed by server\share\x becomes
// \\server\share\x. Any other form is an error.
func stripDevicePrefix(s string) (string, error) {
	const ext = `\\?\`
	const unc = `\\?\UNC\`
	switch {
	case strings.HasPrefix(s, unc):
		return `\\` + s[len(unc):], nil
	case strings.HasPrefix(s, ext):
		return s[len(ext):], nil
	}
	return "", fmt.Errorf("unexpected final path form %q", s)
}
