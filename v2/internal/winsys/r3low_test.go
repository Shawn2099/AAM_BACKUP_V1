package winsys

import (
	"context"
	"testing"
	"time"
)

func TestR3_10_ListSkipsUnparsableForeignEntry(t *testing.T) {
	other := "{AAAAAAAA-0000-4E5F-8A9B-0123456789AB}"
	good := `{"id":"` + tID + `","volume":"` + jsonEsc(tVol) + `","device":"d0","created":"2026-12-03T11:00:00.0000000Z"}`
	badID := `{"id":"not-a-guid","volume":"X:\\","device":"d1","created":"2026-12-03T11:00:00.0000000Z"}`
	badDate := `{"id":"` + other + `","volume":"X:\\","device":"d2","created":"garbage"}`
	out := `AAMJSON:{"items":[` + badID + `,` + good + `,` + badDate + `],"err":null}`
	v := VSS{PowerShell: func(context.Context, string, []string, time.Duration) ToolResult { return ok(out) }}
	list, err := v.ListSnapshots(context.Background())
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if len(list) != 2 || list[0].DevicePath != "d0" || list[1].DevicePath != "d2" || !list[1].CreatedAt.IsZero() {
		t.Fatalf("list %+v", list)
	}
	if ex, err := v.SnapshotExists(context.Background(), other); err != nil || !ex {
		t.Fatalf("bad-date entry must still exist: %v %v", ex, err)
	}
	if ex, err := v.SnapshotExists(context.Background(), tID); err != nil || !ex {
		t.Fatalf("exists %v err %v", ex, err)
	}
}

func TestR3_11_BootIDStableAcrossJitter(t *testing.T) {
	boot := time.Date(2026, 12, 1, 8, 0, 3, 0, time.UTC)
	up := 90 * time.Hour
	a := bootTimeAt(boot.Add(up), up)
	b := bootTimeAt(boot.Add(up+1200*time.Millisecond), up)
	if formatBootID(a) != formatBootID(b) {
		t.Fatalf("%s != %s", formatBootID(a), formatBootID(b))
	}
}
