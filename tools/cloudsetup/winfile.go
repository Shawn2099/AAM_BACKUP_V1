package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"runtime"
)

// WriteSecretFile creates the file, limits its ACL to the current user (on
// Windows), and only then writes the data.
func WriteSecretFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if runtime.GOOS == "windows" {
		u, err := user.Current()
		if err != nil {
			os.Remove(path)
			return err
		}
		out, err := exec.Command("icacls", path, "/inheritance:r", "/grant:r", u.Username+":(F)").CombinedOutput()
		if err != nil {
			os.Remove(path)
			return fmt.Errorf("could not limit the file to your Windows user: %v: %s", err, out)
		}
	}
	return os.WriteFile(path, data, 0o600)
}
