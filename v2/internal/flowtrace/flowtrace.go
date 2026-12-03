// Package flowtrace writes the program's flow trace (docs/SIMULATION.md section 3.1a, P142): one JSON object
// per line in <data folder>\trace\YYYY-MM-DD.jsonl (the day is the program's own date in Indian time), with a
// start and an end record for every step of a run. The harness and support read it; the program never reads it.
//
// The writer must never fail a run. A write error is logged once (and once more when writing works again);
// the record is dropped and the next record tries again, so tracing continues quietly when it can. Every line
// is written with one call and flushed to disk at once, so a power cut loses at most the line being written.
// It is safe for concurrent use. A nil *Writer is valid and writes nothing.
package flowtrace

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"aam/internal/buildinfo"
)

// Edges.
const (
	Start = "start"
	End   = "end"
)

// Outcomes of an end record.
const (
	OK    = "ok"
	Skip  = "skip"
	Block = "block"
	Fail  = "fail"
	Stop  = "stop"
)

// Rec is one trace record. TS, Seq and Boot are filled in by the writer.
type Rec struct {
	TS      string `json:"ts"`
	Seq     int64  `json:"seq"`
	Boot    string `json:"boot"`
	Step    string `json:"step"`
	Edge    string `json:"edge"`
	Run     int64  `json:"run,omitempty"`
	Occ     string `json:"occ,omitempty"`
	Target  string `json:"target,omitempty"`
	FY      string `json:"fy,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Data    any    `json:"data,omitempty"`
}

// tsLayout is RFC 3339 with milliseconds.
const tsLayout = "2006-01-02T15:04:05.000Z07:00"

// Writer appends records to the daily trace file.
type Writer struct {
	dir  string
	boot string
	now  func() time.Time
	log  *slog.Logger

	mu      sync.Mutex
	seq     int64
	failing bool // the last write failed; logged once until a write works again
}

// New returns a writer for dir (the program's trace folder). boot identifies this process start. now is the
// program clock (nil = time.Now); log receives the write-error notices (nil = none). Each record opens, writes, flushes
// and closes the day file.
func New(dir, boot string, now func() time.Time, log *slog.Logger) *Writer {
	if now == nil {
		now = time.Now
	}
	return &Writer{dir: dir, boot: boot, now: now, log: log}
}

// Dir returns the trace folder.
func (w *Writer) Dir() string {
	if w == nil {
		return ""
	}
	return w.dir
}

// Emit writes one record. It never returns an error and never panics on bad data.
func (w *Writer) Emit(r Rec) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now().In(buildinfo.IST())
	w.seq++
	r.Seq = w.seq
	r.Boot = w.boot
	r.TS = now.Format(tsLayout)
	line, err := json.Marshal(r)
	if err != nil {
		r.Data = map[string]any{"marshal_error": err.Error()}
		if line, err = json.Marshal(r); err != nil {
			w.fail(err)
			return
		}
	}
	line = append(line, '\n')
	if err := w.write(now.Format("2006-01-02"), line); err != nil {
		w.fail(err)
		return
	}
	if w.failing {
		w.failing = false
		if w.log != nil {
			w.log.Info("flow trace writes again", "dir", w.dir)
		}
	}
}

// write appends line to the file of day in one call, flushes it to disk and closes the file. No handle is
// kept between records, so readers (the harness, support) and cleanup never meet a file held open.
func (w *Writer) write(day string, line []byte) error {
	if err := os.MkdirAll(w.dir, 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(w.dir, day+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	n, err := f.Write(line)
	if err == nil && n != len(line) {
		err = fmt.Errorf("short write %d of %d bytes", n, len(line))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (w *Writer) fail(err error) {
	if w.failing {
		return
	}
	w.failing = true
	if w.log != nil {
		w.log.Warn("flow trace write failed; the run goes on and tracing retries", "dir", w.dir, "err", err.Error())
	}
}

// Close is kept for callers that close what they open; the writer holds no file between records.
func (w *Writer) Close() error { return nil }
