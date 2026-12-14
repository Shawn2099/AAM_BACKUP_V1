package report

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// csvHeader is the exact header line of spec 16 s6.8.
var csvHeader = []string{
	"run_id", "date", "scheduled_for", "job", "target", "fy", "trigger", "status", "status_label",
	"status_reason", "fault_code", "started_at", "ended_at", "duration_s", "files_transferred",
	"bytes_transferred", "files_deleted", "planned_deletes", "errors", "mode",
}

// csvBOM is the UTF-8 byte order mark that spec 16 s6.8 requires for Excel.
var csvBOM = []byte{0xEF, 0xBB, 0xBF}

// csvFormulaChars are the leading bytes that make a spreadsheet read a text field as a formula
// (spec 16 s6.8, CSV injection): = + - @ TAB CR.
const csvFormulaChars = "=+-@\t\r"

// RenderCSV renders the run rows of a report period as CSV (spec 16 s6.8). The output is UTF-8 with
// a BOM, CRLF line endings and the header line first. Rows are sorted by scheduled_for, then id,
// and the caller's slice is not changed. An empty period gives the header line only.
//
// Text fields that start with a formula character get a leading apostrophe. Numeric columns are
// never prefixed. NULL values become empty fields. The model is not used by the CSV body; the file
// name (aam-<kind>-<Period.ID>.csv) is set by the caller.
func RenderCSV(m Model, rows []store.Run) ([]byte, error) {
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b store.Run) int {
		if c := a.ScheduledFor.Compare(b.ScheduledFor); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	var buf bytes.Buffer
	buf.Write(csvBOM)
	w := csv.NewWriter(&buf)
	if err := csvWriteLine(&buf, w, csvHeader); err != nil {
		return nil, err
	}
	for _, r := range sorted {
		if err := csvWriteLine(&buf, w, csvRecord(r)); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

// csvWriteLine writes one record and ends it with CRLF. It does not use csv.Writer.UseCRLF: that
// option drops a bare CR inside a field, which would lose the CR that RPT-023 keeps. The csv writer
// ends each record with a bare LF, so that last byte is swapped for CRLF; LF and CR inside quoted
// fields are written as they are.
func csvWriteLine(buf *bytes.Buffer, w *csv.Writer, rec []string) error {
	if err := w.Write(rec); err != nil {
		return err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	buf.Truncate(buf.Len() - 1)
	buf.WriteString("\r\n")
	return nil
}

// csvRecord turns one run row into the 20 CSV fields of spec 16 s6.8.
func csvRecord(r store.Run) []string {
	reason := derefStr(r.StatusReason)
	duration := ""
	if r.StartedAt != nil && r.EndedAt != nil {
		duration = strconv.FormatInt(int64(r.EndedAt.Sub(*r.StartedAt)/time.Second), 10)
	}
	return []string{
		strconv.FormatInt(r.ID, 10),
		r.ScheduledFor.In(buildinfo.IST()).Format(time.DateOnly),
		buildinfo.TS(r.ScheduledFor),
		csvText(r.Job),
		csvText(r.Target),
		csvText(r.FY),
		csvText(r.Trigger),
		csvText(r.Status),
		csvText(rowLabel(r)),
		csvText(reason),
		csvText(derefStr(r.FaultCode)),
		csvTime(r.StartedAt),
		csvTime(r.EndedAt),
		duration,
		csvInt(r.FilesTransferred),
		csvInt(r.BytesTransferred),
		csvInt(r.FilesDeleted),
		csvInt(r.PlannedDeletes),
		csvInt(r.Errors),
		csvText(derefStr(r.Mode)),
	}
}

// csvText returns a text field, with a leading apostrophe when it starts with a formula character.
func csvText(s string) string {
	if s != "" && strings.IndexByte(csvFormulaChars, s[0]) >= 0 {
		return "'" + s
	}
	return s
}

// csvTime formats an optional timestamp as RFC 3339 in IST; NULL is an empty field.
func csvTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return buildinfo.TS(*t)
}

// csvInt formats an optional integer column; NULL is an empty field. Numbers are never prefixed.
func csvInt(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}
