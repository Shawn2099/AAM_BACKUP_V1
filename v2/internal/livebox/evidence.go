//go:build livebox

package livebox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Evidence file names inside one lane's evidence directory.
const (
	EvDays    = "days.jsonl"
	EvChecks  = "checks.jsonl"
	EvMails   = "mails.jsonl"
	EvSpies   = "spies.jsonl"
	EvSummary = "summary.json"
	EvTimings = "timings.jsonl"
	EvRun     = "run.json"
	EvState   = "state.json"
	EvStatus  = "status"
)

// evOwnedFiles are the append or snapshot files a fresh lane must find absent.
var evOwnedFiles = []string{EvDays, EvChecks, EvMails, EvSpies, EvSummary, EvState}

var evNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// DayRecord is one line of days.jsonl, written once when a simulated day is finished.
type DayRecord struct {
	Day         string  `json:"day"`
	RealSeconds float64 `json:"real_seconds"`
	Events      int     `json:"events"`
	Fails       int     `json:"fails"`
	Checks      int     `json:"checks"`
}

// Evidence writes one lane's evidence directory. The JSONL files are append-only: rows are never rewritten,
// and a status snapshot is never overwritten. summary.json and state.json are replaced atomically.
type Evidence struct {
	dir string
	mu  sync.Mutex
}

// OpenEvidence opens dir for writing and creates it if needed. With resume false the directory must hold no
// evidence yet: an existing lane is never overwritten silently. With resume true the existing files are kept
// and new rows are appended after them.
func OpenEvidence(dir string, resume bool) (*Evidence, error) {
	if dir == "" {
		return nil, errors.New("evidence: empty directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("evidence: create %s: %w", dir, err)
	}
	e := &Evidence{dir: dir}
	if resume {
		return e, nil
	}
	for _, name := range evOwnedFiles {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err == nil && fi.Size() > 0 {
			return nil, fmt.Errorf("evidence: %s already holds %s; resume it or use a new stamp", dir, name)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("evidence: stat %s: %w", name, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, EvStatus))
	if err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("evidence: %s already holds status snapshots; resume it or use a new stamp", dir)
	}
	return e, nil
}

// Dir returns the evidence directory.
func (e *Evidence) Dir() string { return e.dir }

// AppendDay appends one day record to days.jsonl.
func (e *Evidence) AppendDay(rec DayRecord) error {
	if err := evCheckDay(rec.Day); err != nil {
		return err
	}
	if rec.Events < 0 || rec.Fails < 0 || rec.Checks < 0 || rec.RealSeconds < 0 {
		return fmt.Errorf("evidence: day %s has a negative count", rec.Day)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return e.appendLines(EvDays, [][]byte{line})
}

// AppendChecks appends the checks of one simulated day to checks.jsonl. Each check must carry a non-empty
// check_id and one of the verdicts in types.go; its Day is set to day when empty and must equal day otherwise.
func (e *Evidence) AppendChecks(day string, checks []Check) error {
	if err := evCheckDay(day); err != nil {
		return err
	}
	lines := make([][]byte, 0, len(checks))
	for i, c := range checks {
		if c.ID == "" {
			return fmt.Errorf("evidence: check %d of day %s has no check_id", i, day)
		}
		if !evValidVerdict(c.Verdict) {
			return fmt.Errorf("evidence: check %s has unknown verdict %q", c.ID, c.Verdict)
		}
		if c.Day == "" {
			c.Day = day
		}
		if c.Day != day {
			return fmt.Errorf("evidence: check %s is dated %s, appended under %s", c.ID, c.Day, day)
		}
		line, err := json.Marshal(c)
		if err != nil {
			return fmt.Errorf("evidence: check %s: %w", c.ID, err)
		}
		lines = append(lines, line)
	}
	return e.appendLines(EvChecks, lines)
}

// AppendMails appends one JSON row per mail to mails.jsonl. Each row is marshalled as given.
func (e *Evidence) AppendMails(rows ...any) error {
	return e.appendRows(EvMails, rows)
}

// AppendSpies appends one JSON row per spy call to spies.jsonl. Each row is marshalled as given.
func (e *Evidence) AppendSpies(rows ...any) error {
	return e.appendRows(EvSpies, rows)
}

// WriteStatus stores one /status page as status/<day>_<name>.html and returns its path relative to the
// evidence directory (slash separated), for use in Check.Evidence. An existing snapshot is never replaced.
func (e *Evidence) WriteStatus(day, name string, body []byte) (string, error) {
	if err := evCheckDay(day); err != nil {
		return "", err
	}
	if !evNameRe.MatchString(name) {
		return "", fmt.Errorf("evidence: status name %q is not [A-Za-z0-9_-]+", name)
	}
	rel := EvStatus + "/" + day + "_" + name + ".html"
	full := filepath.Join(e.dir, EvStatus, day+"_"+name+".html")

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := os.Stat(full); err == nil {
		return "", fmt.Errorf("evidence: %s already exists", rel)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := evWriteFileAtomic(full, body); err != nil {
		return "", err
	}
	return rel, nil
}

// AppendTimings appends one JSON row per line to timings.jsonl.
func (e *Evidence) AppendTimings(rows ...any) error {
	return e.appendRows(EvTimings, rows)
}

// WriteRun replaces run.json (how and when the lane process started), indented JSON.
func (e *Evidence) WriteRun(v any) error {
	return e.writeJSONAtomic(EvRun, v)
}

// WriteSummary replaces summary.json with v, indented JSON.
func (e *Evidence) WriteSummary(v any) error {
	return e.writeJSONAtomic(EvSummary, v)
}

// WriteState replaces state.json with v, indented JSON. Resume reads it back with ReadState.
func (e *Evidence) WriteState(v any) error {
	return e.writeJSONAtomic(EvState, v)
}

// ReadState decodes state.json into out. It returns false when the file does not exist yet. A file that does
// not decode is an error: a resume must not start from a guessed state.
func (e *Evidence) ReadState(out any) (bool, error) {
	data, err := os.ReadFile(filepath.Join(e.dir, EvState))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("evidence: %s does not decode: %w", EvState, err)
	}
	return true, nil
}

// LastCompleteDay returns the day of the last complete row of days.jsonl. A torn final line (no newline, or
// not a valid record) is ignored, so a resume starts after the last day that was fully written.
func (e *Evidence) LastCompleteDay() (string, bool, error) {
	valid, _, err := evReadJSONL(filepath.Join(e.dir, EvDays))
	if err != nil {
		return "", false, err
	}
	last := ""
	for _, line := range valid {
		var rec DayRecord
		if json.Unmarshal(line, &rec) != nil || evCheckDay(rec.Day) != nil {
			continue
		}
		last = rec.Day
	}
	return last, last != "", nil
}

// ReadChecks reads checks.jsonl under dir. Unknown verdicts are kept (the report counts them). bad counts the lines that are torn or do not decode as a check; a
// missing file gives no checks and no error.
func ReadChecks(dir string) (checks []Check, bad int, err error) {
	valid, bad, err := evReadJSONL(filepath.Join(dir, EvChecks))
	if err != nil {
		return nil, 0, err
	}
	for _, line := range valid {
		var c Check
		if json.Unmarshal(line, &c) != nil || c.ID == "" {
			bad++
			continue
		}
		checks = append(checks, c)
	}
	return checks, bad, nil
}

// appendRows marshals each row and appends it to name.
func (e *Evidence) appendRows(name string, rows []any) error {
	lines := make([][]byte, 0, len(rows))
	for i, r := range rows {
		if r == nil {
			return fmt.Errorf("evidence: %s row %d is nil", name, i)
		}
		line, err := json.Marshal(r)
		if err != nil {
			return fmt.Errorf("evidence: %s row %d: %w", name, i, err)
		}
		lines = append(lines, line)
	}
	return e.appendLines(name, lines)
}

// appendLines writes each line followed by a newline. If the file ends in a torn line (a crash mid-write), a
// newline is written first so the torn text stays one line of its own, which readers skip.
func (e *Evidence) appendLines(name string, lines [][]byte) error {
	if len(lines) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(e.dir, name), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("evidence: open %s: %w", name, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if fi.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, fi.Size()-1); err != nil {
			return fmt.Errorf("evidence: read tail of %s: %w", name, err)
		}
		if last[0] != '\n' {
			buf.WriteByte('\n')
		}
	}
	for _, l := range lines {
		buf.Write(l)
		buf.WriteByte('\n')
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("evidence: write %s: %w", name, err)
	}
	return f.Sync()
}

// writeJSONAtomic replaces name with the indented JSON of v.
func (e *Evidence) writeJSONAtomic(name string, v any) error {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return fmt.Errorf("evidence: %s: %w", name, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return evWriteFileAtomic(filepath.Join(e.dir, name), append(data, '\n'))
}

// evWriteFileAtomic writes data to a temporary file beside path, then renames it over path.
func evWriteFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// evReadJSONL returns the complete lines of a JSONL file that decode as a JSON object, and the number of lines
// that do not (including a torn final line with no newline). A missing file is empty, not an error.
func evReadJSONL(path string) (valid [][]byte, bad int, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	parts := strings.Split(string(data), "\n")
	complete := parts[:len(parts)-1]
	if tail := parts[len(parts)-1]; strings.TrimSpace(tail) != "" {
		bad++
	}
	for _, p := range complete {
		line := []byte(strings.TrimSpace(p))
		if len(line) == 0 {
			continue
		}
		if line[0] != '{' || !json.Valid(line) {
			bad++
			continue
		}
		valid = append(valid, line)
	}
	return valid, bad, nil
}

// evCheckDay requires a YYYY-MM-DD day.
func evCheckDay(day string) error {
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return fmt.Errorf("evidence: day %q is not YYYY-MM-DD", day)
	}
	return nil
}

// evValidVerdict reports whether v is one of the verdict constants of types.go.
func evValidVerdict(v string) bool {
	switch v {
	case Pass, Fail, Finding, Known, NotRun:
		return true
	}
	return false
}
