//go:build testseams

package winsys

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// In a lab build with a lab file named (AAM_LAB_FILE in the environment, or "--lab-file", which sets it),
// shutdown.exe is never started: the lab stand-in set by SetLabShutdown runs with the same arguments, and
// with no stand-in set the call is refused. This guard sits under every caller of RunSystemTool (the NAS
// shutdown, the setup probes, anything later), so no path can reach the real tool. It reads the variable
// itself, so it holds even if the lab file failed to load.
func init() {
	labTool = func(name string) (string, bool, error) {
		if !strings.EqualFold(strings.TrimSpace(name), "shutdown") || os.Getenv("AAM_LAB_FILE") == "" {
			return "", false, nil
		}
		exe := labShutdownExe
		if exe == "" {
			return "", false, errors.New("winsys: LAB BUILD: no shutdown stand-in (shutdown_exe); the real shutdown.exe is never run in a lab")
		}
		if !filepath.IsAbs(exe) || strings.EqualFold(filepath.Base(exe), "shutdown.exe") {
			return "", false, errors.New("winsys: LAB BUILD: shutdown stand-in " + exe + " refused")
		}
		return exe, true, nil
	}
}
