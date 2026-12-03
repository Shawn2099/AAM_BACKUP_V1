//go:build livebox

package livebox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// Exit codes of the report. ExitFail is returned for any FAIL, any unrecognised or unreadable row, and an
// evidence directory with no checks at all. NOT_RUN and FINDING/KNOWN do not fail the run (as in make_report.py).
const (
	ExitPass = 0
	ExitFail = 3
)

// ReportFile is the name of the report written into the evidence directory by default.
const ReportFile = "REPORT.md"

// Totals are the counts behind the report.
type Totals struct {
	Verdicts   map[string]int            // PASS, FAIL, FINDING, KNOWN, NOT_RUN
	ByCheck    map[string]map[string]int // check_id -> verdict -> count
	Unknown    int                       // checks whose verdict is not one of the five (counted as failing)
	Unreadable int                       // lines of checks.jsonl, days.jsonl, mails.jsonl, spies.jsonl that did not decode
	Checks     int                       // all valid checks
	Days       int                       // rows in days.jsonl
	DayFails   int                       // sum of Fails over days.jsonl
	Mails      int                       // rows in mails.jsonl
	Spies      int                       // rows in spies.jsonl
}

// rpOrderedVerdicts is the order of the verdict rows in the report.
var rpOrderedVerdicts = []string{Pass, Fail, Finding, Known, NotRun}

// ExitCode maps the totals to the exit code of the report.
func ExitCode(t Totals) int {
	if t.Checks == 0 || t.Verdicts[Fail] > 0 || t.Unknown > 0 || t.Unreadable > 0 {
		return ExitFail
	}
	return ExitPass
}

// RenderReport reads the evidence directory and returns the markdown report and its totals. It writes nothing.
// The output is deterministic: no timestamps, rows in file order, files sorted by name.
func RenderReport(evidenceDir string) (string, Totals, error) {
	t := Totals{Verdicts: map[string]int{}, ByCheck: map[string]map[string]int{}}
	for _, v := range rpOrderedVerdicts {
		t.Verdicts[v] = 0
	}

	checks, badChecks, err := ReadChecks(evidenceDir)
	if err != nil {
		return "", t, err
	}
	t.Unreadable += badChecks
	for _, c := range checks {
		t.Checks++
		if !evValidVerdict(c.Verdict) {
			t.Unknown++
			continue
		}
		t.Verdicts[c.Verdict]++
		if t.ByCheck[c.ID] == nil {
			t.ByCheck[c.ID] = map[string]int{}
		}
		t.ByCheck[c.ID][c.Verdict]++
	}

	days, badDays, err := rpCountDays(evidenceDir, &t)
	if err != nil {
		return "", t, err
	}
	t.Unreadable += badDays
	mails, badMails, err := evReadJSONL(filepath.Join(evidenceDir, EvMails))
	if err != nil {
		return "", t, err
	}
	t.Mails = len(mails)
	t.Unreadable += badMails
	spies, badSpies, err := evReadJSONL(filepath.Join(evidenceDir, EvSpies))
	if err != nil {
		return "", t, err
	}
	t.Spies = len(spies)
	t.Unreadable += badSpies

	var b strings.Builder
	rpLine(&b, "# Live-box test report")
	rpLine(&b, "")
	rpLine(&b, "## How to read this report")
	rpLine(&b, "")
	rpLine(&b, "Each check is one oracle result from checks.jsonl. PASS: the system did what was expected. "+
		"FAIL: it did something different and needs a look. FINDING: a known or newly found problem. "+
		"KNOWN: a problem already written down. NOT_RUN: the check could not run. Days are simulated days.")
	rpLine(&b, "")
	rpLine(&b, "## Headline")
	rpLine(&b, "")
	rpLine(&b, "| Verdict | Count |")
	rpLine(&b, "| --- | --- |")
	for _, v := range rpOrderedVerdicts {
		rpLine(&b, fmt.Sprintf("| %s | %d |", v, t.Verdicts[v]))
	}
	rpLine(&b, fmt.Sprintf("| unrecognised verdict (counted as failing) | %d |", t.Unknown))
	rpLine(&b, fmt.Sprintf("| unreadable evidence lines (counted as failing) | %d |", t.Unreadable))
	rpLine(&b, "")
	rpLine(&b, fmt.Sprintf("Exit code: %d (%s).", ExitCode(t), rpExitMeaning(ExitCode(t))))
	rpLine(&b, "")

	rpLine(&b, "## Check results")
	rpLine(&b, "")
	if len(t.ByCheck) == 0 {
		rpLine(&b, "No checks recorded.")
	} else {
		rpLine(&b, "| Check | PASS | FAIL | FINDING | KNOWN | NOT_RUN |")
		rpLine(&b, "| --- | --- | --- | --- | --- | --- |")
		ids := make([]string, 0, len(t.ByCheck))
		for id := range t.ByCheck {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			m := t.ByCheck[id]
			rpLine(&b, fmt.Sprintf("| %s | %d | %d | %d | %d | %d |", rpCell(id),
				m[Pass], m[Fail], m[Finding], m[Known], m[NotRun]))
		}
	}
	rpLine(&b, "")

	rpLine(&b, "## FAIL, FINDING and KNOWN details")
	rpLine(&b, "")
	detail := 0
	for _, c := range checks {
		if c.Verdict != Fail && c.Verdict != Finding && c.Verdict != Known {
			continue
		}
		detail++
		rpLine(&b, fmt.Sprintf("### %s %s (%s)", rpCell(c.Day), rpCell(c.ID), c.Verdict))
		rpLine(&b, "")
		rpLine(&b, "expected: "+rpCell(c.Expected))
		rpLine(&b, "observed: "+rpCell(c.Observed))
		if len(c.Evidence) > 0 {
			rpLine(&b, "evidence: "+rpCell(strings.Join(c.Evidence, ", ")))
		}
		rpLine(&b, "")
	}
	if detail == 0 {
		rpLine(&b, "Nothing to report: no failures, findings or known problems.")
		rpLine(&b, "")
	}

	rpLine(&b, "## Days, mails and spies")
	rpLine(&b, "")
	rpLine(&b, fmt.Sprintf("- simulated days recorded: %d", days))
	rpLine(&b, fmt.Sprintf("- failed checks summed over days: %d", t.DayFails))
	rpLine(&b, fmt.Sprintf("- mails recorded: %d", t.Mails))
	rpLine(&b, fmt.Sprintf("- spy calls recorded: %d", t.Spies))
	rpLine(&b, "")

	rpLine(&b, "## Evidence files")
	rpLine(&b, "")
	files, err := rpListFiles(evidenceDir)
	if err != nil {
		return "", t, err
	}
	for _, f := range files {
		rpLine(&b, fmt.Sprintf("- %s: %d bytes", rpCell(f.rel), f.size))
	}
	rpLine(&b, "")

	return b.String(), t, nil
}

// WriteReport renders the report of evidenceDir and writes it to outPath (REPORT.md in evidenceDir when
// outPath is empty). It returns the exit code: ExitPass or ExitFail. On an error the caller must treat the run
// as failed, so the error result carries ExitFail as well.
func WriteReport(evidenceDir, outPath string) (int, error) {
	md, t, err := RenderReport(evidenceDir)
	if err != nil {
		return ExitFail, err
	}
	if outPath == "" {
		outPath = filepath.Join(evidenceDir, ReportFile)
	}
	if err := evWriteFileAtomic(outPath, []byte(md)); err != nil {
		return ExitFail, fmt.Errorf("report: write %s: %w", outPath, err)
	}
	return ExitCode(t), nil
}

// rpCountDays counts the rows of days.jsonl and sums their fails into t.
func rpCountDays(dir string, t *Totals) (days int, bad int, err error) {
	valid, bad, err := evReadJSONL(filepath.Join(dir, EvDays))
	if err != nil {
		return 0, 0, err
	}
	for _, line := range valid {
		var rec DayRecord
		if json.Unmarshal(line, &rec) != nil || evCheckDay(rec.Day) != nil {
			bad++
			continue
		}
		days++
		t.Days++
		t.DayFails += rec.Fails
	}
	return days, bad, nil
}

type rpFile struct {
	rel  string
	size int64
}

// rpListFiles lists the regular files under dir (recursively), sorted by slash-separated path. REPORT.md itself
// and atomic-write temporaries are left out.
func rpListFiles(dir string) ([]rpFile, error) {
	var out []rpFile
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ReportFile || strings.HasSuffix(rel, ".tmp") {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, rpFile{rel: rel, size: fi.Size()})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("report: evidence directory %s does not exist", dir)
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

func rpExitMeaning(code int) string {
	if code == ExitPass {
		return "no failing check"
	}
	return "failing check, unreadable evidence, or no checks recorded"
}

// rpCell makes a value safe for one markdown table cell or one line.
func rpCell(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		s = ""
	case string:
		s = x
	default:
		data, err := json.Marshal(x)
		if err != nil {
			s = fmt.Sprint(x)
		} else {
			s = string(data)
		}
	}
	s = strings.ReplaceAll(s, "|", "/")
	return strings.Join(strings.Fields(s), " ")
}

func rpLine(b *strings.Builder, s string) {
	b.WriteString(s)
	b.WriteString("\n")
}
