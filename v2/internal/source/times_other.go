//go:build !windows

package source

import (
	"io/fs"
	"time"
)

// creationTime has no portable meaning off Windows (Linux has no birth time in the stat data this
// package reads), so it reports no creation time and the source time is the mtime alone.
func creationTime(fi fs.FileInfo) (time.Time, bool) {
	return time.Time{}, false
}
