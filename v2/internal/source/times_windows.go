package source

import (
	"io/fs"
	"syscall"
	"time"
)

// creationTime returns the creation time of a file on Windows, read from the Win32 attribute data that
// os.Stat, os.Lstat and DirEntry.Info attach to FileInfo.Sys(). ok is false when the data is absent or the
// creation time is unset.
func creationTime(fi fs.FileInfo) (time.Time, bool) {
	d, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok || d == nil {
		return time.Time{}, false
	}
	ft := d.CreationTime
	if ft.HighDateTime == 0 && ft.LowDateTime == 0 {
		return time.Time{}, false
	}
	return time.Unix(0, ft.Nanoseconds()), true
}
