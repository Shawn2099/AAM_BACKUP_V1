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

func TestOtherPCLine(t *testing.T) {
	got := OtherPCLine(filepath.Join(`D:\some\folder`, "sole-aam-key.json"))
	want := "If you install on another PC: copy BOTH sole-aam-key.json and AAM Cloud values.txt into the AAM Support Kit folder on the main server."
	if got != want {
		t.Errorf("got %q", got)
	}
}

// TestRehearsalValuesFile writes "AAM Cloud values.txt" with the real writer for the site rehearsal
// (docs/ui/SITE_REHEARSAL_2026-12-14.md). It runs only when AAM_REHEARSAL_OUT names a folder.
func TestRehearsalValuesFile(t *testing.T) {
	dir := os.Getenv("AAM_REHEARSAL_OUT")
	if dir == "" {
		t.Skip("AAM_REHEARSAL_OUT not set")
	}
	p := testPlan()
	p.Firm, p.Bucket, p.Prefix = "Sole Copy & Co", "sole-copy-abc123", "main"
	p.KeyPath = filepath.Join(`C:\Users\support\Desktop\AAM_Support_Kit`, "sole-copy-aam-key.json") // the path of the other PC
	m := MailResult{Asked: true, Account: "aam.sender@gmail.com", TestTo: "owner@example.in", Passed: true}
	if err := os.WriteFile(filepath.Join(dir, CloudValuesFile), []byte(ValuesText(p, m)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log(ValuesText(p, m))
	t.Log(strings.ReplaceAll(InstallerValues(p), "\r\n", "\n"))
	t.Log(OtherPCLine(p.KeyPath))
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

// The clipboard is named only when the app password was copied (the wait that clears it follows only then).
func TestFinalLinesClipboardOnlyWhenCopied(t *testing.T) {
	k := filepath.Join(`C:\kit`, "s-aam-key.json")
	for _, inKit := range []bool{true, false} {
		if s := strings.Join(FinalLines(k, inKit, false), "\n"); strings.Contains(s, "clipboard") {
			t.Errorf("nothing copied, but the clipboard is named:\n%s", s)
		}
		if s := strings.Join(FinalLines(k, inKit, true), "\n"); !strings.Contains(s, "The clipboard is cleared below.") {
			t.Errorf("copied, but the clipboard line is missing:\n%s", s)
		}
	}
}

func TestFinalLinesKitOrNot(t *testing.T) {
	k := filepath.Join(`C:\kit`, "s-aam-key.json")
	in := strings.Join(FinalLines(k, true, false), "\n") + KeySavedLine(k, true)
	if !strings.Contains(in, "run the installer from this folder") || !strings.Contains(in, "next to the installer") {
		t.Errorf("in kit:\n%s", in)
	}
	o := filepath.Join(`C:\Users\x\Desktop\AAM Kit Output`, "s-aam-key.json")
	out := strings.Join(FinalLines(o, false, true), "\n") + KeySavedLine(o, false)
	for _, w := range []string{"Copy BOTH files from " + filepath.Dir(o), "s-aam-key.json and AAM Cloud values.txt", `next to "3 - Install AAM Backup.cmd"`, "NOT the kit folder"} {
		if !strings.Contains(out, w) {
			t.Errorf("fallback folder lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "next to the installer") {
		t.Errorf("fallback folder claims next to the installer:\n%s", out)
	}
	for _, s := range []string{in, out} {
		if !strings.Contains(s, KeysFolder) || strings.Contains(s, "Keep one copy of the key file on the support pen drive.") {
			t.Errorf("pen drive wording:\n%s", s)
		}
	}
	if !SameFolder(`C:\Kit\`, `c:\kit`) || SameFolder(`C:\kit`, `D:\kit`) {
		t.Error("SameFolder")
	}
}
