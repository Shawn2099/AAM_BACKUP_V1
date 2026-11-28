// Package winsys wraps Windows OS APIs (Job Objects, SCM, DPAPI, WNet, Event Log).
package winsys

import "os"

// Job represents a Windows Job Object (or process-kill fallback on non-Windows).
type Job interface {
	Assign(p *os.Process) error
	Close() error
}
