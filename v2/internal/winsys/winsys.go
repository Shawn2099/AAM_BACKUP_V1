// Package winsys wraps Windows OS APIs (Job Objects, SCM, DPAPI, WNet, Event Log).
package winsys

import (
	"errors"
	"os"
)

// ErrDPAPI wraps Win32 DPAPI errors.
var ErrDPAPI = errors.New("winsys: DPAPI error")

// Job represents a Windows Job Object (or process-kill fallback on non-Windows).
type Job interface {
	Assign(p *os.Process) error
	Close() error
}

// DPAPI adapts Protect/Unprotect to a struct value (e.g. secrets.Cipher).
type DPAPI struct{}

// Protect encrypts plain with machine-scope DPAPI.
func (DPAPI) Protect(plain []byte) ([]byte, error) { return Protect(plain) }

// Unprotect decrypts blob with machine-scope DPAPI.
func (DPAPI) Unprotect(blob []byte) ([]byte, error) { return Unprotect(blob) }
