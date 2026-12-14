package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"aam/internal/core/snap"
	"aam/internal/store"
	"aam/internal/winsys"
)

// R3-6: after a database restore the startup check logs one WARN naming shadow copies that are in no
// ledger row, and deletes nothing.
func TestR3_6_WarnUnledgeredAfterRestore(t *testing.T) {
	ctx := context.Background()
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	const vol = `\\?\Volume{11111111-2222-3333-4444-555555555555}\`
	fake := &winsys.FakeSnapshots{Now: time.Now}
	lost := fake.AddForeign(vol) // stands for a snapshot whose ledger row was lost with the restore
	m := &snap.Manager{VSS: fake, Ledger: db, Now: time.Now}

	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	warnUnledgered(ctx, log, m)

	out := buf.String()
	if strings.Count(out, "level=WARN") != 1 || !strings.Contains(strings.ToUpper(out), strings.ToUpper(lost.ID)) {
		t.Fatalf("log: %s", out)
	}
	for _, c := range fake.Calls {
		if strings.HasPrefix(c, "delete") {
			t.Fatalf("deleted: %v", fake.Calls)
		}
	}
	if len(fake.Listed()) != 1 {
		t.Fatalf("listed %v", fake.Listed())
	}
}
