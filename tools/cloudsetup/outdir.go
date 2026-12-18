package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The key file is secret, so it is saved with an ACL that limits it to the current Windows user (WriteSecretFile).
// That can fail late and badly: a read-only folder, a pen drive with FAT or exFAT (icacls cannot set an ACL there),
// a missing right. The check below saves a small probe file the same way, before the sign-in, and deletes it again.

// ProbeOutputDir saves a probe file in dir with the same writer as the key file, then deletes it.
// It makes the folder when it is missing.
func ProbeOutputDir(dir string, write FileWriter) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("no folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	probe := filepath.Join(dir, ".aam-write-test-"+hex.EncodeToString(b[:])+".tmp")
	if err := write(probe, []byte("x")); err != nil {
		_ = os.Remove(probe)
		return err
	}
	if err := os.Remove(probe); err != nil {
		return fmt.Errorf("the test file could not be deleted again: %w", err)
	}
	return nil
}

// OutputFolderError says in plain words why a folder cannot hold the key file.
func OutputFolderError(dir string, err error) error {
	why := err.Error()
	low := strings.ToLower(why)
	hint := ""
	switch {
	case strings.Contains(low, "could not limit the file"):
		hint = " The drive may use FAT or exFAT (a pen drive often does): Windows cannot limit a file to one user there. Use a folder on an NTFS disk."
	case os.IsPermission(err) || strings.Contains(low, "access is denied") || strings.Contains(low, "read-only") || strings.Contains(low, "write-protected"):
		hint = " The folder or the drive may be read-only, or you have no right to write there."
	}
	return fmt.Errorf("The folder %s cannot hold the key file (%s).%s", dir, why, hint)
}

// DefaultFallbackFolder is the folder offered when the first one cannot be used.
func DefaultFallbackFolder() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("USERPROFILE")
	}
	return filepath.Join(home, "Desktop", "AAM Kit Output")
}

// CheckOutputFolder runs ProbeOutputDir and, when it fails, says why and asks for another folder (default fallback)
// until one works. With -yes (no questions) or when the input ends, it returns the error.
func CheckOutputFolder(pr *Prompter, dir, fallback string, write FileWriter) (string, error) {
	for {
		err := ProbeOutputDir(dir, write)
		if err == nil {
			return dir, nil
		}
		ferr := OutputFolderError(dir, err)
		fmt.Fprintln(pr.Out, ferr.Error())
		if pr.Yes {
			return "", ferr
		}
		next, aerr := pr.AskValid("Another folder for the key file", fallback, func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.New("Type a folder.")
			}
			return nil
		})
		if aerr != nil {
			return "", aerr
		}
		dir = strings.TrimSpace(next)
	}
}
