package winsys

import "syscall"

const (
	errAlreadyAssigned = 85   // ERROR_ALREADY_ASSIGNED: treated as success (spec 21 s6.10)
	errNotConnected    = 2250 // ERROR_NOT_CONNECTED: cancelling a share that is not connected is success
)

// wnetAddResult maps the WNetAddConnection2W return code (NO_ERROR is 0) to the Go result.
// Every other code, 1219 included, is returned as the raw syscall.Errno.
func wnetAddResult(code uint32) error {
	if code == 0 || code == errAlreadyAssigned {
		return nil
	}
	return syscall.Errno(code)
}

// wnetCancelResult maps the WNetCancelConnection2W return code to the Go result.
func wnetCancelResult(code uint32) error {
	if code == 0 || code == errNotConnected {
		return nil
	}
	return syscall.Errno(code)
}
