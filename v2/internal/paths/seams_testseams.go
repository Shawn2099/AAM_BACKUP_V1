//go:build testseams

package paths

import (
	"os"
	"path/filepath"
)

func init() {
	resolveHook = func() (Paths, bool) {
		home := os.Getenv("AAM_HOME")
		if home != "" && filepath.IsAbs(home) {
			return New(home, filepath.Join(home, "bin")), true
		}
		return Paths{}, false
	}
	rcloneExeOverrideFn = func() (string, bool) {
		p := os.Getenv("AAM_TOOL_RCLONE")
		if p != "" && filepath.IsAbs(p) {
			return p, true
		}
		return "", false
	}
}
