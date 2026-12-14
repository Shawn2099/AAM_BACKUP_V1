//go:build windows

package winsys

import (
	"errors"

	"golang.org/x/sys/windows"
)

// IsFileInUse reports whether err is the Windows sharing violation: another handle holds the file open
// without delete sharing, so it cannot be removed now.
func IsFileInUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
