// Package applog configures structured JSON slog loggers with IST midnight rotation and secret redaction.
package applog

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aam/internal/buildinfo"
)

const (
	KeyEvent  = "event"
	KeyRunID  = "run_id"
	KeyJob    = "job"
	KeyTarget = "target"
	KeyFY     = "fy"
	KeyPhase  = "phase"
	KeyCode   = "code"
	// KeyFileOnly: a record with this attribute set to true is written to the log file only, not to the console
	// copy of a verb. The attribute itself is not written.
	KeyFileOnly = "file_only"
)

const (
	EvServiceStart = "service_start"
	EvServiceStop  = "service_stop"
	EvStartupStep  = "startup_step"
	EvTick         = "tick"
	EvEnqueue      = "enqueue"
	EvMissed       = "missed"
	EvSuperseded   = "superseded"
	EvRunStart     = "run_start"
	EvPhase        = "phase"
	EvRunEnd       = "run_end"
	EvGuard        = "guard"
	EvDecision     = "decision"
	EvIncident     = "incident"
	EvMail         = "mail"
	EvHealthcheck  = "healthcheck"
	EvEventlog     = "eventlog"
	EvWatchdog     = "watchdog"
	EvConfigSaved  = "config_saved"
	EvMigration    = "migration"
	EvDBRestore    = "db_restore"
	EvClock        = "clock"
	EvNASWake      = "nas_wake"
	EvNASConnect   = "nas_connect"
	EvNASShutdown  = "nas_shutdown"
	EvRetention    = "retention"
	EvPanic        = "panic"
	EvPasswordSet  = "password_set"
)

// LogReopenAfter is the minimum interval before retrying a failed log file open.
const LogReopenAfter = 60 * time.Second

var sensitiveKeys = map[string]bool{
	"password":      true,
	"smtp_password": true,
	"nas_password":  true,
	"gcs_key_json":  true,
	"session_key":   true,
	"secret":        true,
	"admin_hash":    true,
	"viewer_hash":   true,
}

// Options configures Open.
type Options struct {
	Prefix  string
	Console io.Writer
	Now     func() time.Time
}

// MaxDayFileBytes caps one daily log file (R3-3). Past it the sink writes one marker line and counts the rest
// as dropped; the count is reported on the next day's file. A variable so tests can lower it.
var MaxDayFileBytes int64 = 200 << 20

type dailySink struct {
	size        int64 // per process: each process counts its own cap, so one day's file can reach 2x (F35)
	capped      bool
	mu          sync.Mutex
	logsDir     string
	prefix      string
	console     io.Writer
	now         func() time.Time
	curDay      string
	file        *os.File
	dropped     int64
	lastFailAt  time.Time
	closed      bool
}

func (s *dailySink) openForDay(day string) error {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	path := filepath.Join(s.logsDir, fmt.Sprintf("%s-%s.jsonl", s.prefix, day))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	s.file = f
	s.curDay = day
	s.capped = false
	s.size = 0
	if fi, err := f.Stat(); err == nil {
		s.size = fi.Size()
	}
	return nil
}

func (s *dailySink) writeLine(t time.Time, line []byte, fileOnly bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.console != nil && !fileOnly {
		_, _ = s.console.Write(line)
	}
	day := t.In(buildinfo.IST()).Format("2006-01-02")
	if s.file == nil || s.curDay != day {
		if !s.lastFailAt.IsZero() && t.Sub(s.lastFailAt) < LogReopenAfter {
			s.dropped++
			return
		}
		if err := s.openForDay(day); err != nil {
			s.lastFailAt = t
			s.dropped++
			return
		}
		s.lastFailAt = time.Time{}
		if s.dropped > 0 {
			warnLine := fmt.Sprintf(`{"time":%q,"level":"WARN","msg":"%d log records were dropped","event":"log_dropped","pid":%d}`+"\n",
				formatISTMillis(t), s.dropped, os.Getpid())
			if _, werr := s.file.Write([]byte(warnLine)); werr == nil {
				s.dropped = 0
			}
		}
	}
	if s.size+int64(len(line)) > MaxDayFileBytes {
		if !s.capped {
			s.capped = true
			marker := fmt.Sprintf(`{"time":%q,"level":"WARN","msg":"log file size cap reached, further records of this day are dropped","event":"log_cap","pid":%d}`+"\n",
				formatISTMillis(t), os.Getpid())
			if _, err := s.file.Write([]byte(marker)); err == nil {
				s.size += int64(len(marker))
			}
		}
		s.dropped++
		return
	}
	if _, err := s.file.Write(line); err != nil {
		_ = s.file.Close()
		s.file = nil
		s.lastFailAt = t
		s.dropped++
		return
	}
	s.size += int64(len(line))
}

func (s *dailySink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.file != nil {
		err := s.file.Close()
		s.file = nil
		return err
	}
	return nil
}

type rotatingHandler struct {
	sink   *dailySink
	attrs  []slog.Attr
	groups []string
}

func (h *rotatingHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo
}

func (h *rotatingHandler) Handle(_ context.Context, r slog.Record) error {
	now := h.sink.now()
	rCopy := slog.NewRecord(now, r.Level, r.Message, r.PC)
	for _, a := range h.attrs {
		rCopy.AddAttrs(a)
	}
	fileOnly := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == KeyFileOnly {
			fileOnly = a.Value.Bool()
			return true
		}
		rCopy.AddAttrs(a)
		return true
	})

	var buf bytes.Buffer
	jh := slog.NewJSONHandler(&buf, &slog.HandlerOptions{
		Level:       slog.LevelInfo,
		ReplaceAttr: replaceAttr,
	})
	var hh slog.Handler = jh
	for _, g := range h.groups {
		hh = hh.WithGroup(g)
	}
	if err := hh.Handle(context.Background(), rCopy); err != nil {
		return nil
	}
	h.sink.writeLine(now, buf.Bytes(), fileOnly)
	return nil
}

func (h *rotatingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Attr, len(h.attrs)+len(attrs))
	copy(next, h.attrs)
	copy(next[len(h.attrs):], attrs)
	return &rotatingHandler{sink: h.sink, attrs: next, groups: h.groups}
}

func (h *rotatingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := make([]string, len(h.groups)+1)
	copy(next, h.groups)
	next[len(h.groups)] = name
	return &rotatingHandler{sink: h.sink, attrs: h.attrs, groups: next}
}

func formatISTMillis(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2006-01-02T15:04:05.000Z07:00")
}

func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	switch a.Key {
	case slog.TimeKey:
		if t, ok := a.Value.Any().(time.Time); ok {
			a.Value = slog.StringValue(formatISTMillis(t))
		}
	case slog.LevelKey:
		if lvl, ok := a.Value.Any().(slog.Level); ok {
			a.Value = slog.StringValue(lvl.String())
		}
	default:
		if sensitiveKeys[strings.ToLower(a.Key)] {
			a.Value = slog.StringValue("<redacted>")
		}
	}
	return a
}

// OpenCrashFile creates logs\crash-<IST stamp>.txt for debug.SetCrashOutput. A Go fatal error (concurrent map
// write, out of memory, stack overflow) prints to stderr, which a service does not have; the caller points the
// crash output at this file. An empty file is removed by PruneEmptyCrashFiles at the next start.
func OpenCrashFile(logsDir string, now time.Time) (*os.File, error) {
	if err := os.MkdirAll(logsDir, 0o750); err != nil {
		return nil, fmt.Errorf("applog: mkdir %s: %w", logsDir, err)
	}
	name := fmt.Sprintf("crash-%s-%d.txt", now.In(buildinfo.IST()).Format("2006-01-02-150405"), os.Getpid())
	f, err := os.OpenFile(filepath.Join(logsDir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, fmt.Errorf("applog: open crash file: %w", err)
	}
	return f, nil
}

// PruneEmptyCrashFiles removes zero-byte crash-*.txt files (a clean run leaves them empty) except keep.
func PruneEmptyCrashFiles(logsDir, keep string) {
	ents, err := os.ReadDir(logsDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "crash-") || !strings.HasSuffix(n, ".txt") || n == keep {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Size() == 0 {
			_ = os.Remove(filepath.Join(logsDir, n))
		}
	}
}

// Open opens a rotating daily JSONL logger in logsDir.
func Open(logsDir string, o Options) (*slog.Logger, io.Closer, error) {
	if o.Prefix == "" {
		o.Prefix = "aam"
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.MkdirAll(logsDir, 0o750); err != nil {
		return nil, nil, fmt.Errorf("applog: mkdir %s: %w", logsDir, err)
	}
	sink := &dailySink{
		logsDir: logsDir,
		prefix:  o.Prefix,
		console: o.Console,
		now:     o.Now,
	}
	day := o.Now().In(buildinfo.IST()).Format("2006-01-02")
	if err := sink.openForDay(day); err != nil {
		return nil, nil, fmt.Errorf("applog: open %s: %w", logsDir, err)
	}
	return slog.New(&rotatingHandler{sink: sink}), sink, nil
}

type teeHandler struct {
	base slog.Handler
	run  slog.Handler
}

func (t *teeHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return t.base.Enabled(ctx, l)
}

func (t *teeHandler) Handle(ctx context.Context, r slog.Record) error {
	_ = t.base.Handle(ctx, r)
	_ = t.run.Handle(ctx, r)
	return nil
}

func (t *teeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &teeHandler{base: t.base.WithAttrs(attrs), run: t.run.WithAttrs(attrs)}
}

func (t *teeHandler) WithGroup(name string) slog.Handler {
	return &teeHandler{base: t.base.WithGroup(name), run: t.run.WithGroup(name)}
}

// WithRunFile tees INFO+ records from base to path (run.jsonl). Close closes only the run file.
func WithRunFile(base *slog.Logger, path string) (*slog.Logger, io.Closer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, nil, fmt.Errorf("applog: open run file %s: %w", path, err)
	}
	runH := &clockHandler{
		Handler: slog.NewJSONHandler(f, &slog.HandlerOptions{
			Level:       slog.LevelInfo,
			ReplaceAttr: replaceAttr,
		}),
		now: clockOf(base.Handler()),
	}
	return slog.New(&teeHandler{base: base.Handler(), run: runH}), f, nil
}

// clockHandler stamps every record with now() before passing it on, so a run file carries the same
// (injected) clock as the main log.
type clockHandler struct {
	slog.Handler
	now func() time.Time
}

func (c *clockHandler) Handle(ctx context.Context, r slog.Record) error {
	r.Time = c.now()
	return c.Handler.Handle(ctx, r)
}

func (c *clockHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &clockHandler{Handler: c.Handler.WithAttrs(attrs), now: c.now}
}

func (c *clockHandler) WithGroup(name string) slog.Handler {
	return &clockHandler{Handler: c.Handler.WithGroup(name), now: c.now}
}

// clockOf returns the clock of a logger made by Open, or the real clock for any other handler.
func clockOf(h slog.Handler) func() time.Time {
	if rh, ok := h.(*rotatingHandler); ok && rh.sink != nil && rh.sink.now != nil {
		return rh.sink.now
	}
	return time.Now
}

// Discard returns a logger that drops all records.
func Discard() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 10}))
}
