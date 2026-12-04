package rclone

import (
	"strings"
	"testing"

	"aam/internal/core/status"
)

// U1: lines of the pinned rclone v1.76.0 for a source holding "café.txt" twice (NFC U+00E9 and NFD e + U+0301),
// recorded with a local sync (paths removed). rclone keeps one twin, logs only this NOTICE and exits 0.
const (
	u1DupLine    = `{"time":"2026-12-04T23:55:30.9284103+05:30","level":"notice","msg":"Duplicate object found in source - ignoring","object":"Clients/café.txt","objectType":"*local.Object","source":"march/march.go:350"}`
	u1CopiedLine = `{"time":"2026-12-04T23:55:30.9309336+05:30","level":"info","msg":"Copied (new)","size":4,"object":"Clients/café.txt","objectType":"*local.Object","source":"operations/copy.go:387"}`
	u1StatsLine  = `{"time":"2026-12-04T23:55:30.95+05:30","level":"info","msg":"stats","stats":{"bytes":4,"checks":0,"deletes":0,"errors":0,"fatalError":false,"renames":0,"transfers":1},"source":"accounting/stats.go:554"}`
	u1ErrorLine  = `{"time":"2026-12-04T23:55:30.93+05:30","level":"error","msg":"Failed to copy: something new","object":"b.txt","objectType":"*local.Object","source":"operations/copy.go:1"}`
)

func u1Evidence(t *testing.T, lines ...string) Evidence {
	t.Helper()
	ev, err := ParseRunEvidence(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestU1DuplicateNoticeIsAnErrorLine(t *testing.T) {
	ev := u1Evidence(t, u1DupLine, u1CopiedLine, u1StatsLine)
	if len(ev.SourceDuplicates) != 1 || ev.SourceDuplicates[0] != "Clients/café.txt" {
		t.Fatalf("SourceDuplicates = %q, want the named object", ev.SourceDuplicates)
	}
	if ev.ErrorLineCount() != 1 || len(ev.Errors) != 1 || !IsSourceDuplicateLine(LogLine{Msg: ev.Errors[0].Msg}) {
		t.Fatalf("the notice must be kept as an error line: %+v", ev.Errors)
	}
	// Not a source-read error: it makes the rerun ineligible (unknown line), never a skip candidate.
	c := ClassifyDetailed(ev)
	if len(c.Candidates) != 0 || len(c.Unknown) != 1 {
		t.Fatalf("classification = %+v", c)
	}
}

func TestU1ClassifyPassDuplicateNeverSuccess(t *testing.T) {
	cases := []struct {
		name   string
		lines  []string
		exit   int
		status status.Status
		row    string
	}{
		{"exit 0, only the notice", []string{u1DupLine, u1CopiedLine, u1StatsLine}, 0, status.Partial, "P-duplicates"},
		{"exit 0, notice and another error line", []string{u1DupLine, u1ErrorLine, u1StatsLine}, 0, status.Failed, "P-exit0"},
		{"exit 0, no notice (control)", []string{u1CopiedLine, u1StatsLine}, 0, status.Success, "P-success"},
	}
	for _, c := range cases {
		out := ClassifyPass(PassInput{First: AttemptResult{Exit: c.exit, Evidence: u1Evidence(t, c.lines...)}})
		if out.Status != c.status || out.Row != c.row {
			t.Errorf("%s: got %s row %s, want %s row %s", c.name, out.Status, out.Row, c.status, c.row)
		}
	}
	// The notice in the skip rerun: the rerun is not clean, the pass is not SKIPPED_FILES.
	second := AttemptResult{Exit: 0, Evidence: u1Evidence(t, u1DupLine, u1StatsLine)}
	out := ClassifyPass(PassInput{
		First:  AttemptResult{Exit: 1, Evidence: u1Evidence(t, u1StatsLine)},
		Rerun:  RerunDecision{Allowed: true, Exclude: []SkipCandidate{{Path: "x.txt", Kind: SkipFile}}},
		Second: &second,
	})
	if out.Status != status.Partial || out.Reason != "rerun_unproven" {
		t.Fatalf("rerun with the notice: %+v", out)
	}
}

func TestU1ScannerCountsDuplicateNotice(t *testing.T) {
	s := NewScanner(nil)
	for _, l := range []string{u1DupLine, u1DupLine, u1CopiedLine, u1StatsLine} {
		s.Feed(ParseLine([]byte(l)))
	}
	sum, _ := s.Finish()
	if sum.FinalErrorCount != 2 || sum.FinalNonLockedCount != 2 {
		t.Fatalf("error counts = %d/%d, want 2/2", sum.FinalErrorCount, sum.FinalNonLockedCount)
	}
	if len(sum.SourceDuplicates) != 1 || sum.SourceDuplicates[0] != "Clients/café.txt" {
		t.Fatalf("SourceDuplicates = %q", sum.SourceDuplicates)
	}
}

func TestU1QuoteNamesTellsTwinsApart(t *testing.T) {
	got := QuoteNames([]string{"caf\u00e9", "cafe\u0301"})
	if got[0] == got[1] || got[0] != "\"caf\\u00e9\"" || got[1] != "\"cafe\\u0301\"" {
		t.Fatalf("QuoteNames = %q", got)
	}
}
