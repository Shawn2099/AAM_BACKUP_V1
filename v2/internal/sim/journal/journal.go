//go:build sim

// Package journal is the harness's ground truth: an append-only JSON-lines record of every staff
// action, with the SHA-256 and size of every file version written, and of lock and deny-ACL events.
//
// Crash safety: an action that changes files is written as an intent record (with the hash of the
// exact bytes about to be written) and fsynced BEFORE the action; a "done" record follows it. If the
// harness is killed in between, the reader treats the change as possibly made from the intent time on.
//
// Paths are relative to the source root, with "/" as separator, in their exact case and Unicode form.
package journal

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Operations.
const (
	OpWrite  = "write"  // file content written (Kind: seed, create, save, temp, lockfile, inplace, mmap, rewrite, zip, copy)
	OpDelete = "delete" // file deleted (Dir: a folder and everything in it)
	OpRename = "rename" // Path -> To, a file or (Dir) a folder with everything in it
	OpMkdir  = "mkdir"
	OpDone   = "done"   // completion of the intent with Seq == Ref; Err set if it failed
	OpLock   = "lock"   // a handle opened by a holder (Kind: exclusive, range, share_read, mmap); Handle names it
	OpUnlock = "unlock" // the holder's handle closed
	OpDeny   = "deny"   // deny-read ACL put on Path (Dir: a folder); Handle names it
	OpAllow  = "allow"  // the deny ACL removed
	OpNote   = "note"   // free text (lane start, day start, ...)
)

// Lock kinds.
const (
	LockExclusive = "exclusive"  // share none: nobody else can open it
	LockRange     = "range"      // byte-range lock: reads of the locked range fail
	LockShareRead = "share_read" // Excel style: others may read
	LockMmap      = "mmap"       // a mapped view
)

// Rec is one journal line.
type Rec struct {
	Seq    int64     `json:"seq"`
	T      time.Time `json:"t"` // lab time
	Op     string    `json:"op"`
	Path   string    `json:"path,omitempty"`
	To     string    `json:"to,omitempty"`
	Dir    bool      `json:"dir,omitempty"`
	Kind   string    `json:"kind,omitempty"`
	SHA256 string    `json:"sha256,omitempty"`
	Size   int64     `json:"size,omitempty"`
	Ref    int64     `json:"ref,omitempty"`
	Err    string    `json:"err,omitempty"`
	Handle string    `json:"handle,omitempty"`
	Actor  string    `json:"actor,omitempty"`
	Note   string    `json:"note,omitempty"`
}

// NeedsDone reports whether the op is an intent followed by a done record.
func NeedsDone(op string) bool {
	switch op {
	case OpWrite, OpDelete, OpRename, OpMkdir:
		return true
	}
	return false
}

// Hash returns the hex SHA-256 of b.
func Hash(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// HashReader returns the hex SHA-256 and length of everything read from r.
func HashReader(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Writer appends records. Safe for use from several goroutines.
type Writer struct {
	mu      sync.Mutex
	f       *os.File
	w       *bufio.Writer
	seq     int64
	pending int
	// SyncEvery: fsync after this many unsynced records even without an explicit Sync (0 = never).
	SyncEvery int
}

// Create opens path for appending, creating it if needed, and continues the sequence numbers of
// any records already in it. A torn last line from an earlier crash is completed with a newline.
func Create(path string) (*Writer, error) {
	var last int64
	if b, err := os.ReadFile(path); err == nil {
		recs, _, rerr := parse(b)
		if rerr != nil {
			return nil, rerr
		}
		if n := len(recs); n > 0 {
			last = recs[n-1].Seq
		}
		if len(b) > 0 && b[len(b)-1] != '\n' {
			// Torn line: end it so the next record starts on its own line (the reader skips it).
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				return nil, err
			}
			_, werr := f.Write([]byte("\n"))
			cerr := f.Close()
			if err := errors.Join(werr, cerr); err != nil {
				return nil, err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	return &Writer{f: f, w: bufio.NewWriterSize(f, 64*1024), seq: last, SyncEvery: 256}, nil
}

// Append writes r (Seq is assigned) and returns its sequence number. It is buffered; call Sync, or use
// AppendSync, where the order against a file action matters.
func (jw *Writer) Append(r Rec) (int64, error) {
	jw.mu.Lock()
	defer jw.mu.Unlock()
	return jw.appendLocked(r)
}

func (jw *Writer) appendLocked(r Rec) (int64, error) {
	if jw.f == nil {
		return 0, errors.New("journal closed")
	}
	jw.seq++
	r.Seq = jw.seq
	b, err := json.Marshal(r)
	if err != nil {
		return 0, err
	}
	b = append(b, '\n')
	if _, err := jw.w.Write(b); err != nil {
		return 0, err
	}
	jw.pending++
	if jw.SyncEvery > 0 && jw.pending >= jw.SyncEvery {
		if err := jw.syncLocked(); err != nil {
			return 0, err
		}
	}
	return r.Seq, nil
}

// AppendSync writes r and makes it durable before returning (flush and fsync).
func (jw *Writer) AppendSync(r Rec) (int64, error) {
	jw.mu.Lock()
	defer jw.mu.Unlock()
	seq, err := jw.appendLocked(r)
	if err != nil {
		return 0, err
	}
	return seq, jw.syncLocked()
}

// Sync flushes and fsyncs everything written so far.
func (jw *Writer) Sync() error {
	jw.mu.Lock()
	defer jw.mu.Unlock()
	return jw.syncLocked()
}

func (jw *Writer) syncLocked() error {
	if jw.f == nil {
		return errors.New("journal closed")
	}
	if err := jw.w.Flush(); err != nil {
		return err
	}
	jw.pending = 0
	return jw.f.Sync()
}

// Close syncs and closes the journal.
func (jw *Writer) Close() error {
	jw.mu.Lock()
	defer jw.mu.Unlock()
	if jw.f == nil {
		return nil
	}
	err := jw.syncLocked()
	cerr := jw.f.Close()
	jw.f = nil
	return errors.Join(err, cerr)
}

// parse reads JSON lines. A bad final line (torn by a crash) is skipped and reported as torn; a bad
// line anywhere else is an error.
func parse(b []byte) ([]Rec, bool, error) {
	var recs []Rec
	torn := false
	lines := splitLines(b)
	for i, ln := range lines {
		if len(ln) == 0 {
			continue
		}
		var r Rec
		if err := json.Unmarshal(ln, &r); err != nil {
			if i == len(lines)-1 || allEmpty(lines[i+1:]) {
				torn = true
				continue
			}
			// A torn line that a later Create terminated is followed by good lines; accept only if it
			// does not parse as JSON at all and the next line continues the sequence.
			if i+1 < len(lines) && isTornPrefix(ln) {
				torn = true
				continue
			}
			return nil, false, fmt.Errorf("journal line %d: %v", i+1, err)
		}
		recs = append(recs, r)
	}
	return recs, torn, nil
}

func isTornPrefix(ln []byte) bool {
	// Written lines always end with '}' ; a crash leaves a prefix without it.
	return len(ln) > 0 && ln[0] == '{' && ln[len(ln)-1] != '}'
}

func allEmpty(lines [][]byte) bool {
	for _, l := range lines {
		if len(l) > 0 {
			return false
		}
	}
	return true
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			ln := b[start:i]
			if n := len(ln); n > 0 && ln[n-1] == '\r' {
				ln = ln[:n-1]
			}
			out = append(out, ln)
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}
