//go:build !windows

package winsys

// Drives has no drive letters off Windows.
func Drives() ([]Drive, error) { return nil, nil }
