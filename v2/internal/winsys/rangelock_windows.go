//go:build windows

package winsys

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// RangeLocked reports whether another handle holds an exclusive byte-range lock anywhere in the open file f
// (#53): database programs such as Tally lock ranges that need not start at byte 0, and a reader of such a range
// gets ERROR_LOCK_VIOLATION. It asks Windows for a shared lock on bytes 0 to the file's size, without waiting,
// and releases it at once. A shared lock is refused exactly when some byte in that range is locked exclusively by
// another handle; shared locks of others, and locks past the end of the file, do not count, because a reader is
// not stopped by them. One call, whatever the size. An empty file has nothing to read and is never locked.
//
// locked is true only on ERROR_LOCK_VIOLATION; any other failure is returned as err with locked false.
func RangeLocked(f *os.File) (locked bool, err error) {
	fi, err := f.Stat()
	if err != nil {
		return false, err
	}
	size := uint64(fi.Size())
	if size == 0 {
		return false, nil
	}
	h := windows.Handle(f.Fd())
	lo, hi := uint32(size), uint32(size>>32)
	ov := new(windows.Overlapped) // offset 0
	err = windows.LockFileEx(h, windows.LOCKFILE_FAIL_IMMEDIATELY, 0, lo, hi, ov)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if uerr := windows.UnlockFileEx(h, 0, lo, hi, ov); uerr != nil {
		return false, uerr
	}
	return false, nil
}
