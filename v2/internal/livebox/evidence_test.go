//go:build livebox

package livebox

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// evtLines returns the lines of a file, split on newline, without the empty tail after the last newline.
func evtLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	s := string(data)
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// evtKeys returns the sorted top-level keys of one JSON object line.
func evtKeys(t *testing.T, line string) []string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("line does not decode as an object: %v\n%s", err, line)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// LB-EVD-01: the JSONL schema of each evidence file, the day and check fields, omitempty, and the status path.
func TestLBEVD01_JSONLSchema(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lane", "evidence")
	ev, err := OpenEvidence(dir, false)
	if err != nil {
		t.Fatalf("OpenEvidence: %v", err)
	}
	if ev.Dir() != dir {
		t.Errorf("Dir() = %q, want %q", ev.Dir(), dir)
	}

	if err := ev.AppendDay(DayRecord{Day: "2026-12-25", RealSeconds: 1.5, Events: 3, Fails: 0, Checks: 2}); err != nil {
		t.Fatalf("AppendDay: %v", err)
	}
	// Day is left empty on purpose: AppendChecks must fill it from the day argument.
	checks := []Check{
		{ID: "GO-ROWS-01", Verdict: Pass, Expected: 3, Observed: 3},
		{ID: "GO-MAIL-01", Verdict: Fail, Expected: "1", Observed: "0", Evidence: []string{"status/x.html"}},
	}
	if err := ev.AppendChecks("2026-12-25", checks); err != nil {
		t.Fatalf("AppendChecks: %v", err)
	}
	type mailRow struct {
		Kind string `json:"kind"`
		Code string `json:"code"`
	}
	type spyRow struct {
		Call string `json:"call"`
	}
	if err := ev.AppendMails(mailRow{Kind: "REPORT", Code: "weekly"}); err != nil {
		t.Fatalf("AppendMails: %v", err)
	}
	if err := ev.AppendSpies(spyRow{Call: "RunTool"}, spyRow{Call: "Dial"}); err != nil {
		t.Fatalf("AppendSpies: %v", err)
	}

	days := evtLines(t, filepath.Join(dir, EvDays))
	if len(days) != 1 {
		t.Fatalf("days.jsonl has %d lines, want 1", len(days))
	}
	wantDayKeys := []string{"checks", "day", "events", "fails", "real_seconds"}
	if got := evtKeys(t, days[0]); !reflect.DeepEqual(got, wantDayKeys) {
		t.Errorf("days.jsonl keys = %v, want %v", got, wantDayKeys)
	}
	var dr DayRecord
	if err := json.Unmarshal([]byte(days[0]), &dr); err != nil || dr != (DayRecord{Day: "2026-12-25", RealSeconds: 1.5, Events: 3, Checks: 2}) {
		t.Errorf("day record round trip = %+v, %v", dr, err)
	}

	cl := evtLines(t, filepath.Join(dir, EvChecks))
	if len(cl) != 2 {
		t.Fatalf("checks.jsonl has %d lines, want 2", len(cl))
	}
	wantPassKeys := []string{"check_id", "day", "expected", "observed", "verdict"}
	if got := evtKeys(t, cl[0]); !reflect.DeepEqual(got, wantPassKeys) {
		t.Errorf("PASS check keys = %v, want %v (evidence is omitempty)", got, wantPassKeys)
	}
	wantFailKeys := []string{"check_id", "day", "evidence", "expected", "observed", "verdict"}
	if got := evtKeys(t, cl[1]); !reflect.DeepEqual(got, wantFailKeys) {
		t.Errorf("FAIL check keys = %v, want %v", got, wantFailKeys)
	}
	if !strings.Contains(cl[0], `"day":"2026-12-25"`) {
		t.Errorf("empty Day was not filled from the day argument: %s", cl[0])
	}

	ml := evtLines(t, filepath.Join(dir, EvMails))
	if len(ml) != 1 || !strings.Contains(ml[0], `"kind":"REPORT"`) {
		t.Errorf("mails.jsonl = %q, want one REPORT row", ml)
	}
	sl := evtLines(t, filepath.Join(dir, EvSpies))
	if len(sl) != 2 {
		t.Errorf("spies.jsonl has %d lines, want 2", len(sl))
	}

	got, bad, err := ReadChecks(dir)
	if err != nil || bad != 0 || len(got) != 2 {
		t.Fatalf("ReadChecks = %d checks, %d bad, %v; want 2, 0, nil", len(got), bad, err)
	}
	if got[1].ID != "GO-MAIL-01" || got[1].Verdict != Fail || !reflect.DeepEqual(got[1].Evidence, []string{"status/x.html"}) {
		t.Errorf("ReadChecks row 2 = %+v", got[1])
	}

	rel, err := ev.WriteStatus("2026-12-25", "dash_viewer", []byte("<html>ok</html>"))
	if err != nil {
		t.Fatalf("WriteStatus: %v", err)
	}
	if rel != "status/2026-12-25_dash_viewer.html" {
		t.Errorf("WriteStatus rel = %q, want status/2026-12-25_dash_viewer.html", rel)
	}
	body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil || string(body) != "<html>ok</html>" {
		t.Errorf("status snapshot = %q, %v", body, err)
	}
}

// LB-EVD-02: append-only files, nothing written by a refused call, a status snapshot never replaced, and
// OpenEvidence refusing a non-empty lane unless resume is asked for.
func TestLBEVD02_AppendOnlyAndRefusals(t *testing.T) {
	dir := t.TempDir()
	ev, err := OpenEvidence(dir, false)
	if err != nil {
		t.Fatalf("OpenEvidence on empty dir: %v", err)
	}
	if err := ev.AppendDay(DayRecord{Day: "2026-12-25", Checks: 1}); err != nil {
		t.Fatalf("AppendDay: %v", err)
	}
	before, err := os.ReadFile(filepath.Join(dir, EvDays))
	if err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendDay(DayRecord{Day: "2026-12-26", Checks: 1}); err != nil {
		t.Fatalf("second AppendDay: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, EvDays))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(after, before) || len(after) <= len(before) {
		t.Errorf("days.jsonl is not append-only: earlier bytes changed or nothing was added")
	}

	// Refused writes leave the file exactly as it was.
	checksPath := filepath.Join(dir, EvChecks)
	refused := []struct {
		name string
		day  string
		cs   []Check
	}{
		{"empty check_id", "2026-12-25", []Check{{ID: "", Verdict: Pass}}},
		{"unknown verdict", "2026-12-25", []Check{{ID: "X", Verdict: "MAYBE"}}},
		{"day mismatch", "2026-12-25", []Check{{ID: "X", Verdict: Pass, Day: "2026-12-26"}}},
		{"bad day format", "2026/12/25", []Check{{ID: "X", Verdict: Pass}}},
		{"valid then invalid in one batch", "2026-12-25", []Check{{ID: "OK", Verdict: Pass}, {ID: "", Verdict: Pass}}},
	}
	for _, tc := range refused {
		if err := ev.AppendChecks(tc.day, tc.cs); err == nil {
			t.Errorf("%s: AppendChecks accepted it", tc.name)
		}
	}
	if _, err := os.Stat(checksPath); err == nil {
		t.Errorf("a refused AppendChecks batch left checks.jsonl behind (partial write)")
	}
	if err := ev.AppendDay(DayRecord{Day: "2026/12/27"}); err == nil {
		t.Errorf("AppendDay accepted a non-YYYY-MM-DD day")
	}
	if err := ev.AppendDay(DayRecord{Day: "2026-12-27", Fails: -1}); err == nil {
		t.Errorf("AppendDay accepted a negative fail count")
	}
	if n := len(evtLines(t, filepath.Join(dir, EvDays))); n != 2 {
		t.Errorf("days.jsonl has %d rows after refused appends, want 2", n)
	}

	// Status snapshots are never replaced, and the name is restricted.
	if _, err := ev.WriteStatus("2026-12-25", "dash", []byte("first")); err != nil {
		t.Fatalf("WriteStatus: %v", err)
	}
	if _, err := ev.WriteStatus("2026-12-25", "dash", []byte("second")); err == nil {
		t.Errorf("WriteStatus replaced an existing snapshot")
	}
	kept, _ := os.ReadFile(filepath.Join(dir, EvStatus, "2026-12-25_dash.html"))
	if string(kept) != "first" {
		t.Errorf("snapshot content = %q after refused overwrite, want %q", kept, "first")
	}
	for _, bad := range []string{"a b", "../x", "", "dash.v2"} {
		if _, err := ev.WriteStatus("2026-12-25", bad, []byte("x")); err == nil {
			t.Errorf("WriteStatus accepted name %q", bad)
		}
	}

	// A fresh (non-resume) open refuses a lane that already holds evidence.
	if _, err := OpenEvidence(dir, false); err == nil {
		t.Errorf("OpenEvidence(non-resume) accepted a directory with evidence")
	}
	// Resume keeps what is there and appends after it.
	res, err := OpenEvidence(dir, true)
	if err != nil {
		t.Fatalf("OpenEvidence(resume): %v", err)
	}
	if err := res.AppendDay(DayRecord{Day: "2026-12-27"}); err != nil {
		t.Fatalf("AppendDay after resume: %v", err)
	}
	if n := len(evtLines(t, filepath.Join(dir, EvDays))); n != 3 {
		t.Errorf("days.jsonl has %d rows after resume, want 3", n)
	}

	// A directory with only a status snapshot also counts as holding evidence.
	snap := t.TempDir()
	if err := os.MkdirAll(filepath.Join(snap, EvStatus), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snap, EvStatus, "2026-12-25_x.html"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenEvidence(snap, false); err == nil {
		t.Errorf("OpenEvidence(non-resume) accepted a directory with only status snapshots")
	}

	// A zero-byte owned file is not evidence; an empty directory is fine; an empty dir name is refused.
	zero := t.TempDir()
	if err := os.WriteFile(filepath.Join(zero, EvDays), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenEvidence(zero, false); err != nil {
		t.Errorf("OpenEvidence(non-resume) refused a zero-byte days.jsonl: %v", err)
	}
	if _, err := OpenEvidence("", false); err == nil {
		t.Errorf("OpenEvidence accepted an empty directory name")
	}
}

// LB-EVD-03: resume reads the last complete day, skips a torn final line, appends after it, and reads and
// writes state.json without guessing.
func TestLBEVD03_ResumeSkipsTornLine(t *testing.T) {
	dir := t.TempDir()
	ev, err := OpenEvidence(dir, false)
	if err != nil {
		t.Fatalf("OpenEvidence: %v", err)
	}
	for _, d := range []string{"2026-12-25", "2026-12-26", "2026-12-27"} {
		if err := ev.AppendDay(DayRecord{Day: d, Checks: 1}); err != nil {
			t.Fatalf("AppendDay %s: %v", d, err)
		}
	}

	// Simulate a crash mid-write of the next day: a partial JSON object and no newline.
	f, err := os.OpenFile(filepath.Join(dir, EvDays), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"day":"2026-12-28","real_sec`); err != nil {
		t.Fatal(err)
	}
	f.Close()

	res, err := OpenEvidence(dir, true)
	if err != nil {
		t.Fatalf("OpenEvidence(resume): %v", err)
	}
	last, ok, err := res.LastCompleteDay()
	if err != nil || !ok || last != "2026-12-27" {
		t.Fatalf("LastCompleteDay with torn tail = %q, %v, %v; want 2026-12-27, true, nil", last, ok, err)
	}

	// Resuming at the day after the last complete one appends a whole record after the torn text.
	if err := res.AppendDay(DayRecord{Day: "2026-12-28", Checks: 1}); err != nil {
		t.Fatalf("AppendDay after torn tail: %v", err)
	}
	last, ok, err = res.LastCompleteDay()
	if err != nil || !ok || last != "2026-12-28" {
		t.Errorf("LastCompleteDay after resume = %q, %v, %v; want 2026-12-28, true, nil", last, ok, err)
	}
	lines := evtLines(t, filepath.Join(dir, EvDays))
	if len(lines) != 5 {
		t.Fatalf("days.jsonl has %d lines, want 5 (3 complete, 1 torn, 1 new)", len(lines))
	}
	if lines[3] != `{"day":"2026-12-28","real_sec` {
		t.Errorf("torn text was not kept as its own line: %q", lines[3])
	}

	// No record in the file is lost or merged: exactly the four complete days decode.
	valid, bad, err := evReadJSONL(filepath.Join(dir, EvDays))
	if err != nil || len(valid) != 4 || bad != 1 {
		t.Errorf("evReadJSONL = %d valid, %d bad, %v; want 4, 1, nil", len(valid), bad, err)
	}

	// An empty days file has no last complete day.
	empty := t.TempDir()
	eo, err := OpenEvidence(empty, false)
	if err != nil {
		t.Fatal(err)
	}
	if d, ok, err := eo.LastCompleteDay(); err != nil || ok || d != "" {
		t.Errorf("LastCompleteDay on no rows = %q, %v, %v; want \"\", false, nil", d, ok, err)
	}

	// state.json: missing is not an error, a round trip works, a corrupt file is an error, WriteState replaces.
	type st struct {
		Day   string `json:"day"`
		Count int    `json:"count"`
	}
	var got st
	if found, err := eo.ReadState(&got); err != nil || found {
		t.Errorf("ReadState on missing file = %v, %v; want false, nil", found, err)
	}
	if err := eo.WriteState(st{Day: "2026-12-25", Count: 1}); err != nil {
		t.Fatalf("WriteState: %v", err)
	}
	if err := eo.WriteState(st{Day: "2026-12-26", Count: 2}); err != nil {
		t.Fatalf("second WriteState: %v", err)
	}
	if found, err := eo.ReadState(&got); err != nil || !found || got != (st{Day: "2026-12-26", Count: 2}) {
		t.Errorf("ReadState = %+v, found %v, err %v; want the second write", got, found, err)
	}
	if err := os.WriteFile(filepath.Join(empty, EvState), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := eo.ReadState(&got); err == nil {
		t.Errorf("ReadState accepted a state.json that does not decode")
	}
}
