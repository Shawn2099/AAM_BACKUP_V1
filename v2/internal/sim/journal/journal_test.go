//go:build sim

package journal

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

// build writes records through a Writer (intent, then done one second later) and loads them back.
func build(t *testing.T, steps func(w *Writer)) *Journal {
	t.Helper()
	p := filepath.Join(t.TempDir(), "j.jsonl")
	w, err := Create(p)
	if err != nil {
		t.Fatal(err)
	}
	steps(w)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	j, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func act(w *Writer, r Rec, min int, errText string) {
	r.T = at(min)
	seq, _ := w.AppendSync(r)
	_, _ = w.Append(Rec{Op: OpDone, Ref: seq, T: at(min).Add(time.Second), Err: errText})
}

func TestVersionsAndDeletions(t *testing.T) {
	j := build(t, func(w *Writer) {
		act(w, Rec{Op: OpWrite, Path: "FY26-27/A/a.pdf", SHA256: "v1", Size: 1}, 0, "")
		act(w, Rec{Op: OpWrite, Path: "FY26-27/A/a.pdf", SHA256: "v2", Size: 2}, 10, "")
		act(w, Rec{Op: OpWrite, Path: "FY26-27/A/b.pdf", SHA256: "b1", Size: 1}, 0, "")
		act(w, Rec{Op: OpDelete, Path: "FY26-27/A/b.pdf"}, 20, "")
		act(w, Rec{Op: OpWrite, Path: "FY26-27/B/c.pdf", SHA256: "c1", Size: 1}, 0, "")
		act(w, Rec{Op: OpRename, Path: "FY26-27/B", To: "FY26-27/B old", Dir: true}, 30, "")
	})
	if st := j.At("FY26-27/A/a.pdf", at(5)); !st.Stable() || st.Versions[0].SHA256 != "v1" {
		t.Fatalf("a at 5 = %+v", st)
	}
	if st := j.Between("FY26-27/A/a.pdf", at(5), at(15)); len(st.Versions) != 2 || st.Absent {
		t.Fatalf("a in 5..15 = %+v", st)
	}
	// During the second of the change both contents are possible.
	if st := j.At("FY26-27/A/a.pdf", at(10).Add(500*time.Millisecond)); len(st.Versions) != 2 {
		t.Fatalf("a mid-change = %+v", st)
	}
	if st := j.At("FY26-27/A/b.pdf", at(25)); !st.Gone() {
		t.Fatalf("b after delete = %+v", st)
	}
	if st := j.At("FY26-27/A/a.pdf", at(-1)); !st.Gone() {
		t.Fatalf("a before creation = %+v", st)
	}
	if st := j.At("FY26-27/B old/c.pdf", at(31)); !st.Stable() || st.Versions[0].SHA256 != "c1" {
		t.Fatalf("renamed folder content = %+v", st)
	}
	del := j.DeletedBefore(at(40))
	if len(del) != 2 || del[0].Path != "FY26-27/A/b.pdf" || del[1].Path != "FY26-27/B/c.pdf" || del[1].Last.SHA256 != "c1" {
		t.Fatalf("deleted = %+v", del)
	}
	tree := j.TreeAt(at(40))
	if len(tree) != 2 {
		t.Fatalf("tree at 40 = %v", tree)
	}
	if !j.Known("FY26-27/A/a.pdf", "v1") || j.Known("FY26-27/A/a.pdf", "b1") {
		t.Fatal("Known")
	}
}

func TestIntentWithoutDoneAndFailures(t *testing.T) {
	j := build(t, func(w *Writer) {
		act(w, Rec{Op: OpWrite, Path: "x", SHA256: "x1", Size: 1}, 0, "")
		_, _ = w.AppendSync(Rec{Op: OpWrite, Path: "x", SHA256: "x2", Size: 1, T: at(10)}) // killed before done
		act(w, Rec{Op: OpWrite, Path: "y", SHA256: "y1", Size: 1}, 0, "")
		act(w, Rec{Op: OpWrite, Path: "y", SHA256: "y2", Size: 1, Kind: "inplace"}, 10, "disk full")
		act(w, Rec{Op: OpWrite, Path: "z", SHA256: "z1", Size: 1}, 0, "")
		act(w, Rec{Op: OpDelete, Path: "z"}, 10, "access denied")
	})
	if st := j.At("x", at(100)); len(st.Versions) != 2 {
		t.Fatalf("x after an intent without done = %+v (want both versions possible)", st)
	}
	if st := j.At("y", at(100)); !st.Unknown {
		t.Fatalf("y after a failed write = %+v (want unknown)", st)
	}
	if st := j.At("z", at(100)); !st.Stable() || st.Versions[0].SHA256 != "z1" {
		t.Fatalf("z after a failed delete = %+v", st)
	}
}

func TestUnreadable(t *testing.T) {
	j := build(t, func(w *Writer) {
		act(w, Rec{Op: OpWrite, Path: "Y/T/c.900", SHA256: "t", Size: 1}, 0, "")
		_, _ = w.Append(Rec{Op: OpLock, Path: "Y/T/c.900", Kind: LockExclusive, Handle: "h1", T: at(10)})
		_, _ = w.Append(Rec{Op: OpUnlock, Path: "Y/T/c.900", Handle: "h1", T: at(20)})
		_, _ = w.Append(Rec{Op: OpLock, Path: "Y/T/c.900", Kind: LockShareRead, Handle: "h2", T: at(30)})
		_, _ = w.Append(Rec{Op: OpDeny, Path: "Y/Secret", Dir: true, Handle: "d1", T: at(40)})
	})
	if r := j.Unreadable("Y/T/c.900", at(12), at(13)); len(r) != 1 || r[0].Kind != LockExclusive {
		t.Fatalf("exclusive = %+v", r)
	}
	if r := j.Unreadable("Y/T/c.900", at(31), at(35)); len(r) != 0 {
		t.Fatalf("share-read holder must not make it unreadable: %+v", r)
	}
	if r := j.Unreadable("Y/Secret/sub/f.pdf", at(50), at(60)); len(r) != 1 || r[0].Kind != "deny_read" {
		t.Fatalf("denied folder = %+v", r)
	}
	if r := j.Unreadable("Y/Secretary/f.pdf", at(50), at(60)); len(r) != 0 {
		t.Fatalf("prefix must be a whole folder: %+v", r)
	}
	if open := j.Open(); len(open) != 2 {
		t.Fatalf("open holds = %+v", open)
	}
}

func TestRenamedTo(t *testing.T) {
	j := build(t, func(w *Writer) {
		act(w, Rec{Op: OpWrite, Path: "A/x.pdf", SHA256: "s1", Size: 1}, 0, "")
		act(w, Rec{Op: OpRename, Path: "A/x.pdf", To: "A/y.pdf"}, 10, "")
		act(w, Rec{Op: OpRename, Path: "A", To: "B", Dir: true}, 20, "")
		act(w, Rec{Op: OpRename, Path: "B/y.pdf", To: "B/z.pdf"}, 30, "boom")
		act(w, Rec{Op: OpRename, Path: "B/y.pdf", To: "B/w.pdf"}, 40, "")
	})
	cases := []struct {
		min  int
		want string
	}{{5, ""}, {15, "A/y.pdf"}, {25, "B/y.pdf"}, {35, "B/y.pdf"}, {45, "B/w.pdf"}}
	for _, c := range cases {
		got := j.RenamedTo("A/x.pdf", at(0), at(c.min))
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || got[0] != c.want) {
			t.Errorf("min %d: %v, want %q", c.min, got, c.want)
		}
	}
}

// The Word-style save seen in the lane triage (2.0.3 L00 day 3): the old file is renamed to a temp name,
// the new content is written at the original path, and staff later rename that path. The new content is
// what the ledger saw last, so its rename must be found from the ledger's last_seen on.
func TestRenamedToWordSave(t *testing.T) {
	j := build(t, func(w *Writer) {
		act(w, Rec{Op: OpWrite, Path: "A/x.xlsx", SHA256: "old", Size: 1}, 0, "")
		act(w, Rec{Op: OpRename, Path: "A/x.xlsx", To: "A/~WRL1.tmp"}, 10, "")
		act(w, Rec{Op: OpWrite, Path: "A/x.xlsx", SHA256: "new", Size: 1}, 11, "")
		act(w, Rec{Op: OpRename, Path: "A/x.xlsx", To: "A/y.xlsx"}, 30, "")
	})
	if got := j.RenamedTo("A/x.xlsx", at(20), at(40)); len(got) != 1 || got[0] != "A/y.xlsx" {
		t.Errorf("new content seen at 20: %v, want [A/y.xlsx]", got)
	}
	if got := j.RenamedTo("A/x.xlsx", at(5), at(40)); len(got) != 1 || got[0] != "A/~WRL1.tmp" {
		t.Errorf("old content seen at 5: %v, want [A/~WRL1.tmp]", got)
	}
	if got := j.RenamedTo("A/x.xlsx", at(35), at(40)); len(got) != 0 {
		t.Errorf("seen after the rename: %v, want none", got)
	}
}

func TestTornLineAndResume(t *testing.T) {
	p := filepath.Join(t.TempDir(), "j.jsonl")
	w, _ := Create(p)
	act(w, Rec{Op: OpWrite, Path: "a", SHA256: "a1", Size: 1}, 0, "")
	_ = w.Close()
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"seq":3,"t":"2026-12-07T09:`) // killed mid-line
	_ = f.Close()
	j, err := Load(p)
	if err != nil || !j.Torn || len(j.Recs) != 2 {
		t.Fatalf("torn load: %v torn=%v recs=%d", err, j != nil && j.Torn, len(j.Recs))
	}
	w2, err := Create(p)
	if err != nil {
		t.Fatal(err)
	}
	seq, _ := w2.Append(Rec{Op: OpNote, T: at(5), Note: "resumed"})
	_ = w2.Close()
	if seq != 3 {
		t.Fatalf("resumed seq = %d, want 3", seq)
	}
	j2, err := Load(p)
	if err != nil || len(j2.Recs) != 3 {
		t.Fatalf("after resume: %v, %d recs", err, len(j2.Recs))
	}
}
