//go:build !windows

package winsys

import "os"

// RangeLocked is the Windows byte-range lock test of the source probe (#53). Other systems have no mandatory
// byte-range locks, so nothing is ever locked.
func RangeLocked(*os.File) (bool, error) { return false, nil }
