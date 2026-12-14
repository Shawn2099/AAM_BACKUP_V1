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

// SaveValues writes the values file next to the key file (the kit folder by default).
func SaveValues(p Plan, m MailResult) (string, error) {
	dir := filepath.Dir(p.KeyPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, CloudValuesFile)
	return path, os.WriteFile(path, []byte(ValuesText(p, m)), 0o644)
}
