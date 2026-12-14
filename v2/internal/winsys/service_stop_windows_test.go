//go:build windows

package winsys

import (
	"fmt"
	"syscall"
	"testing"
)

// R4-2: ControlService(STOP) on a stopped service answers ERROR_SERVICE_NOT_ACTIVE; StopService treats it as success.
func TestIsNotActiveErr(t *testing.T) {
	if !isNotActiveErr(syscall.Errno(1062)) {
		t.Error("1062 must be 'not active'")
	}
	if !isNotActiveErr(fmt.Errorf("control: %w", syscall.Errno(1062))) {
		t.Error("wrapped 1062 must be 'not active'")
	}
	if isNotActiveErr(syscall.Errno(1060)) || isNotActiveErr(fmt.Errorf("x")) {
		t.Error("other errors are not 'not active'")
	}
}
