//go:build sim

package judge

import (
	"strings"
	"testing"

	"aam/internal/sim/journal"
)

// P158: a file held open under an exclusive lock across the run, written in place, may be stale even in a
// snapshot. An earlier known version there is a pass that stays visible; everything else still fails.
func TestHeldOpenStaleP158(t *testing.T) {
	const p = "FY26-27/Tally/Data/10000/Company.900"
	// Lock records are facts, not intents: they take no done record.
	raw := func(b *jb, r journal.Rec, min int) {
		r.T = at(min)
		r.Seq = int64(len(b.recs) + 1)
		b.recs = append(b.recs, r)
	}
	lock := func(b *jb, min int) {
		raw(b, journal.Rec{Op: journal.OpLock, Path: p, Kind: journal.LockExclusive, Handle: "h1"}, min)
	}
	unlock := func(b *jb, min int) { raw(b, journal.Rec{Op: journal.OpUnlock, Handle: "h1"}, min) }
	str := func(s string) *string { return &s }
	cases := []struct {
		name      string
		build     func(b *jb)
		dest      *string // nil: file missing
		ledgerSHA string
		wantFail  bool
		wantStale int
	}{
		{"open across run, earlier sha", func(b *jb) {
			b.write(p, "v1", 0)
			lock(b, 10)
			b.write(p, "v2", 150)
		}, str("v1"), "", false, 1},
		{"open across run, ledger sha only", func(b *jb) {
			lock(b, 10)
			b.write(p, "v2", 150)
		}, str("old"), journal.Hash([]byte("old")), false, 1},
		{"open across run, unknown content", func(b *jb) {
			b.write(p, "v1", 0)
			lock(b, 10)
			b.write(p, "v2", 150)
		}, str("garbage"), "", true, 0},
		{"lock released before run, stale content", func(b *jb) {
			b.write(p, "v1", 0)
			lock(b, 10)
			b.write(p, "v2", 150)
			unlock(b, 160)
		}, str("v1"), "", true, 0},
		{"open across run, file missing", func(b *jb) {
			b.write(p, "v1", 0)
			lock(b, 10)
			b.write(p, "v2", 150)
		}, nil, "", true, 0},
		{"not locked, stale content", func(b *jb) {
			b.write(p, "v1", 0)
			b.write(p, "v2", 150)
		}, str("v1"), "", true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := &jb{}
			c.build(b)
			dest := t.TempDir()
			if c.dest != nil {
				put(t, dest, p, *c.dest)
			}
			led := &Ledger{}
			if c.ledgerSHA != "" {
				led.Entries = append(led.Entries, LedgerEntry{Path: p, SHA256: c.ledgerSHA, FirstSeen: at(50), LastSeen: at(60)})
			}
			r, _, err := Judge(Options{Journal: b.journal(t), Dest: dest, Start: at(200), End: at(210), Ledger: led})
			if err != nil {
				t.Fatal(err)
			}
			mc := r.Check(MainCopy)
			if (mc.Status == Fail) != c.wantFail || mc.StaleOpen != c.wantStale {
				t.Fatalf("main_copy %s stale %d, want fail=%v stale=%d\n%s", mc.Status, mc.StaleOpen, c.wantFail, c.wantStale, r.Summary())
			}
			if c.wantStale > 0 && !strings.Contains(r.Summary(), "stale_open_p158") {
				t.Fatalf("stale_open_p158 not visible:\n%s", r.Summary())
			}
		})
	}
}
