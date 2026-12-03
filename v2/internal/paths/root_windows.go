//go:build windows

package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// Resolve determines Root (%ProgramData%\AAM) and Bin (directory of the running executable).
// In testseams builds, AAM_HOME overrides both if set.
func Resolve() (Paths, error) {
	if resolveHook != nil {
		if p, ok := resolveHook(); ok {
			return p, nil
		}
	}

	pd := os.Getenv("ProgramData")
	if pd == "" || !filepath.IsAbs(pd) {
		return Paths{}, ErrNoProgramData
	}

	bin, err := ExeDir()
	if err != nil {
		return Paths{}, err
	}
	return New(filepath.Join(pd, "AAM"), bin), nil
}

// ExeDir returns the folder of the running executable, symbolic links resolved: Bin in production, and in a
// lab install too (the lab file names Root only).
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
