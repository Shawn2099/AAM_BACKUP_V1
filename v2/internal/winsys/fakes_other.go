//go:build !windows

package winsys

import (
	"bytes"
	"fmt"
	"os"
	"sync"
	"syscall"
)

const fakeDPAPIMagic = "AAM_FAKE_DPAPI:"

// Protect provides a reversible non-Windows fake for DPAPI.
func Protect(plain []byte) ([]byte, error) {
	out := make([]byte, len(fakeDPAPIMagic)+len(plain))
	copy(out, fakeDPAPIMagic)
	copy(out[len(fakeDPAPIMagic):], plain)
	return out, nil
}

// Unprotect reverses the non-Windows fake Protect blob.
func Unprotect(blob []byte) ([]byte, error) {
	if !bytes.HasPrefix(blob, []byte(fakeDPAPIMagic)) {
		return nil, fmt.Errorf("%w: invalid blob", ErrDPAPI)
	}
	out := make([]byte, len(blob)-len(fakeDPAPIMagic))
	copy(out, blob[len(fakeDPAPIMagic):])
	return out, nil
}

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
