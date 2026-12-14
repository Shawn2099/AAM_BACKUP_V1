//go:build !windows

package winsys

// IsFileInUse is always false off Windows: an open file can be removed there.
func IsFileInUse(error) bool { return false }
