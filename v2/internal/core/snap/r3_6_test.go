package snap

import (
	"context"
	"strings"
	"testing"
)

// R3-6: after a database restore, shadow copies whose ledger rows are gone are reported and never deleted.
func TestR3_6_UnledgeredReportedNeverDeleted(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	l, err := e.m.Acquire(ctx, src) // ledgered, still active
	if err != nil {
		t.Fatal(err)
	}
	lost, err := e.fake.CreateSnapshot(ctx, vGUID) // made by us, but its ledger row was lost with the restore
	if err != nil {
		t.Fatal(err)
	}
	foreign := e.fake.AddForeign(vGUID)
	calls := len(e.fake.Calls)

	un, err := e.m.Unledgered(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, s := range un {
		got[strings.ToUpper(s.ID)] = true
	}
	if len(un) != 2 || !got[strings.ToUpper(lost.ID)] || !got[strings.ToUpper(foreign.ID)] || got[strings.ToUpper(l.Snapshot.ID)] {
		t.Fatalf("unledgered %+v", un)
	}
	for _, c := range e.fake.Calls[calls:] {
		if strings.HasPrefix(c, "delete") {
			t.Fatalf("report deleted something: %v", e.fake.Calls[calls:])
		}
	}
	if n := len(e.fake.Listed()); n != 3 {
		t.Fatalf("listed %d", n)
	}
	// A cleanup sweep still touches only ledger IDs.
	if _, err := e.m.CleanLeftovers(ctx); err != nil {
		t.Fatal(err)
	}
	have := strings.ToUpper(strings.Join(e.fake.Listed(), " "))
	if !strings.Contains(have, strings.ToUpper(lost.ID)) || !strings.Contains(have, strings.ToUpper(foreign.ID)) {
		t.Fatalf("unledgered snapshot removed: %v", have)
	}
}
