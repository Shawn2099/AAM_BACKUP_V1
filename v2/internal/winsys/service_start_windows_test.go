//go:build windows

package winsys

import (
	"fmt"
	"syscall"
	"testing"
)

// ERROR_SERVICE_ALREADY_RUNNING (1056) from Start is success in StartService.
func TestIsAlreadyRunningErr(t *testing.T) {
	if !isAlreadyRunningErr(syscall.Errno(1056)) || !isAlreadyRunningErr(fmt.Errorf("start: %w", syscall.Errno(1056))) {
		t.Error("1056 must be 'already running', wrapped or not")
	}
	if isAlreadyRunningErr(syscall.Errno(1062)) || isAlreadyRunningErr(fmt.Errorf("x")) {
		t.Error("other errors are not 'already running'")
	}
}
