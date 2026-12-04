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
		"[AAM REPORT] AAM Lab L20 - Weekly backup report 2026-W50":             "report:weekly",
		"[AAM REPORT] AAM Lab L20 - ATTENTION: Monthly backup report Dec 2026": "report:monthly",
		"[AAM ACTION] AAM Lab L20 - NAS not reachable":                         "AAM-NAS-01",
		"[AAM CRITICAL] AAM Lab L20 - NAS not reachable":                       "AAM-NAS-01",
		"[AAM RESOLVED] AAM Lab L20 - NAS not reachable":                       "RESOLVED:AAM-NAS-01",
		"[AAM ACTION] AAM Lab L20 - Something new":                             "title:Something new",
		"hello": "?hello",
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
	ok := []string{"FY26-27 ok ", "FY27-28 ok nothing_to_do"}
	bad := []string{"S5 fail AAM-NAS-01", "FY26-27 fail fault"}
	cases := []struct {
		exp  string
		st   []string
		want string
	}{
		{"", ok, "match"}, {"ok", nil, "diff: expected ok passes, none ran"}, {"ok", bad, "diff"},
		{"none", nil, "match"}, {"none", ok, "diff"}, {"fail", bad, "match"}, {"fail", ok, "diff"},
		{"AAM-NAS-01", bad, "match"}, {"any", bad, "not judged"},
	}
	for _, c := range cases {
		if got := CompareStatus(c.exp, c.st); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q %v: %q", c.exp, c.st, got)
		}
	}
}
