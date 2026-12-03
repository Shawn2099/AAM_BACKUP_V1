//go:build sim && !windows

package office

import "errors"

// The harness runs on Windows only: real Windows handles and ACLs are the point. These stubs let the
// package compile elsewhere and fail at run time.

var errWindowsOnly = errors.New("office actor: Windows only")

type holder struct{}

func openHolder(abs, kind string) (*holder, error)              { return nil, errWindowsOnly }
func (h *holder) readAll() ([]byte, error)                      { return nil, errWindowsOnly }
func (h *holder) writeAt(b []byte, off int64) error             { return errWindowsOnly }
func (h *holder) close() error                                  { return nil }
func statSizeMtime(abs string) (int64, int64, error)            { return 0, 0, errWindowsOnly }
func denyRead(abs string, dir bool) error                       { return errWindowsOnly }
func allowRead(abs string) error                                { return errWindowsOnly }
func mmapPatch(string, int64, []byte, func([]byte) error) error { return errWindowsOnly }
