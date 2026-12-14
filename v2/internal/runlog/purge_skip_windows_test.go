//go:build windows

package runlog

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

// Only the sharing violation on a crash file is skipped; every other error still counts.
func TestSkipCrashErr(t *testing.T) {
	if !skipCrashErr(true, windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("sharing violation on a crash file must be skipped")
	}
	if skipCrashErr(false, windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("sharing violation on a normal log file is still an error")
	}
	for _, e := range []error{windows.ERROR_ACCESS_DENIED, errors.New("boom")} {
		if skipCrashErr(true, e) {
			t.Fatalf("%v on a crash file must still be returned", e)
		}
	}
}
