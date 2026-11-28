//go:build !windows

package winsys

import (
	"os"
	"sync"
	"syscall"
)

type fakeJob struct {
	mu     sync.Mutex
	procs  []*os.Process
	closed bool
}

// NewKillOnCloseJob returns a process-tracking fallback Job on non-Windows platforms.
func NewKillOnCloseJob() (Job, error) {
	return &fakeJob{}, nil
}

func (j *fakeJob) Assign(p *os.Process) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if p != nil {
		j.procs = append(j.procs, p)
	}
	return nil
}

func (j *fakeJob) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	for _, p := range j.procs {
		_ = p.Kill()
	}
	return nil
}

// HideWindowAttr returns nil on non-Windows platforms.
func HideWindowAttr() *syscall.SysProcAttr {
	return nil
}
