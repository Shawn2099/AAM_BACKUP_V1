package web

import (
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/store"
)

// The source panel shows a file count and a size only from what the newest good backup stored.
func TestFolderCount(t *testing.T) {
	at := time.Date(2026, 11, 17, 20, 0, 0, 0, time.UTC)
	n := func(v int64) *int64 { return &v }
	run := store.Run{Job: "backup", Target: "nas", FY: "FY26-27", Status: string(status.Success), StartedAt: &at,
		DestFiles: n(14800), FilesTransferred: n(30), FilesDeleted: n(10), DetailJSON: `{"dest_size":{"bytes":2147483648}}`}
	sc := scope{fy: "FY26-27"}
	facts := []destFacts{{Target: "nas"}}
	got := folderCount(sc, facts, []store.Run{run})
	if want := "14,820 files · 2.0 GiB"; got != want {
		t.Errorf("with a size: %q, want %q", got, want)
	}
	run.DetailJSON = "{}"
	if got := folderCount(sc, facts, []store.Run{run}); got != "14,820 files" {
		t.Errorf("without a size: %q", got)
	}
	run.DestFiles = nil
	if got := folderCount(sc, facts, []store.Run{run}); got != "" {
		t.Errorf("without a count: %q", got)
	}
}
