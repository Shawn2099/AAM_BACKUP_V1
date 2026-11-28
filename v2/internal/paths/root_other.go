//go:build !windows

package paths

import (
	"os"
	"path/filepath"
)

// Resolve on non-Windows platforms requires AAM_HOME to be set to an absolute path.
func Resolve() (Paths, error) {
	if resolveHook != nil {
		if p, ok := resolveHook(); ok {
			return p, nil
		}
	}

	home := os.Getenv("AAM_HOME")
	if home == "" || !filepath.IsAbs(home) {
		return Paths{}, ErrNoHome
	}
	return New(home, filepath.Join(home, "bin")), nil
}
