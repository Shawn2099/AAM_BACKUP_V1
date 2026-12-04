//go:build windows

package winsys

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// lockRange opens p as another program would (shared for read, write and delete) and locks n bytes from off,
// exclusively or shared. The handle stays open until the test ends.
func lockRange(t *testing.T, p string, off, n uint32, exclusive bool) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(h) })
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	ov := &windows.Overlapped{Offset: off}
	if err := windows.LockFileEx(h, flags, 0, n, 0, ov); err != nil {
		t.Fatal(err)
	}
}

// #53: the lock test sees an exclusive lock anywhere inside the file, and only that.
func TestRangeLocked(t *testing.T) {
	cases := []struct {
		name string
		size int
		lock func(t *testing.T, p string)
		want bool
	}{
		{"no lock", 4000, func(*testing.T, string) {}, false},
		{"exclusive at byte 0", 4000, func(t *testing.T, p string) { lockRange(t, p, 0, 1, true) }, true},
		{"exclusive 1000 to 2000 (Tally style)", 4000, func(t *testing.T, p string) { lockRange(t, p, 1000, 1000, true) }, true},
		{"exclusive on the last byte", 4000, func(t *testing.T, p string) { lockRange(t, p, 3999, 1, true) }, true},
		{"shared lock of another program", 4000, func(t *testing.T, p string) { lockRange(t, p, 1000, 1000, false) }, false},
		{"exclusive past the end of the file", 4000, func(t *testing.T, p string) { lockRange(t, p, 1<<20, 1, true) }, false},
		{"empty file", 0, func(*testing.T, string) {}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "data.900")
			if err := os.WriteFile(p, make([]byte, c.size), 0o644); err != nil {
				t.Fatal(err)
			}
			c.lock(t, p)
			f, err := os.Open(p)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			got, err := RangeLocked(f)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("RangeLocked = %v, want %v", got, c.want)
			}
			// The test's own shared lock is released: a second call answers the same.
			if again, _ := RangeLocked(f); again != got {
				t.Fatalf("second call = %v, first %v", again, got)
			}
		})
	}
}
