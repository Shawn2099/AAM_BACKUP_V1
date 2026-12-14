package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValuesText(t *testing.T) {
	old := madeStamp
	madeStamp = func() string { return "14-12-2026 10:00 on PC1" }
	defer func() { madeStamp = old }()
	p := testPlan()
	p.Firm, p.Prefix = "Sole Copy & Co", "main"
	p.KeyPath = filepath.Join(`C:\kit`, "sole-aam-key.json")
	m := MailResult{Asked: true, Account: "sender@gmail.com", TestTo: " a@x.in ", Passed: true}
	s := ValuesText(p, m)
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if lines[0] != "AAM Cloud values (made 14-12-2026 10:00 on PC1)" {
		t.Errorf("title line: %q", lines[0])
	}
	for _, w := range []string{
		"Firm Name: Sole Copy & Co", "Cloud Storage Name: " + p.Bucket, "Folder In The Cloud Storage: main",
		"Cloud Key File: sole-aam-key.json", "Email Service: Gmail", "Email Server Name: smtp.gmail.com",
		"Email Port: 587", "Email Account: sender@gmail.com", "Alerts Go To: a@x.in",
		"App Password: (paste the app password. It is not saved here.)",
	} {
		if !strings.Contains(s, w+"\r\n") {
			t.Errorf("values lack %q:\n%s", w, s)
		}
	}
	// without the mail step there are no mail lines
	if s2 := ValuesText(p, MailResult{}); strings.Contains(s2, "Email") || strings.Contains(s2, "App Password") {
		t.Errorf("mail lines without the mail step:\n%s", s2)
	}
}

func TestSaveValuesNextToKey(t *testing.T) {
	dir := t.TempDir()
	p := testPlan()
	p.KeyPath = filepath.Join(dir, "k-aam-key.json")
	path, err := SaveValues(p, MailResult{})
	if err != nil || filepath.Dir(path) != dir || filepath.Base(path) != "AAM Cloud values.txt" {
		t.Fatalf("path %q err %v", path, err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "private_key") {
		t.Error("secret in values file")
	}
}
