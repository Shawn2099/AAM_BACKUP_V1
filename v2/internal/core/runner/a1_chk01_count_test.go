package runner_test

// A1 (L20b day 1): a check found 2 differing files, but the AAM-CHK-01 mail said "an unknown number of files".
// notify built the mail variables from the row's target and year only and never read the count the run recorded
// in detail_json. These tests go through the real caller: the runner records the row and hands it to the real
// notify.Notifier, and the sent mail is read.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
)

func chk01Mail(t *testing.T, g *pipeRig) string {
	t.Helper()
	for _, m := range *g.mails {
		if strings.Contains(m.Text, faults.CodeCHK01) || strings.Contains(m.Subject, "Daily check found differences") {
			return m.Text
		}
	}
	t.Fatalf("no AAM-CHK-01 mail among %d sent", len(*g.mails))
	return ""
}

func wantCount(t *testing.T, body, count, source string) {
	t.Helper()
	if strings.Contains(body, "unknown number") {
		t.Fatalf("mail says unknown number:\n%s", body)
	}
	if !strings.Contains(body, " found "+count+" files that are different") {
		t.Fatalf("mail does not name %s files:\n%s", count, body)
	}
	if !strings.Contains(body, source) {
		t.Fatalf("mail does not name the source %q:\n%s", source, body)
	}
}

// The quick check after the copy (S7d) finds two copied files different: the mail names 2.
func TestA1_QuickCheckDifferencesCountReachesMail(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, n := range []string{"doc.txt", "b.txt"} {
		p := filepath.Join(g.src, "FY26-27", n)
		if err := os.WriteFile(p, []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("doc.txt"), lnCopied("b.txt"), lnStats(2, 0, 0)}})
	g.tool.on("check", pStep{exit: 1, diff: "* doc.txt\n* b.txt\n"})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "CHECK_FAILED", "differences", faults.CodeCHK01)
	wantCount(t, chk01Mail(t, g), "2", g.cfg.Source.Path)
}

// The full check of the year on a check night finds differences the repair may not fix (clock not confirmed):
// the mail names the remaining count.
func TestA1_FullCheckDifferencesCountReachesMail(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, checkNight: true})
	g.tool.on("full_check", pStep{exit: 1, diff: "* bad.txt\n+ new.txt\n+ other.txt\n= doc.txt\n"})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "CHECK_FAILED", "differences", faults.CodeCHK01)
	wantCount(t, chk01Mail(t, g), "3", g.cfg.Source.Path)
}

// An empty year folder against a destination with files is BLOCKED by G1 (AAM-SRC-03): the mail names the
// number of files the destination holds, from the G1 verdict the run recorded.
func TestA1_G1BlockCountReachesMail(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	if err := os.Remove(filepath.Join(g.src, "FY26-27", "doc.txt")); err != nil {
		t.Fatal(err)
	}
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "BLOCKED", "g1", faults.CodeSRC03)
	var body string
	for _, m := range *g.mails {
		if strings.Contains(m.Subject, "The source folder is empty") {
			body = m.Text
		}
	}
	if body == "" || strings.Contains(body, "unknown number") || !strings.Contains(body, "Your files of FY26-27 are still in the cloud backup") {
		t.Fatalf("mails %d, body:\n%s", len(*g.mails), body)
	}
	if !strings.Contains(body, g.cfg.Source.Path) {
		t.Fatalf("mail does not name the source %q:\n%s", g.cfg.Source.Path, body)
	}
}
