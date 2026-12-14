package report

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/store"
)

// Tests for RenderCSV (spec 16 s6.8). Rows: RPT-021..023 as assigned to M6-C13 (06_MILESTONES/M6.md).
// Spec 16 s13 numbers the CSV rows RPT-019 (golden) and RPT-020 (empty period) and uses RPT-021..023
// for HTML escaping and the Run mail tests. This file follows the chunk list and covers the s6.8 CSV
// rules under RPT-021..023; the golden (RPT-019) is not written here.
// RenderCSV is pure: every input is a plain value built here (no DB, no clock, no files).
// The COMPILE-ONLY STUB at the bottom of this file is deleted by the code writer (M6-C13-C), nothing else.

// csvTestHeader is the exact header line of spec 16 s6.8.
const csvTestHeader = "run_id,date,scheduled_for,job,target,fy,trigger,status,status_label,status_reason,fault_code,started_at,ended_at,duration_s,files_transferred,bytes_transferred,files_deleted,planned_deletes,errors,mode"

var csvTestCols = strings.Split(csvTestHeader, ",")

// csvTestBOM is the UTF-8 byte order mark that spec 16 s6.8 requires (for Excel).
var csvTestBOM = []byte{0xEF, 0xBB, 0xBF}

// csvTestModel is a weekly report model for the period of the report Monday 2026-11-23.
func csvTestModel() Model {
	return Model{Kind: KindWeekly, Period: Weekly(ist(2026, 11, 23, 8, 0))}
}

// csvTestRun is a plain backup or audit row with every nullable column NULL.
func csvTestRun(id int64, job string, sched time.Time) store.Run {
	return store.Run{
		ID: id, Job: job, Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
		Status: "SUCCESS", ScheduledFor: sched, DetailJSON: "{}",
	}
}

// csvTestRender calls RenderCSV and fails the test on an error.
func csvTestRender(t *testing.T, rows []store.Run) []byte {
	t.Helper()
	out, err := RenderCSV(csvTestModel(), rows)
	if err != nil {
		t.Fatalf("RenderCSV error: %v", err)
	}
	return out
}

// csvTestBody checks the BOM and returns the bytes after it.
func csvTestBody(t *testing.T, out []byte) string {
	t.Helper()
	if !bytes.HasPrefix(out, csvTestBOM) {
		t.Fatalf("output does not start with the UTF-8 BOM EF BB BF: %q", out)
	}
	return string(out[len(csvTestBOM):])
}

// csvTestRecords parses the CSV body (after the BOM) with encoding/csv. Field counts are checked by the caller.
func csvTestRecords(t *testing.T, out []byte) [][]string {
	t.Helper()
	body := csvTestBody(t, out)
	r := csv.NewReader(strings.NewReader(body))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatalf("output is not valid CSV: %v\n%q", err, body)
	}
	if len(recs) == 0 {
		t.Fatalf("output has no header record")
	}
	return recs[1:] // data records only; the header is asserted separately
}

// csvTestCell returns the value of one named column of a record.
func csvTestCell(t *testing.T, rec []string, col string) string {
	t.Helper()
	if len(rec) != len(csvTestCols) {
		t.Fatalf("record has %d fields, want %d: %q", len(rec), len(csvTestCols), rec)
	}
	for i, c := range csvTestCols {
		if c == col {
			return rec[i]
		}
	}
	t.Fatalf("no column %q in the header", col)
	return ""
}

// csvTestByID indexes the records of a CSV by their run_id column.
func csvTestByID(t *testing.T, out []byte) map[string][]string {
	t.Helper()
	byID := map[string][]string{}
	for _, rec := range csvTestRecords(t, out) {
		byID[csvTestCell(t, rec, "run_id")] = rec
	}
	return byID
}

func TestRPT021_BOMCRLFHeaderAndOneLinePerRow(t *testing.T) {
	rows := []store.Run{
		csvTestRun(1, "backup", ist(2026, 11, 18, 1, 0)),
		csvTestRun(2, "weekly_audit", ist(2026, 11, 19, 8, 0)),
	}
	out := csvTestRender(t, rows)
	body := csvTestBody(t, out)

	if !strings.HasSuffix(body, "\r\n") {
		t.Errorf("output must end with CRLF, got tail %q", body)
	}
	if lf, crlf := strings.Count(body, "\n"), strings.Count(body, "\r\n"); lf != crlf {
		t.Errorf("%d line feeds but %d CRLF pairs: every line must end in CRLF", lf, crlf)
	}
	lines := strings.Split(strings.TrimSuffix(body, "\r\n"), "\r\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want the header and 2 rows (3)", len(lines))
	}
	if lines[0] != csvTestHeader {
		t.Errorf("header line = %q\nwant              %q", lines[0], csvTestHeader)
	}

	recs := csvTestRecords(t, out)
	if len(recs) != 2 {
		t.Fatalf("got %d data records, want 2", len(recs))
	}
	for i, rec := range recs {
		if len(rec) != len(csvTestCols) {
			t.Errorf("record %d has %d fields, want %d", i, len(rec), len(csvTestCols))
		}
	}
	if got := csvTestCell(t, recs[0], "run_id"); got != "1" {
		t.Errorf("first data record run_id = %q, want 1", got)
	}
	if got := csvTestCell(t, recs[1], "run_id"); got != "2" {
		t.Errorf("second data record run_id = %q, want 2", got)
	}
}

func TestRPT021_EmptyPeriodIsHeaderOnly(t *testing.T) {
	out := csvTestRender(t, nil)
	want := append(append([]byte{}, csvTestBOM...), []byte(csvTestHeader+"\r\n")...)
	if !bytes.Equal(out, want) {
		t.Errorf("empty period output = %q\nwant                 %q", out, want)
	}
}

func TestRPT022_NullsTimestampsDateAndValues(t *testing.T) {
	// 2026-11-17 19:30 UTC is 2026-11-18 01:00 IST: the date column must be the IST date.
	sched := time.Date(2026, 11, 17, 19, 30, 0, 0, time.UTC)
	started := time.Date(2026, 11, 17, 19, 31, 5, 0, time.UTC)
	ended := started.Add(150 * time.Second)
	fault := "AAM-CLD-02"
	mode := "sync"
	files, bytesT, deleted, planned, errs := int64(12), int64(4096), int64(1), int64(2), int64(0)

	full := store.Run{
		ID: 42, Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
		Status: "SUCCESS", ScheduledFor: sched, StartedAt: &started, EndedAt: &ended,
		FaultCode: &fault, Mode: &mode, FilesTransferred: &files, BytesTransferred: &bytesT,
		FilesDeleted: &deleted, PlannedDeletes: &planned, Errors: &errs, DetailJSON: "{}",
	}
	nulls := csvTestRun(43, "weekly_audit", ist(2026, 11, 19, 8, 0))

	byID := csvTestByID(t, csvTestRender(t, []store.Run{full, nulls}))

	wantFull := map[string]string{
		"run_id":            "42",
		"date":              "2026-11-18",
		"scheduled_for":     "2026-11-18T01:00:00+05:30",
		"job":               "backup",
		"target":            "cloud",
		"fy":                "FY26-27",
		"trigger":           "scheduled",
		"status":            "SUCCESS",
		"status_label":      status.Label(status.Success, "", 0),
		"status_reason":     "",
		"fault_code":        "AAM-CLD-02",
		"started_at":        "2026-11-18T01:01:05+05:30",
		"ended_at":          "2026-11-18T01:03:35+05:30",
		"duration_s":        "150",
		"files_transferred": "12",
		"bytes_transferred": "4096",
		"files_deleted":     "1",
		"planned_deletes":   "2",
		"errors":            "0",
		"mode":              "sync",
	}
	checkCSVCells(t, byID, "42", wantFull)

	wantNulls := map[string]string{
		"run_id":            "43",
		"date":              "2026-11-19",
		"scheduled_for":     "2026-11-19T08:00:00+05:30",
		"job":               "weekly_audit",
		"status":            "SUCCESS",
		"status_label":      status.Label(status.Success, "", 0),
		"status_reason":     "",
		"fault_code":        "",
		"started_at":        "",
		"ended_at":          "",
		"duration_s":        "",
		"files_transferred": "",
		"bytes_transferred": "",
		"files_deleted":     "",
		"planned_deletes":   "",
		"errors":            "",
		"mode":              "",
	}
	checkCSVCells(t, byID, "43", wantNulls)
}

// checkCSVCells compares the named cells of one record (found by run_id) with their expected values.
func checkCSVCells(t *testing.T, byID map[string][]string, id string, want map[string]string) {
	t.Helper()
	rec, ok := byID[id]
	if !ok {
		t.Fatalf("no record with run_id %s", id)
	}
	for col, w := range want {
		if got := csvTestCell(t, rec, col); got != w {
			t.Errorf("run_id %s column %s = %q, want %q", id, col, got, w)
		}
	}
}

func TestRPT022_DurationWholeSecondsOnlyWhenBothTimesSet(t *testing.T) {
	started := time.Date(2026, 11, 17, 19, 31, 5, 0, time.UTC)
	ended := started.Add(150 * time.Second)
	cases := []struct {
		name        string
		setStart    bool
		setEnd      bool
		wantDur     string
		wantStarted string
		wantEnded   string
	}{
		{"both set", true, true, "150", "2026-11-18T01:01:05+05:30", "2026-11-18T01:03:35+05:30"},
		{"started only", true, false, "", "2026-11-18T01:01:05+05:30", ""},
		{"ended only", false, true, "", "", "2026-11-18T01:03:35+05:30"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			r := csvTestRun(7, "backup", ist(2026, 11, 18, 1, 0))
			if c.setStart {
				r.StartedAt = &started
			}
			if c.setEnd {
				r.EndedAt = &ended
			}
			byID := csvTestByID(t, csvTestRender(t, []store.Run{r}))
			checkCSVCells(t, byID, "7", map[string]string{
				"duration_s": c.wantDur,
				"started_at": c.wantStarted,
				"ended_at":   c.wantEnded,
			})
		})
	}
}

func TestRPT022_RowsOrderedByScheduledForThenID(t *testing.T) {
	// Input is deliberately out of order. Two rows share a scheduled_for; ties break on id.
	rows := []store.Run{
		csvTestRun(5, "backup", ist(2026, 11, 19, 18, 0)),
		csvTestRun(9, "backup", ist(2026, 11, 18, 1, 0)),
		csvTestRun(3, "backup", ist(2026, 11, 18, 1, 0)),
		csvTestRun(1, "weekly_audit", ist(2026, 11, 18, 0, 0)),
	}
	recs := csvTestRecords(t, csvTestRender(t, rows))
	want := []string{"1", "3", "9", "5"}
	if len(recs) != len(want) {
		t.Fatalf("got %d records, want %d", len(recs), len(want))
	}
	for i, w := range want {
		if got := csvTestCell(t, recs[i], "run_id"); got != w {
			t.Errorf("record %d run_id = %s, want %s (order by scheduled_for, then id)", i, got, w)
		}
	}
}

func TestRPT023_InjectionPrefixOnTextFields(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"=cmd|' /C calc'!A0", "'=cmd|' /C calc'!A0"},
		{"+1+1", "'+1+1"},
		{"-2-3", "'-2-3"},
		{"@SUM(1)", "'@SUM(1)"},
		{"\tTAB first", "'\tTAB first"},
		{"\rCR first", "'\rCR first"},
		{"Plain text", "Plain text"},
		{"A=B-C", "A=B-C"},
		{"", ""},
	}
	rows := make([]store.Run, 0, len(cases)+1)
	for i, c := range cases {
		r := csvTestRun(int64(i+1), "backup", ist(2026, 11, 18, 1, i))
		reason := c.in
		r.StatusReason = &reason
		rows = append(rows, r)
	}
	// A dangerous value in the fy and mode columns too.
	inj := csvTestRun(100, "backup", ist(2026, 11, 20, 1, 0))
	inj.FY = "=HYPERLINK(1)"
	mode := "-mode"
	inj.Mode = &mode
	rows = append(rows, inj)

	byID := csvTestByID(t, csvTestRender(t, rows))
	for i, c := range cases {
		rec, ok := byID[strconv.Itoa(i+1)]
		if !ok {
			t.Fatalf("no record for run_id %d", i+1)
		}
		if got := csvTestCell(t, rec, "status_reason"); got != c.want {
			t.Errorf("status_reason for input %q = %q, want %q", c.in, got, c.want)
		}
	}
	checkCSVCells(t, byID, "100", map[string]string{
		"fy":   "'=HYPERLINK(1)",
		"mode": "'-mode",
	})
}
