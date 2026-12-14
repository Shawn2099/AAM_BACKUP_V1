//go:build windows

package app

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"aam/internal/testsupport"
)

// mrHoldFile opens the file with no sharing, as a program that has a document open does: any other open fails with a
// sharing violation. The returned function closes it again (safe to call twice).
func mrHoldFile(t *testing.T, path string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("hold %s: %v", path, err)
	}
	done := false
	return func() {
		if !done {
			done = true
			_ = syscall.CloseHandle(h)
		}
	}
}

// LCK-01: a file is in use (for example a ledger left open on a PC) and cannot be copied three nights in a row. The
// person closes the program that holds it. The next backup copies the file, closes the notice and sends Fixed.
func TestManualFilesInUseReleased(t *testing.T) {
	w := newMR(t, mrOpts{})
	// The file is really held by another program: the product probes the source file before it skips it.
	release := mrHoldFile(t, filepath.Join(w.env.SourceDir, "FY26-27", "a.txt"))
	defer release()
	locked := []map[string]any{
		{"time": "2026-11-28T18:00:01+05:30", "level": "error", "object": "a.txt", "objectType": "*local.Object",
			"msg": "Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process."},
		{"time": "2026-11-28T18:00:02+05:30", "level": "notice", "msg": "stats",
			"stats": map[string]any{"bytes": 0, "transfers": 0, "errors": 1, "checks": 1}},
	}
	// The rerun after the skip (it has --exclude-from) is clean, as with a real locked file; the first copy of the
	// year folder fails on the locked file every night.
	clean := testsupport.Rule{Cmd: "sync", ArgsContain: []string{"FY26-27", "--exclude-from"}, Exit: 0, Log: []map[string]any{
		{"time": "2026-11-28T18:00:03+05:30", "level": "notice", "msg": "Transferred",
			"stats": map[string]any{"bytes": 0, "transfers": 0, "errors": 0}}}}
	w.rclone(clean, testsupport.Rule{Cmd: "sync", ArgsContain: []string{"FY26-27"}, Exit: 1, Log: locked})
	for n := 1; n <= 3; n++ {
		w.night()
		w.idle()
		if r := w.last("FY26-27"); r.Status != "SKIPPED_FILES" {
			t.Fatalf("night %d: %s", n, w.dump())
		}
		if got := len(w.open("AAM-LCK-01")); got != map[int]int{1: 0, 2: 0, 3: 1}[n] {
			t.Fatalf("night %d: %d open AAM-LCK-01", n, got)
		}
	}
	if len(w.mails("did not back up some files")) != 1 || !strings.Contains(w.page(), "did not back up some files for 3 or more nights") {
		t.Fatalf("no mail or notice after 3 nights: %v", w.subjects())
	}
	// The person closes the program. Nothing else to press.
	release()
	w.rclone()
	w.night()
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("night 4: %s", w.dump())
	}
	if len(w.open("AAM-LCK-01")) != 0 || len(w.fixed()) != 1 || strings.Contains(w.page(), "did not back up some files for 3 or more nights") {
		t.Fatalf("notice still open or no Fixed mail: %v", w.subjects())
	}
}
