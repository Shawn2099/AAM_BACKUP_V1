package watchdog

import "aam/internal/winsys"

// SystemWin is the real Windows implementation of WinOps (fixes R1: without it nothing is started or killed).
type SystemWin struct{}

// QueryService reads the live service state, start type and PID.
func (SystemWin) QueryService(name string) (winsys.ServiceInfo, error) {
	return winsys.QueryService(name)
}

// StartService asks the SCM to start the service.
func (SystemWin) StartService(name string) error { return winsys.StartService(name) }

// TerminateProcess kills pid (the service process; its job object then ends rclone).
func (SystemWin) TerminateProcess(pid uint32) error { return winsys.TerminateProcess(int(pid)) }

// EventLog writes one Application Event Log entry.
func (SystemWin) EventLog(id int, typ, msg string) error { return winsys.EventLog(id, typ, msg) }
