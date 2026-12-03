package snap

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// callIndex returns the position of the first call equal to c, or -1.
func (e *env) callIndex(c string) int {
	for i, x := range e.fake.Calls {
		if x == c {
			return i
		}
	}
	return -1
}

// The read path goes through the snapshot's name, for a whole-drive root and for a folder alike; the name
// is removed before the snapshot is deleted, and the row is closed last.
func TestAliasReadPathAndRelease(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ src, rel string }{{`E:\`, ""}, {src, "Accounts"}} {
		e := newEnv(t)
		e.fake.Aliased = true
		l, err := e.m.Acquire(ctx, c.src)
		if err != nil || l.FromDrive {
			t.Fatalf("Acquire(%s) = (%+v, %v)", c.src, l, err)
		}
		want := `\\?\AAMSNAP_` + strings.Trim(l.Snapshot.ID, "{}") + `\` + c.rel
		if l.ReadPath != want {
			t.Fatalf("ReadPath = %q, want %q", l.ReadPath, want)
		}
		if ids := e.fake.AliasedIDs(); len(ids) != 1 || ids[0] != l.Snapshot.ID {
			t.Fatalf("names = %v", ids)
		}
		if err := l.Release(ctx); err != nil {
			t.Fatal(err)
		}
		un, del := e.callIndex("unalias "+l.Snapshot.ID), e.callIndex("delete "+l.Snapshot.ID)
		if un < 0 || del < 0 || un > del {
			t.Fatalf("unalias at %d, delete at %d: the name must go first (calls %v)", un, del, e.fake.Calls)
		}
		if ids := e.fake.AliasedIDs(); len(ids) != 0 {
			t.Fatalf("names left after Release: %v", ids)
		}
		if r := e.rows(t); states(r) != "deleted" {
			t.Fatalf("rows = %+v", r)
		}
	}
}

// A name that cannot be made makes the attempt fail: the snapshot is deleted (it would be unreadable at a
// root), one retry follows, then the run reads the drive.
func TestAliasFailureIsAFailedAttempt(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.fake.Aliased = true
	e.fake.AliasErrs = []error{errors.New("access denied"), errors.New("access denied")}
	l, err := e.m.Acquire(ctx, `E:\`)
	if err != nil || !l.FromDrive || len(l.Attempts) != 2 || l.ReadPath != `E:\` {
		t.Fatalf("Acquire = (%+v, %v)", l, err)
	}
	if listed := e.fake.Listed(); len(listed) != 0 {
		t.Fatalf("snapshots left: %v", listed)
	}
	if r := e.rows(t); states(r) != "deleted,deleted" {
		t.Fatalf("rows = %+v", r)
	}
}

// A name that cannot be removed keeps the snapshot and its open row; the startup cleanup removes both by
// the recorded ID and device path later.
func TestUnaliasFailureKeepsSnapshotAndRow(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.fake.Aliased = true
	l, _ := e.m.Acquire(ctx, `E:\`)
	e.fake.UnaliasErrs = []error{errors.New("busy")}
	if err := l.Release(ctx); err == nil {
		t.Fatal("Release ignored the failed name removal")
	}
	if e.callIndex("delete "+l.Snapshot.ID) >= 0 {
		t.Fatal("snapshot deleted while its name remained")
	}
	if open, _ := e.led.OpenSnapshots(ctx); len(open) != 1 || open[0].DevicePath != l.Snapshot.DevicePath {
		t.Fatalf("open rows = %+v", open)
	}
	// A new process: a fresh manager over the same ledger and Windows.
	m2 := &Manager{VSS: e.fake, Ledger: e.led, Now: e.clk.now}
	rep, err := m2.CleanLeftovers(ctx)
	if err != nil || len(rep.Deleted) != 1 {
		t.Fatalf("CleanLeftovers = (%+v, %v)", rep, err)
	}
	if ids := e.fake.AliasedIDs(); len(ids) != 0 {
		t.Fatalf("names left: %v", ids)
	}
	if listed := e.fake.Listed(); len(listed) != 0 {
		t.Fatalf("snapshots left: %v", listed)
	}
}
