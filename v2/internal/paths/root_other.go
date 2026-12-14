//go:build !windows

package paths

import (
	"fmt"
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

// ExeDir returns the folder of the running executable, symbolic links resolved.
func ExeDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("paths: executable: %w", err)
	}
	resolvedExe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("paths: eval symlinks: %w", err)
	}
	return filepath.Dir(resolvedExe), nil
}
