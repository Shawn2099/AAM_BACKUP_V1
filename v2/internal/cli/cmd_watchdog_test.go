package cli_test

import (
	"errors"

	"aam/internal/winsys"
)

// The CLI tests' fakeWin also serves the watchdog, so `aam watchdog` in those tests never reaches the real
// service manager: the service reads as not installed and start or kill would fail.

func (f fakeWin) QueryService(string) (winsys.ServiceInfo, error) {
	return winsys.ServiceInfo{State: winsys.StateNotInstalled}, nil
}

func (f fakeWin) StartService(string) error { return errors.New("fake: no service manager in tests") }

func (f fakeWin) TerminateProcess(uint32) error { return errors.New("fake: no process kill in tests") }
