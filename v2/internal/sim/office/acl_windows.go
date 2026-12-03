//go:build sim && windows

package office

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// everyoneSID is used instead of a localized group name.
const everyoneSID = "*S-1-1-0"

func icaclsPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "icacls.exe")
}

func runIcacls(args ...string) error {
	cmd := exec.Command(icaclsPath(), args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// denyRead puts a deny-read ACE for Everyone on a file, or on a folder and (inherited) everything in it,
// as a partner hiding a file from everyone does. The owner can still change the ACL, so allowRead works.
func denyRead(abs string, dir bool) error {
	ace := everyoneSID + ":(R)"
	if dir {
		ace = everyoneSID + ":(OI)(CI)(R)"
	}
	return runIcacls(abs, "/deny", ace)
}

// allowRead removes every deny ACE for Everyone from the file or folder.
func allowRead(abs string) error {
	return runIcacls(abs, "/remove:d", everyoneSID)
}
