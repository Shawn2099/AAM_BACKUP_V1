package winsys

import (
	"math"
	"strings"
)

// normaliseDiskPath prepares a path for GetDiskFreeSpaceEx (WIN-035). A bare UNC share
// (\host\share) gets the trailing backslash the API needs; any other path is returned
// unchanged: UNC paths with a folder below the share, local drive paths, and paths that
// already end with a backslash.
func normaliseDiskPath(p string) string {
	if !strings.HasPrefix(p, `\`) {
		return p
	}
	parts := strings.Split(p[2:], `\`)
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return p + `\`
	}
	return p
}

// clampFreeBytes converts a Win32 byte count to int64, clamped at MaxInt64.
func clampFreeBytes(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}
