package report

import (
	"bytes"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// RPT-024: RenderPDF produces a valid PDF starting with %PDF- and containing at least 2 page objects.
func TestRPT024_RenderPDF(t *testing.T) {
	ist := buildinfo.IST()
	lastGood := time.Date(2026, 11, 29, 2, 15, 0, 0, ist)
	lastAudit := time.Date(2026, 11, 29, 8, 5, 0, 0, ist)
	sz := int64(512 * 1024 * 1024)

	m := Model{
		Kind:        KindWeekly,
		Period:      Period{Kind: KindWeekly, Start: time.Date(2026, 11, 24, 0, 0, 0, 0, ist), End: time.Date(2026, 12, 1, 0, 0, 0, 0, ist)},
		FirmName:    "Sharma & Co. — Chartered Accountants",
		GeneratedAt: time.Date(2026, 11, 30, 8, 0, 0, 0, ist),
		AppVersion:  "2.0.0-test",
		Badge:       BadgeProtected,
		Targets: []TargetSummary{
			{
				Target:      "cloud",
				Label:       "Cloud",
				NightsGood:  7,
				NightsTotal: 7,
				LastGoodAt:  &lastGood,
				Data:        []FYData{{FY: "2026-27", Files: 1420, Bytes: &sz}},
				LastChecks:  []CheckLine{{FY: "FY26-27", Label: "Correct", At: lastAudit, Result: "verified", RunID: 9}},
			},
		},
		Mail:         MailLine{Sent: 1, Failed: 0, Text: mailWorkingText},
		DashboardURL: "https://backup-pc:8443",
		Timeline: []TimelineDay{
			{Date: "2026-11-24", Cells: map[string]string{"cloud": "OK"}},
			{Date: "2026-11-25", Cells: map[string]string{"cloud": "OK"}},
		},
	}

	pdf, err := RenderPDF(m)
	if err != nil {
		t.Fatalf("RenderPDF: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("PDF does not start with %%PDF-: %q", pdf[:min(len(pdf), 16)])
	}
	if n := bytes.Count(pdf, []byte("/Type /Page\n")); n < 2 {
		// Also accept /Type /Page followed by space or /
		if n2 := bytes.Count(pdf, []byte("/Type /Page")); n2 < 2 {
			t.Fatalf("page object count = %d (%d), want >= 2", n, n2)
		}
	}
}
