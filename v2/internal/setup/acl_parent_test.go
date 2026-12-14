package setup

import (
	"context"
	"testing"
	"time"
)

type parentACLFake struct {
	WinOps   // nil: ApplyParentACL must only use the two methods below
	can      bool
	applied  [][]string
	limitGot time.Duration
}

func (f *parentACLFake) SystemCanCreateFolders(string) (bool, error) { return f.can, nil }
func (f *parentACLFake) ApplyACLLimit(_ context.Context, a [][]string, l time.Duration) error {
	f.applied, f.limitGot = append(f.applied, a...), l
	return nil
}

// A source under a drive root where SYSTEM already may create folders: no icacls call at all (it re-walked
// the whole drive and timed out on the trial box, 2026-12-14). When the right is missing: the grant runs with
// the long limit.
func TestApplyParentACLSkipsWhenSystemMayCreate(t *testing.T) {
	f := &parentACLFake{can: true}
	if err := ApplyParentACL(context.Background(), f, `E:\v2trial_source`); err != nil {
		t.Fatal(err)
	}
	if len(f.applied) != 0 {
		t.Fatalf("grant ran although SYSTEM may create folders: %v", f.applied)
	}
	f = &parentACLFake{can: false}
	if err := ApplyParentACL(context.Background(), f, `E:\v2trial_source`); err != nil {
		t.Fatal(err)
	}
	if len(f.applied) != 1 || f.applied[0][0] != `E:\` || f.limitGot != parentACLLimit {
		t.Fatalf("grant: %v limit %v", f.applied, f.limitGot)
	}
}
