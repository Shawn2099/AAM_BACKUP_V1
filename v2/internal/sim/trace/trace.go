//go:build sim

// Package trace reads the program's flow trace (docs/SIMULATION.md section 3.1a) and runs the checks of
// section 3.2 that need no product knowledge: step order, one rerun at most, a reason on every non-ok end,
// and seq order within one process start. The harness only reads the trace; it never writes it.
//
// Format: one file per program day, <home>\trace\YYYY-MM-DD.jsonl, one JSON object per line, appended
// and flushed, never rewritten. A torn last line (the process was killed mid-write) is skipped and
// reported, not an error.
package trace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Rec is one trace record.
type Rec struct {
	TS      time.Time       `json:"ts"`
	Seq     int64           `json:"seq"`
	Boot    string          `json:"boot"`
	Step    string          `json:"step"`
	Edge    string          `json:"edge"`
	Run     int64           `json:"run,omitempty"`
	Occ     string          `json:"occ,omitempty"`
	Target  string          `json:"target,omitempty"`
	FY      string          `json:"fy,omitempty"`
	Outcome string          `json:"outcome,omitempty"`
	Reason  string          `json:"reason,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`

	File string `json:"-"` // file the record came from
	Line int    `json:"-"` // 1-based line in that file
}

// Edges and outcomes.
const (
	Start = "start"
	End   = "end"
)

// Outcomes on end records.
var Outcomes = map[string]bool{"ok": true, "skip": true, "block": true, "fail": true, "stop": true}

// Steps in their order (section 3.1).
var Steps = []string{"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S7", "S7a", "S7b", "S7c", "S7d", "S7e", "S7f", "S8", "S9", "S10", "W1", "W2", "W3", "W4"}

var stepIndex = func() map[string]int {
	m := map[string]int{}
	for i, s := range Steps {
		m[s] = i
	}
	return m
}()

// Index returns the step's position in Steps, -1 if unknown.
func Index(step string) int {
	if i, ok := stepIndex[step]; ok {
		return i
	}
	return -1
}

// Problem is a line that could not be read.
type Problem struct {
	File string
	Line int
	Torn bool // the last line of the file, cut short
	Err  string
}

func (p Problem) String() string {
	if p.Torn {
		return fmt.Sprintf("%s:%d: torn last line (skipped)", filepath.Base(p.File), p.Line)
	}
	return fmt.Sprintf("%s:%d: %s", filepath.Base(p.File), p.Line, p.Err)
}

// Parse reads trace lines. A last line without a newline that does not parse is torn; any other bad line
// is a problem (the trace must never contain one).
func Parse(b []byte, file string) ([]Rec, []Problem) {
	var recs []Rec
	var probs []Problem
	lines := bytes.Split(b, []byte("\n"))
	endsWithNL := len(b) > 0 && b[len(b)-1] == '\n'
	for i, ln := range lines {
		ln = bytes.TrimRight(ln, "\r")
		if len(bytes.TrimSpace(ln)) == 0 {
			continue
		}
		last := i == len(lines)-1
		var r Rec
		if err := json.Unmarshal(ln, &r); err != nil {
			if last && !endsWithNL {
				probs = append(probs, Problem{File: file, Line: i + 1, Torn: true})
			} else {
				probs = append(probs, Problem{File: file, Line: i + 1, Err: err.Error()})
			}
			continue
		}
		r.File, r.Line = file, i+1
		recs = append(recs, r)
	}
	return recs, probs
}

// ReadFile reads one trace file.
func ReadFile(path string) ([]Rec, []Problem, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	recs, probs := Parse(b, path)
	return recs, probs, nil
}

// ReadDir reads every YYYY-MM-DD.jsonl in dir, in file-name order, keeping each file's line order.
// A missing folder is no records.
func ReadDir(dir string) ([]Rec, []Problem, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for _, e := range ents {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, ".jsonl") {
			if _, err := time.Parse("2006-01-02", strings.TrimSuffix(n, ".jsonl")); err == nil {
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	var all []Rec
	var probs []Problem
	for _, n := range names {
		r, p, err := ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, nil, err
		}
		all = append(all, r...)
		probs = append(probs, p...)
	}
	return all, probs, nil
}

// Tail keeps reading a trace folder as it grows. It remembers how far each file was read, so each call
// returns only new complete lines. A torn line at the end is left for the next call.
type Tail struct {
	Dir  string
	read map[string]int64
}

// Next returns records appended since the last call.
func (t *Tail) Next() ([]Rec, []Problem, error) {
	if t.read == nil {
		t.read = map[string]int64{}
	}
	ents, err := os.ReadDir(t.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []Rec
	var probs []Problem
	for _, n := range names {
		p := filepath.Join(t.Dir, n)
		f, err := os.Open(p)
		if err != nil {
			continue // the program may hold it; try next time
		}
		off := t.read[n]
		if _, err := f.Seek(off, 0); err != nil {
			f.Close()
			continue
		}
		br := bufio.NewReader(f)
		for {
			ln, err := br.ReadBytes('\n')
			if err != nil {
				break // incomplete line: leave it
			}
			off += int64(len(ln))
			if len(bytes.TrimSpace(ln)) == 0 {
				continue
			}
			var r Rec
			if jerr := json.Unmarshal(bytes.TrimRight(ln, "\r\n"), &r); jerr != nil {
				probs = append(probs, Problem{File: p, Err: jerr.Error()})
				continue
			}
			r.File = p
			out = append(out, r)
		}
		f.Close()
		t.read[n] = off
	}
	return out, probs, nil
}
