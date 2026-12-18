package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The labels of the values file are the labels of the AAM Backup installer (v2/installer/aam.iss), without the hint in
// brackets. docs/handover/FIELD_NAMES.md lists them. The installer reads this file and fills those fields.
const (
	CloudValuesFile = "AAM Cloud values.txt"

	LblFirm        = "Firm Name"
	LblBucket      = "Cloud Storage Name"
	LblPrefix      = "Folder In The Cloud Storage"
	LblKeyFile     = "Cloud Key File"
	LblMailService = "Email Service"
	LblMailHost    = "Email Server Name"
	LblMailPort    = "Email Port"
	LblMailUser    = "Email Account"
	LblAppPassword = "App Password"
	LblAlerts      = "Alerts Go To"
)

// madeStamp is "<date> on <PC>" for the title line. The installer shows the title line, so the person sees which
// client a values file was made for. A test replaces it.
var madeStamp = func() string {
	host, _ := os.Hostname()
	return time.Now().Format("02-01-2006 15:04") + " on " + host
}

// ValuesText is the text of "AAM Cloud values.txt": a title, then one "Label: value" per line. No secret is in it.
// The app password line is a comment only.
func ValuesText(p Plan, m MailResult) string {
	var b strings.Builder
	line := func(l, v string) { fmt.Fprintf(&b, "%s: %s\r\n", l, v) }
	b.WriteString("AAM Cloud values (made " + madeStamp() + ")\r\n")
	line(LblFirm, p.Firm)
	line(LblBucket, p.Bucket)
	line(LblPrefix, p.Prefix)
	line(LblKeyFile, filepath.Base(p.KeyPath))
	if m.Asked && !m.Skipped && m.Account != "" {
		line(LblMailService, "Gmail")
		line(LblMailHost, GmailHost)
		line(LblMailPort, fmt.Sprint(GmailPort))
		line(LblMailUser, m.Account)
		line(LblAppPassword, "(paste the app password. It is not saved here.)")
		if strings.TrimSpace(m.TestTo) != "" {
			line(LblAlerts, strings.TrimSpace(m.TestTo))
		}
	}
	return b.String()
}

// OtherPCLine is the line of the final screen for a Cloud Setup run on another PC than the main server (P304). The
// installer finds the key by its file name next to itself, so any folder or drive works.
func OtherPCLine(keyPath string) string {
	return "If you install on another PC: copy BOTH " + filepath.Base(keyPath) + " and " + CloudValuesFile +
		" into the AAM Support Kit folder on the main server."
}

// SaveValues writes the values file next to the key file (the kit folder by default).
func SaveValues(p Plan, m MailResult) (string, error) {
	dir := filepath.Dir(p.KeyPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, CloudValuesFile)
	return path, os.WriteFile(path, []byte(ValuesText(p, m)), 0o644)
}

// exeDir is the folder of this program (the kit folder), or "" when it is not known.
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

// SameFolder reports whether a and b name the same folder (Windows: case does not matter).
func SameFolder(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// KeysFolder is the folder on the support pen drive for the backup copy of the key file. It is OUTSIDE the kit
// folder, so CLEAN UP.cmd (which deletes *-aam-key.json in the kit) never touches it.
const KeysFolder = "AAM Keys (keep safe)"

// KeySavedLine says where the key file is. inKit: the key is in the kit folder, next to the installer.
func KeySavedLine(keyPath string, inKit bool) string {
	where := "It is saved in this folder (" + filepath.Dir(keyPath) + "), next to the installer."
	if !inKit {
		where = "It is saved in " + filepath.Dir(keyPath) + ". That is NOT the kit folder: the installer does not find it there."
	}
	return "The key file is secret. " + where + " Keep one backup copy in the folder \"" + KeysFolder +
		"\" on the support pen drive, outside the kit folder. Delete other copies after the install."
}

// FinalLines are the last lines of a READY run.
// copied: the app password is on the clipboard (the clipboard wait follows).
func FinalLines(keyPath string, inKit, copied bool) []string {
	var l []string
	if inKit {
		l = append(l, "Now run the installer from this folder: 3 - Install AAM Backup.cmd. It fills the boxes from the values file.")
	} else {
		l = append(l, "Copy BOTH files from "+filepath.Dir(keyPath)+": "+filepath.Base(keyPath)+" and "+CloudValuesFile+
			", into the AAM Support Kit folder, next to \"3 - Install AAM Backup.cmd\". Then run 3 - Install AAM Backup.cmd. It fills the boxes from the values file.")
	}
	l = append(l, OtherPCLine(keyPath),
		"Close the private browser window now: the client is then signed out of this PC.",
		"After the install, clean up: run CLEAN UP.cmd in the kit folder. It deletes AAM NAS values.txt, AAM Cloud values.txt, the key file, the setup summary, NAS Prepare.log, "+PeopleFile+" and "+LogFile+" in the kit folder, and the Google tools and any sign-in of AAM Cloud Setup on this PC. It does not touch the folder \""+KeysFolder+"\".")
	if copied {
		l[len(l)-1] += " The clipboard is cleared below."
	}
	if !inKit {
		l = append(l, "Also delete the files in "+filepath.Dir(keyPath)+" after the install.")
	}
	return l
}
