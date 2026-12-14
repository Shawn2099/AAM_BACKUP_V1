//go:build sim

package timeline

import (
	"strings"
	"testing"
	"time"
)

func TestMailLabel(t *testing.T) {
	titles := map[string]string{"NAS not reachable": "AAM-NAS-01"}
	cases := map[string]string{
		"[AAM Backup REPORT] AAM Lab L20 - Weekly backup report 2026-W50":             "report:weekly",
		"[AAM Backup REPORT] AAM Lab L20 - ATTENTION: Monthly backup report Dec 2026": "report:monthly",
		"[AAM Backup ACTION] AAM Lab L20 - NAS not reachable":                         "AAM-NAS-01",
		"[AAM Backup CRITICAL] AAM Lab L20 - NAS not reachable":                       "AAM-NAS-01",
		"[AAM Backup RESOLVED] AAM Lab L20 - NAS not reachable":                       "RESOLVED:AAM-NAS-01",
		"[AAM Backup RESOLVED] AAM Lab L20 - Fixed: NAS not reachable":                "RESOLVED:AAM-NAS-01",
		"[AAM Backup ACTION] AAM Lab L20 - Something new":                             "title:Something new",
		"hello": "?hello",
	}
	for s, want := range cases {
		if got := MailLabel(s, titles); got != want {
			t.Errorf("%q: got %q want %q", s, got, want)
		}
	}
}

// A fault with TitleDest (AAM-DEL-01) has the destination at the end of its subject title (P212); the title
// map built by aamsim lists those forms, and the label is the code.
func TestMailLabelTitleDest(t *testing.T) {
	base := "Many files were deleted from the backup"
	titles := map[string]string{
		base:                      "AAM-DEL-01",
		base + " (NAS)":           "AAM-DEL-01",
		base + " (cloud)":         "AAM-DEL-01",
		base + " (NAS and cloud)": "AAM-DEL-01",
	}
	cases := map[string]string{
		"[AAM Backup CRITICAL] x - " + base + " (NAS)":           "AAM-DEL-01",
		"[AAM Backup CRITICAL] x - " + base + " (cloud)":         "AAM-DEL-01",
		"[AAM Backup CRITICAL] x - " + base + " (NAS and cloud)": "AAM-DEL-01",
		"[AAM Backup RESOLVED] x - " + base + " (NAS)":           "RESOLVED:AAM-DEL-01",
	}
	for s, want := range cases {
		if got := MailLabel(s, titles); got != want {
			t.Errorf("%q: got %q want %q", s, got, want)
		}
	}
}

func TestExpectedAndCompareMails(t *testing.T) {
	mon := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) // a Monday and the 1st
	due := ReportsDue(mon)
	if strings.Join(due, ",") != "report:weekly,report:monthly" {
		t.Fatalf("due %v", due)
	}
	exp, judged := ExpectedMails(due, []string{"AAM-NAS-01", "-report:weekly"})
	if !judged || strings.Join(exp, ",") != "AAM-NAS-01,report:monthly" {
		t.Fatalf("expected %v %v", exp, judged)
	}
	if v := CompareMails(exp, []string{"report:monthly", "AAM-NAS-01"}); v != "match" {
		t.Fatal(v)
	}
	if v := CompareMails(exp, []string{"report:monthly", "AAM-NAS-01", "AAM-NAS-01"}); v != "diff: missing [] extra [AAM-NAS-01]" {
		t.Fatal(v)
	}
	if _, judged := ExpectedMails(nil, []string{"?"}); judged {
		t.Fatal("? must turn judging off")
	}
}

func TestCompareStatus(t *testing.T) {
	ok := []string{"FY26-27 ok ", "FY27-28 skip nothing_to_do"}
	bad := []string{"S5 fail AAM-NAS-01", "FY26-27 fail fault"}
	cases := []struct {
		exp  string
		st   []string
		want string
	}{
		{"", ok, "match"}, {"ok", nil, "diff: expected ok passes, none ran"}, {"ok", bad, "diff"},
		{"none", nil, "match"}, {"none", ok, "diff"}, {"fail", bad, "match"}, {"fail", ok, "diff"},
		{"AAM-NAS-01", bad, "match"}, {"ok", []string{"FY26-27 skip budget"}, "diff"}, {"any", bad, "not judged"},
	}
	for _, c := range cases {
		if got := CompareStatus(c.exp, c.st); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q %v: %q", c.exp, c.st, got)
		}
	}
}

func TestCompareMailsLate(t *testing.T) {
	v, carry := CompareMailsLate([]string{"AAM-NAS-01"}, []string{"AAM-SYS-03"}, nil, []string{"AAM-NAS-01"})
	if !strings.HasPrefix(v, "match") || len(carry) != 1 {
		t.Fatal(v, carry)
	}
	if v, carry := CompareMailsLate(nil, nil, carry, []string{"AAM-SYS-03"}); v != "match" || carry != nil {
		t.Fatal(v, carry)
	}
	if v, _ := CompareMailsLate(nil, nil, []string{"AAM-SYS-03"}, nil); !strings.HasPrefix(v, "diff: missing [AAM-SYS-03 (late") {
		t.Fatal(v)
	}
	if v, carry := CompareMailsLate(nil, []string{"X"}, nil, []string{"X", "Y"}); v != "diff: missing [] extra [Y]" || carry != nil {
		t.Fatal(v, carry)
	}
	p, l := SplitLate([]string{"A", "~B"})
	if len(p) != 1 || len(l) != 1 || l[0] != "B" {
		t.Fatal(p, l)
	}
}
