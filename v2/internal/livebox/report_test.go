//go:build livebox

package livebox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rptEvidence writes a small evidence directory with one check of each verdict, two day rows, three mails and
// one spy row. It returns the directory.
func rptEvidence(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ev, err := OpenEvidence(dir, false)
	if err != nil {
		t.Fatalf("OpenEvidence: %v", err)
	}
	if err := ev.AppendDay(DayRecord{Day: "2026-12-25", Events: 2, Fails: 1, Checks: 3}); err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendChecks("2026-12-25", []Check{
		{ID: "GO-ROWS-01", Verdict: Pass, Expected: 3, Observed: 3},
		{ID: "GO-ROWS-01", Verdict: Pass, Expected: 3, Observed: 3},
		{ID: "GO-MAIL-01", Verdict: Fail, Expected: "1", Observed: "a|b"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendDay(DayRecord{Day: "2026-12-26", Events: 1, Fails: 2, Checks: 3}); err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendChecks("2026-12-26", []Check{
		{ID: "GO-FY-01", Verdict: Finding, Expected: "retired", Observed: "active", Evidence: []string{"settings"}},
		{ID: "GO-TREE-01", Verdict: Known},
		{ID: "GO-STAT-01", Verdict: NotRun},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendMails(map[string]string{"kind": "REPORT"}, map[string]string{"kind": "INFO"}, map[string]string{"kind": "ACTION"}); err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendSpies(map[string]string{"call": "Dial"}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// LB-RPT-01: markdown totals per verdict and per check_id, FAIL/FINDING/KNOWN listing, and the cell escaping.
func TestLBRPT01_TotalsAndListing(t *testing.T) {
	dir := rptEvidence(t)
	md, tot, err := RenderReport(dir)
	if err != nil {
		t.Fatalf("RenderReport: %v", err)
	}

	wantVerdicts := map[string]int{Pass: 2, Fail: 1, Finding: 1, Known: 1, NotRun: 1}
	for v, n := range wantVerdicts {
		if tot.Verdicts[v] != n {
			t.Errorf("Totals.Verdicts[%s] = %d, want %d", v, tot.Verdicts[v], n)
		}
	}
	if tot.Checks != 6 {
		t.Errorf("Totals.Checks = %d, want 6", tot.Checks)
	}
	if tot.ByCheck["GO-ROWS-01"][Pass] != 2 || tot.ByCheck["GO-MAIL-01"][Fail] != 1 {
		t.Errorf("Totals.ByCheck = %v", tot.ByCheck)
	}
	if tot.Days != 2 || tot.DayFails != 3 {
		t.Errorf("Days = %d, DayFails = %d; want 2, 3", tot.Days, tot.DayFails)
	}
	if tot.Mails != 3 || tot.Spies != 1 {
		t.Errorf("Mails = %d, Spies = %d; want 3, 1", tot.Mails, tot.Spies)
	}
	if tot.Unreadable != 0 || tot.Unknown != 0 {
		t.Errorf("Unreadable = %d, Unknown = %d on a clean directory; want 0, 0", tot.Unreadable, tot.Unknown)
	}
	if ExitCode(tot) != ExitFail {
		t.Errorf("ExitCode with a FAIL = %d, want %d", ExitCode(tot), ExitFail)
	}

	for _, want := range []string{
		"| PASS | 2 |",
		"| FAIL | 1 |",
		"| FINDING | 1 |",
		"| KNOWN | 1 |",
		"| NOT_RUN | 1 |",
		"| GO-ROWS-01 | 2 | 0 | 0 | 0 | 0 |",
		"| GO-MAIL-01 | 0 | 1 | 0 | 0 | 0 |",
		"| GO-FY-01 | 0 | 0 | 1 | 0 | 0 |",
		"### 2026-12-25 GO-MAIL-01 (FAIL)",
		"### 2026-12-26 GO-FY-01 (FINDING)",
		"### 2026-12-26 GO-TREE-01 (KNOWN)",
		"evidence: settings",
		"observed: a/b",
		"- simulated days recorded: 2",
		"- failed checks summed over days: 3",
		"- mails recorded: 3",
		"- spy calls recorded: 1",
		"Exit code: 3 (failing check, unreadable evidence, or no checks recorded).",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report is missing %q", want)
		}
	}
	if strings.Contains(md, "Nothing to report") {
		t.Errorf("report says nothing to report although it has FAIL/FINDING/KNOWN rows")
	}
	if strings.Contains(md, "a|b") {
		t.Errorf("a pipe in an observed value broke the markdown table cell")
	}
	if strings.Contains(md, "GO-STAT-01 (NOT_RUN)") {
		t.Errorf("a NOT_RUN check is listed in the FAIL/FINDING/KNOWN details")
	}

	again, _, err := RenderReport(dir)
	if err != nil || again != md {
		t.Errorf("RenderReport is not deterministic (err %v)", err)
	}
}

// LB-RPT-02: exit-code mapping (0 / 3) for every kind of evidence, and WriteReport's file handling.
func TestLBRPT02_ExitCodesAndWriteReport(t *testing.T) {
	// writeRaw writes raw text to a file in dir, so the tests can plant unreadable lines.
	writeRaw := func(t *testing.T, dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  int
	}{
		{"all PASS", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n"+
				`{"check_id":"B","verdict":"PASS","day":"2026-12-25"}`+"\n")
		}, ExitPass},
		{"PASS with NOT_RUN, FINDING and KNOWN but no FAIL", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n"+
				`{"check_id":"B","verdict":"NOT_RUN","day":"2026-12-25"}`+"\n"+
				`{"check_id":"C","verdict":"FINDING","day":"2026-12-25"}`+"\n"+
				`{"check_id":"D","verdict":"KNOWN","day":"2026-12-25"}`+"\n")
		}, ExitPass},
		{"one FAIL", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n"+
				`{"check_id":"B","verdict":"FAIL","day":"2026-12-25"}`+"\n")
		}, ExitFail},
		{"no checks at all", func(t *testing.T, dir string) {}, ExitFail},
		{"garbage line in checks.jsonl", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n"+"not json\n")
		}, ExitFail},
		{"torn final line in checks.jsonl", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n"+`{"check_id":"B","ver`)
		}, ExitFail},
		{"unknown verdict line", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n"+
				`{"check_id":"X","verdict":"MAYBE","day":"2026-12-25"}`+"\n")
		}, ExitFail},
		{"check without check_id", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"","verdict":"PASS","day":"2026-12-25"}`+"\n")
		}, ExitFail},
		{"torn final line in days.jsonl", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n")
			writeRaw(t, dir, EvDays, `{"day":"2026-12-25","real_seconds":1,"events":0,"fails":0,"checks":1}`+"\n"+`{"day":"2026-12-2`)
		}, ExitFail},
		{"day row with a bad date", func(t *testing.T, dir string) {
			writeRaw(t, dir, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n")
			writeRaw(t, dir, EvDays, `{"day":"25/12/2026","real_seconds":1,"events":0,"fails":0,"checks":1}`+"\n")
		}, ExitFail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)
			md, tot, err := RenderReport(dir)
			if err != nil {
				t.Fatalf("RenderReport: %v", err)
			}
			if got := ExitCode(tot); got != tc.want {
				t.Errorf("ExitCode = %d, want %d (unreadable %d, checks %d)", got, tc.want, tot.Unreadable, tot.Checks)
			}
			if !strings.Contains(md, "Exit code: ") {
				t.Errorf("report has no exit code line")
			}
		})
	}

	// WriteReport: default path REPORT.md inside the evidence directory, the same text as RenderReport, and the
	// exit code. A later call replaces the file. REPORT.md is never listed as evidence.
	dir := rptEvidence(t)
	code, err := WriteReport(dir, "")
	if err != nil {
		t.Fatalf("WriteReport: %v", err)
	}
	if code != ExitFail {
		t.Errorf("WriteReport exit code = %d, want %d (the evidence has a FAIL)", code, ExitFail)
	}
	written, err := os.ReadFile(filepath.Join(dir, ReportFile))
	if err != nil {
		t.Fatalf("REPORT.md not written: %v", err)
	}
	md, _, _ := RenderReport(dir)
	if string(written) != md {
		t.Errorf("REPORT.md differs from RenderReport output")
	}
	if strings.Contains(md, "- REPORT.md:") {
		t.Errorf("REPORT.md is listed as an evidence file")
	}

	// A clean directory writes exit 0 to an explicit output path outside the evidence directory.
	clean := t.TempDir()
	writeRaw(t, clean, EvChecks, `{"check_id":"A","verdict":"PASS","day":"2026-12-25"}`+"\n")
	out := filepath.Join(t.TempDir(), "out.md")
	code, err = WriteReport(clean, out)
	if err != nil || code != ExitPass {
		t.Errorf("WriteReport(clean) = %d, %v; want 0, nil", code, err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("explicit output path not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(clean, ReportFile)); err == nil {
		t.Errorf("WriteReport with an explicit path also wrote REPORT.md in the evidence directory")
	}

	// A missing evidence directory is an error and the exit code is a failure.
	code, err = WriteReport(filepath.Join(t.TempDir(), "missing"), "")
	if err == nil || code != ExitFail {
		t.Errorf("WriteReport(missing dir) = %d, %v; want %d and an error", code, err, ExitFail)
	}
}

// LB-RPT-02 (unknown verdict row). The report's headline has an "unrecognised verdict (counted as failing)"
// row, and Totals.Unknown is documented as the count of checks whose verdict is not one of the five. A check
// line with verdict "MAYBE" is in fact dropped by ReadChecks and counted as unreadable, so Unknown stays 0 and
// the row always reads 0. The exit code is still 3, so this is a report-accuracy finding.
func TestLBRPT02_UnknownVerdictRowCounted(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, EvChecks),
		[]byte(`{"check_id":"X","verdict":"MAYBE","day":"2026-12-25"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	md, tot, err := RenderReport(dir)
	if err != nil {
		t.Fatalf("RenderReport: %v", err)
	}
	if ExitCode(tot) != ExitFail {
		t.Fatalf("ExitCode = %d, want %d for an unknown verdict", ExitCode(tot), ExitFail)
	}
	if tot.Unknown != 1 {
		t.Errorf("Totals.Unknown = %d, want 1 (documented: unrecognised verdicts are counted as failing)", tot.Unknown)
	}
	if !strings.Contains(md, "| unrecognised verdict (counted as failing) | 1 |") {
		t.Errorf("headline row for unrecognised verdicts does not show the unknown check")
	}
}
