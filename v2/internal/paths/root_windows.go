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

	exe, err := os.Executable()
	if err != nil {
		return Paths{}, fmt.Errorf("paths: executable: %w", err)
	}
	resolvedExe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return Paths{}, fmt.Errorf("paths: eval symlinks: %w", err)
	}

	return New(filepath.Join(pd, "AAM"), filepath.Dir(resolvedExe)), nil
}
