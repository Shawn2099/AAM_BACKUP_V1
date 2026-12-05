//go:build sim

package journal

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Content is one file version.
type Content struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// seg is one span in which a path held one content (C nil: absent). Spans of consecutive contents
// overlap while the change between them was in progress: the old span ends when the change is done,
// the new one starts when it began. A change that never completed (harness killed) leaves the old span
// open, so both stay possible from then on.
type seg struct {
	C       *Content
	Unknown bool // content not known (an in-place write that failed part way)
	From    time.Time
	To      time.Time // zero: still open
}

func (s *seg) overlaps(t1, t2 time.Time) bool {
	return !s.From.After(t2) && (s.To.IsZero() || !s.To.Before(t1))
}

// Hold is a lock or deny-ACL interval.
type Hold struct {
	Handle string    `json:"handle"`
	Path   string    `json:"path"`
	Kind   string    `json:"kind"`
	Dir    bool      `json:"dir,omitempty"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"` // zero: never closed in the journal
}

func (h Hold) overlaps(t1, t2 time.Time) bool {
	return !h.From.After(t2) && (h.To.IsZero() || !h.To.Before(t1))
}

// Journal is a replayed journal.
type Journal struct {
	Recs []Rec
	Torn bool // the last line was torn (the harness was killed while writing it)

	segs   map[string][]*seg
	locks  []Hold
	denies []Hold
}

// Load reads and replays a journal file.
func Load(path string) (*Journal, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	recs, torn, err := parse(b)
	if err != nil {
		return nil, err
	}
	j, err := Replay(recs)
	if err != nil {
		return nil, err
	}
	j.Torn = torn
	return j, nil
}

type pendingChange struct {
	rec Rec
	// per affected path: the span closed by the change and the span opened by it
	olds []*seg
	news []*seg
}

// Replay builds the timelines from records in sequence order.
func Replay(recs []Rec) (*Journal, error) {
	j := &Journal{Recs: recs, segs: map[string][]*seg{}}
	pending := map[int64]*pendingChange{}
	openLocks := map[string]int{}
	openDenies := map[string]int{}

	cur := func(p string) *seg {
		ss := j.segs[p]
		if len(ss) == 0 {
			return nil
		}
		return ss[len(ss)-1]
	}
	// transition opens a new span for p at t. It returns the old span (nil if none) and the new one.
	transition := func(p string, t time.Time, c *Content, unknown bool) (*seg, *seg) {
		old := cur(p)
		ns := &seg{C: c, Unknown: unknown, From: t}
		if old == nil {
			// Never seen: it was absent until now.
			j.segs[p] = append(j.segs[p], &seg{C: nil, From: time.Time{}, To: t}, ns)
			return j.segs[p][0], ns
		}
		j.segs[p] = append(j.segs[p], ns)
		return old, ns
	}
	livePaths := func(prefix string) []string {
		var out []string
		pre := prefix + "/"
		for p, ss := range j.segs {
			if strings.HasPrefix(p, pre) {
				if last := ss[len(ss)-1]; last.C != nil || last.Unknown {
					out = append(out, p)
				}
			}
		}
		sort.Strings(out)
		return out
	}

	var lastSeq int64
	for _, r := range recs {
		if r.Seq <= lastSeq {
			return nil, fmt.Errorf("journal: sequence %d after %d", r.Seq, lastSeq)
		}
		lastSeq = r.Seq
		switch r.Op {
		case OpWrite:
			c := &Content{SHA256: r.SHA256, Size: r.Size}
			o, n := transition(r.Path, r.T, c, false)
			pending[r.Seq] = &pendingChange{rec: r, olds: []*seg{o}, news: []*seg{n}}
		case OpDelete:
			pc := &pendingChange{rec: r}
			paths := []string{r.Path}
			if r.Dir {
				paths = livePaths(r.Path)
			}
			for _, p := range paths {
				if c := cur(p); c == nil || (c.C == nil && !c.Unknown) {
					continue
				}
				o, n := transition(p, r.T, nil, false)
				pc.olds, pc.news = append(pc.olds, o), append(pc.news, n)
			}
			pending[r.Seq] = pc
		case OpRename:
			pc := &pendingChange{rec: r}
			type mv struct{ from, to string }
			var moves []mv
			if r.Dir {
				for _, p := range livePaths(r.Path) {
					moves = append(moves, mv{p, r.To + p[len(r.Path):]})
				}
			} else {
				moves = []mv{{r.Path, r.To}}
			}
			for _, m := range moves {
				c := cur(m.from)
				if c == nil || (c.C == nil && !c.Unknown) {
					continue
				}
				content, unknown := c.C, c.Unknown
				o, n := transition(m.from, r.T, nil, false)
				pc.olds, pc.news = append(pc.olds, o), append(pc.news, n)
				o2, n2 := transition(m.to, r.T, content, unknown)
				pc.olds, pc.news = append(pc.olds, o2), append(pc.news, n2)
			}
			pending[r.Seq] = pc
		case OpMkdir:
			pending[r.Seq] = &pendingChange{rec: r}
		case OpDone:
			pc, ok := pending[r.Ref]
			if !ok {
				return nil, fmt.Errorf("journal: done %d refers to unknown intent %d", r.Seq, r.Ref)
			}
			delete(pending, r.Ref)
			if r.Err == "" {
				for _, o := range pc.olds {
					if o.To.IsZero() || o.To.After(r.T) {
						o.To = r.T
					}
				}
				continue
			}
			// Failed. A write may have left anything in the file; renames and deletes are atomic,
			// so the old content stays and the new span is withdrawn.
			if pc.rec.Op == OpWrite {
				for _, n := range pc.news {
					n.C, n.Unknown = nil, true
				}
				for _, o := range pc.olds {
					if o.To.IsZero() || o.To.After(r.T) {
						o.To = r.T
					}
				}
				continue
			}
			for i, n := range pc.news {
				// The withdrawn span covers nothing: make it end before it starts is not possible with
				// open spans, so turn it back into the old content.
				o := pc.olds[i]
				n.C, n.Unknown = o.C, o.Unknown
			}
		case OpLock:
			j.locks = append(j.locks, Hold{Handle: r.Handle, Path: r.Path, Kind: r.Kind, From: r.T})
			openLocks[r.Handle] = len(j.locks) - 1
		case OpUnlock:
			if i, ok := openLocks[r.Handle]; ok {
				j.locks[i].To = r.T
				delete(openLocks, r.Handle)
			}
		case OpDeny:
			j.denies = append(j.denies, Hold{Handle: r.Handle, Path: r.Path, Kind: "deny_read", Dir: r.Dir, From: r.T})
			openDenies[r.Handle] = len(j.denies) - 1
		case OpAllow:
			if i, ok := openDenies[r.Handle]; ok {
				j.denies[i].To = r.T
				delete(openDenies, r.Handle)
			}
		case OpNote:
		default:
			return nil, fmt.Errorf("journal: unknown op %q at seq %d", r.Op, r.Seq)
		}
	}
	// Intents without a done record stay open: old and new content both possible from the intent on.
	return j, nil
}

// State is what a path may have held at a time or during an interval.
type State struct {
	Versions []Content // every content possible
	Absent   bool      // the path may have been absent
	Unknown  bool      // the content may be unknown (failed in-place write)
}

// Stable reports one known content and no other possibility.
func (s State) Stable() bool { return len(s.Versions) == 1 && !s.Absent && !s.Unknown }

// Gone reports that the path certainly did not exist.
func (s State) Gone() bool { return len(s.Versions) == 0 && !s.Unknown }

// Has reports whether sha is one of the possible contents.
func (s State) Has(sha string) bool {
	for _, c := range s.Versions {
		if c.SHA256 == sha {
			return true
		}
	}
	return false
}

// Between returns what path p may have held at any time in [t1, t2].
func (j *Journal) Between(p string, t1, t2 time.Time) State {
	var st State
	ss := j.segs[p]
	if len(ss) == 0 {
		st.Absent = true
		return st
	}
	seen := map[string]bool{}
	for _, s := range ss {
		if !s.overlaps(t1, t2) {
			continue
		}
		switch {
		case s.Unknown:
			st.Unknown = true
		case s.C == nil:
			st.Absent = true
		case !seen[s.C.SHA256]:
			seen[s.C.SHA256] = true
			st.Versions = append(st.Versions, *s.C)
		}
	}
	if t1.Before(ss[0].From) {
		st.Absent = true
	}
	return st
}

// At returns what path p may have held at time t.
func (j *Journal) At(p string, t time.Time) State { return j.Between(p, t, t) }

// Paths returns every file path the journal ever mentions, sorted.
func (j *Journal) Paths() []string {
	out := make([]string, 0, len(j.segs))
	for p := range j.segs {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// TreeAt returns every path that may have existed at time t, with its possible contents.
func (j *Journal) TreeAt(t time.Time) map[string]State {
	out := map[string]State{}
	for p := range j.segs {
		st := j.At(p, t)
		if !st.Gone() {
			out[p] = st
		}
	}
	return out
}

// Deleted is a path that existed and was certainly gone at the asked time.
type Deleted struct {
	Path string
	Last Content   // the last content it had
	At   time.Time // when the deletion (or rename away) completed
}

// DeletedBefore returns paths that held content at some time before t and certainly did not exist at t.
func (j *Journal) DeletedBefore(t time.Time) []Deleted {
	var out []Deleted
	for _, p := range j.Paths() {
		if !j.At(p, t).Gone() {
			continue
		}
		var last *seg
		var gone time.Time
		for _, s := range j.segs[p] {
			if s.From.After(t) {
				break
			}
			if s.C != nil {
				last = s
				gone = s.To
			}
		}
		if last != nil {
			out = append(out, Deleted{Path: p, Last: *last.C, At: gone})
		}
	}
	return out
}

// Known reports whether sha was ever a content of path p.
func (j *Journal) Known(p, sha string) bool {
	for _, s := range j.segs[p] {
		if s.C != nil && s.C.SHA256 == sha {
			return true
		}
	}
	return false
}

// RenamedTo returns the names the content that sat at path p at time from is at after the renames the
// journal records in (from, t]: it follows chains of renames, and a folder rename moves the files under
// it. p itself is not returned, and a failed rename moves nothing. The result is empty if that content
// was never renamed away. Only names are tracked, not whether a file still lives there: callers compare
// content.
//
// from must be when the content was last seen at p: the start of the run whose snapshot held it (the
// ledger's seen_from; its last_seen, the run's end, only when that is missing), not the start of the
// journal. A Word-style save renames the old file away and writes the new content at p; following p from
// the start would follow the old file and miss the later rename of the new content. Starting at the
// time the content was last seen is by path and time, so it needs no content record for each rename.
func (j *Journal) RenamedTo(p string, from, t time.Time) []string {
	failed := map[int64]bool{}
	for _, r := range j.Recs {
		if r.Op == OpDone && r.Err != "" {
			failed[r.Ref] = true
		}
	}
	names := []string{p}
	for _, r := range j.Recs {
		if r.Op != OpRename || !r.T.After(from) || r.T.After(t) || failed[r.Seq] {
			continue
		}
		for i, n := range names {
			switch {
			case !r.Dir && n == r.Path:
				names[i] = r.To
			case r.Dir && strings.HasPrefix(n, r.Path+"/"):
				names[i] = r.To + n[len(r.Path):]
			}
		}
	}
	var out []string
	seen := map[string]bool{p: true}
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// Reason says why a path could not be read.
type Reason struct {
	Kind string    `json:"kind"` // exclusive, range, deny_read
	Path string    `json:"path"` // the locked file or the denied file or folder
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Unreadable returns the reasons path p could not be read by another process at some time in [t1, t2]:
// an exclusive or byte-range holder on it, or a deny-read ACL on it or a folder above it.
func (j *Journal) Unreadable(p string, t1, t2 time.Time) []Reason {
	var out []Reason
	for _, h := range j.locks {
		if h.Path == p && (h.Kind == LockExclusive || h.Kind == LockRange) && h.overlaps(t1, t2) {
			out = append(out, Reason{Kind: h.Kind, Path: h.Path, From: h.From, To: h.To})
		}
	}
	for _, h := range j.denies {
		if !h.overlaps(t1, t2) {
			continue
		}
		if h.Path == p || (h.Dir && strings.HasPrefix(p, h.Path+"/")) {
			out = append(out, Reason{Kind: "deny_read", Path: h.Path, From: h.From, To: h.To})
		}
	}
	return out
}

// Locks returns every lock interval.
func (j *Journal) Locks() []Hold { return append([]Hold(nil), j.locks...) }

// Denies returns every deny-ACL interval.
func (j *Journal) Denies() []Hold { return append([]Hold(nil), j.denies...) }

// Open returns holders and denies still open at the end of the journal.
func (j *Journal) Open() []Hold {
	var out []Hold
	for _, h := range append(j.Locks(), j.Denies()...) {
		if h.To.IsZero() {
			out = append(out, h)
		}
	}
	return out
}
