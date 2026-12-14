package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"runtime"
)

// SecretFileGrants are the icacls grants of a secret file besides the current user: the Administrators group (SID
// S-1-5-32-544, the same in every language). The AAM Backup installer runs as an administrator, and that can be another
// Windows account than the one that ran AAM Cloud Setup (a non-admin login that types an administrator's password at
// the Windows question): it must still read the key file. An administrator can take any file anyway, so this hides
// nothing from anyone who could not get it already.
var SecretFileGrants = []string{"*S-1-5-32-544:(F)"}

// WriteSecretFile creates the file, limits its ACL to the current user and the administrators of this PC (on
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
		args := append([]string{path, "/inheritance:r", "/grant:r", u.Username + ":(F)"}, SecretFileGrants...)
		out, err := exec.Command("icacls", args...).CombinedOutput()
		if err != nil {
			os.Remove(path)
			return fmt.Errorf("could not limit the file to your Windows user: %v: %s", err, out)
		}
	}
	return os.WriteFile(path, data, 0o600)
}
