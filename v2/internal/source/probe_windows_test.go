//go:build windows

package source

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// #53: a database program (Tally) keeps the file open for sharing and locks a byte range that does not start at
// byte 0. The probe must read that file as unreadable; with no lock, or a shared one, it stays readable.
func TestProbeReadableByteRangeLock(t *testing.T) {
	lock := func(t *testing.T, p string, off, n uint32, exclusive bool) {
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
		if err := windows.LockFileEx(h, flags, 0, n, 0, &windows.Overlapped{Offset: off}); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		lock func(t *testing.T, p string)
		want bool
	}{
		{"no lock", func(*testing.T, string) {}, true},
		{"exclusive lock on bytes 1000 to 2000", func(t *testing.T, p string) { lock(t, p, 1000, 1000, true) }, false},
		{"exclusive lock at byte 0", func(t *testing.T, p string) { lock(t, p, 0, 10, true) }, false},
		{"shared lock on bytes 1000 to 2000", func(t *testing.T, p string) { lock(t, p, 1000, 1000, false) }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			p := filepath.Join(root, "Tally", "data.900")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, make([]byte, 4000), 0o644); err != nil {
				t.Fatal(err)
			}
			c.lock(t, p)
			if got, detail := ProbeReadable(root, "Tally/data.900", false); got != c.want {
				t.Fatalf("ProbeReadable = %v (%s), want %v", got, detail, c.want)
			}
		})
	}
}
