//go:build windows

package winsys

import (
	"errors"

	"golang.org/x/sys/windows"
)

// defineDosDevice calls DefineDosDeviceW; ERROR_FILE_NOT_FOUND (a removal of a name that is not defined,
// or not with that target) is errDosDeviceNotFound.
func defineDosDevice(flags uint32, name, target string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	err = windows.DefineDosDevice(flags, n, t)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return errDosDeviceNotFound
	}
	return err
}

// QueryDosDevice returns the targets of a DOS device name (first one first); a name that is not defined
// gives an empty list and no error. For tests and evidence.
func QueryDosDevice(name string) ([]string, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	buf := make([]uint16, 4096)
	k, err := windows.QueryDosDevice(n, &buf[0], uint32(len(buf)))
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	start := 0
	for i := 0; i < int(k); i++ {
		if buf[i] == 0 {
			if i > start {
				out = append(out, windows.UTF16ToString(buf[start:i]))
			}
			start = i + 1
		}
	}
	return out, nil
}
