//go:build livebox

package livebox

import (
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// Tests of oracles_whole.go (the whole-drive lane).

var wlDay = time.Date(2026, 12, 28, 2, 1, 0, 0, time.FixedZone("IST", 5*3600+1800))

func wlRow(id int64, target, year, status string, fault, reason *string) store.Run {
	return store.Run{ID: id, Job: "backup", Target: target, FY: year, Status: status, FaultCode: fault, StatusReason: reason,
		ScheduledFor: wlDay, DetailJSON: "{}"}
}

func TestWLNoYearRows(t *testing.T) {
	ok := wlRow(1, "cloud", "", "SUCCESS", nil, nil)
	left := wlRow(2, "cloud", "FY26-27", "FAILED", w2Str(faults.CodeSYS13), w2Str("fault"))
	left.DetailJSON = `{"layout_mismatch":"left over from the other source layout"}`
	cases := []struct {
		name     string
		runs     []store.Run
		planted  bool
		want     string
		evidence string
	}{
		{"no year row", []store.Run{ok}, false, Pass, ""},
		{"planted leftover ends as it should", []store.Run{ok, left}, true, Pass, ""},
		{"planted leftover is missing", []store.Run{ok}, true, Fail, "missing"},
		{"a year row nobody planted", []store.Run{ok, left}, false, Fail, "no one planted"},
		{"the leftover ran (SUCCESS)", []store.Run{ok, func() store.Run { r := left; r.Status = "SUCCESS"; return r }()}, true, Fail, "want FAILED"},
		{"the leftover started: an rclone call may have been made", []store.Run{ok, func() store.Run {
			r := left
			now := wlDay
			r.StartedAt = &now
			return r
		}()}, true, Fail, "was started"},
	}
	for _, c := range cases {
		got := CheckWholeNoYearRows("2026-12-28", c.runs, c.planted)
		if got.Verdict != c.want || (c.evidence != "" && !strings.Contains(strings.Join(got.Evidence, "\n"), c.evidence)) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestWLLayoutBlocked(t *testing.T) {
	b := func(id int64, tgt string) store.Run {
		return wlRow(id, tgt, "", "BLOCKED", w2Str(faults.CodeDST15), nil)
	}
	if c := CheckLayoutBlocked("2026-12-28", []store.Run{b(1, "cloud"), b(2, "nas")}, []string{"cloud", "nas"}); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	moved := b(2, "nas")
	n := int64(3)
	moved.FilesTransferred = &n
	cases := map[string][]store.Run{
		"a target has no row":      {b(1, "cloud")},
		"success instead of block": {b(1, "cloud"), wlRow(2, "nas", "", "SUCCESS", nil, nil)},
		"another fault":            {b(1, "cloud"), wlRow(2, "nas", "", "BLOCKED", w2Str(faults.CodeDST08), nil)},
		"files moved":              {b(1, "cloud"), moved},
	}
	for name, runs := range cases {
		if c := CheckLayoutBlocked("2026-12-28", runs, []string{"cloud", "nas"}); c.Verdict != Fail {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestWLLayoutMails(t *testing.T) {
	d3 := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	d4 := d3.AddDate(0, 0, 1)
	act := func(at time.Time) SentMail { return SentMail{Kind: "ACTION", Code: faults.CodeDST15, At: at} }
	good := []SentMail{act(d3.Add(2 * time.Hour)), act(d3.Add(21 * time.Hour))}
	if c := CheckLayoutMails(d3, d4, good, 2); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	// the review fix: a later blocked night must not send a RESOLVED mail, nor a second ACTION
	withResolved := append(append([]SentMail{}, good...), SentMail{Kind: "RESOLVED", Code: faults.CodeDST15, At: d4.Add(2 * time.Hour), Subject: "[AAM Backup RESOLVED] x"})
	if c := CheckLayoutMails(d3, d4, withResolved, 2); c.Verdict != Fail || !strings.Contains(strings.Join(c.Evidence, ""), "RESOLVED") {
		t.Fatalf("%+v", c)
	}
	twice := append(append([]SentMail{}, good...), act(d4.Add(2*time.Hour)))
	if c := CheckLayoutMails(d3, d4, twice, 2); c.Verdict != Fail {
		t.Fatalf("a repeat ACTION must fail: %+v", c)
	}
	// a RESOLVED mail after the blocked nights (the owner put the layout back) is not judged here
	after := append(append([]SentMail{}, good...), SentMail{Kind: "RESOLVED", Code: faults.CodeDST15, At: d4.AddDate(0, 0, 1).Add(time.Hour)})
	if c := CheckLayoutMails(d3, d4, after, 2); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
}

func TestWLSkipMails(t *testing.T) {
	day := "2026-12-26"
	at := time.Date(2026, 12, 26, 2, 30, 0, 0, time.FixedZone("IST", 5*3600+1800))
	mails := []SentMail{
		{Kind: "ACTION", Code: faults.CodeLCK01, Subject: "lck", At: at},
		{Kind: "WARNING", Code: faults.CodeNAM01, Subject: "nam", At: at},
	}
	bodies := map[string]string{"lck": "These files in the source folder were open.", "nam": "Names in the source folder"}
	if c := CheckWholeSkipMails(day, []string{faults.CodeLCK01, faults.CodeNAM01}, mails, bodies); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	if c := CheckWholeSkipMails(day, []string{faults.CodeLCK01, faults.CodeNAM01}, mails[:1], bodies); c.Verdict != Fail {
		t.Fatalf("a missing NAM-01 mail must fail: %+v", c)
	}
	if c := CheckWholeSkipMails(day, []string{faults.CodeLCK01, faults.CodeNAM01}, mails, map[string]string{"lck": "in FY26-27", "nam": "x"}); c.Verdict != Fail {
		t.Fatalf("a mail that does not say the source folder must fail: %+v", c)
	}
}
