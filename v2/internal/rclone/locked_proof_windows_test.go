//go:build windows

package rclone

// Proof of what happens to open, locked and permission-denied source files (scenarios J01-J09).
// Real rclone, the product's own transfer argv, log scanner and classifier; only the destination
// is a local folder. Gated by AAM_TEST_RCLONE (path to rclone.exe v1.76.0).

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func proofWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func proofRead(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "<absent>"
	}
	return string(b)
}

func proofOpen(t *testing.T, p string, share uint32) syscall.Handle {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, share, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.CloseHandle(h) })
	return h
}

// proofRangeLock locks the bytes of an openly shared file, as database programs do.
func proofRangeLock(t *testing.T, p string) {
	t.Helper()
	h := proofOpen(t, p, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE)
	lock := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	var ov syscall.Overlapped
	const exclusiveFailImmediately = 3
	if r, _, err := lock.Call(uintptr(h), exclusiveFailImmediately, 0, 0xffffffff, 0, uintptr(unsafe.Pointer(&ov))); r == 0 {
		t.Fatal(err)
	}
}

func proofDeny(t *testing.T, p, right string) {
	t.Helper()
	// *S-1-1-0 is Everyone, independent of the Windows display language.
	if out, err := exec.Command("icacls", p, "/deny", "*S-1-1-0:("+right+")").CombinedOutput(); err != nil {
		t.Fatalf("icacls deny: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("icacls", p, "/remove:d", "*S-1-1-0").Run() })
}

type proofRun struct {
	outcome Outcome
	summary Summary
	exit    int
}

func proofSync(t *testing.T, exe string, kind Kind, src, dst, work string) proofRun {
	t.Helper()
	runDir := filepath.Join(work, "run")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := TransferArgs{Kind: kind, Mode: "SYNC", Src: src, Remote: dst, RunDir: runDir, MaxDelete: 100, MaxDuration: 5 * time.Minute}
	if kind == KindSMB {
		a.BackupDir = filepath.Join(work, "versions")
	}
	args, err := BuildTransfer(a)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "RCLONE_CONFIG="+filepath.Join(work, "none.conf"))
	exit := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatal(err)
		}
		exit = ee.ExitCode()
	}
	f, err := os.Open(LogPath(runDir, "transfer"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := NewScanner(nil)
	lines := bufio.NewScanner(f)
	lines.Buffer(make([]byte, 1<<20), 1<<20)
	for lines.Scan() {
		l := ParseLine(lines.Bytes())
		if l.Level == "error" || l.Level == "critical" {
			t.Logf("rclone: %s %q: %s", l.Level, l.Object, l.Msg)
		}
		sc.Feed(l)
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	sum, stats := sc.Finish()
	out := Classify(ClassifyInput{R: Result{Exit: exit, Summary: sum, Stats: stats}})
	t.Logf("exit %d -> status %s %s %s (row %s), locked paths %v", exit, out.Status, out.Reason, out.Fault, out.Row, sum.LockedPaths)
	return proofRun{outcome: out, summary: sum, exit: exit}
}

func TestProofLockedAndDeniedSourceFiles(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("needs real rclone v1.76.0: set AAM_TEST_RCLONE to its rclone.exe path")
	}
	cases := []struct {
		name string
		// trouble is applied after the first good backup and the day's edits.
		trouble    func(t *testing.T, src string)
		wantStatus string
		heldCopied bool // the open or denied file reaches the copy anyway
	}{
		{"open_but_shared", func(t *testing.T, src string) {
			share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE)
			proofOpen(t, filepath.Join(src, "work", "held.txt"), share)
			proofOpen(t, filepath.Join(src, "work", "new_held.txt"), share)
		}, "SUCCESS", true},
		{"opened_exclusively", func(t *testing.T, src string) {
			proofOpen(t, filepath.Join(src, "work", "held.txt"), 0)
			proofOpen(t, filepath.Join(src, "work", "new_held.txt"), 0)
		}, "LOCKED_FILES", false},
		{"byte_range_locked", func(t *testing.T, src string) {
			proofRangeLock(t, filepath.Join(src, "work", "held.txt"))
			proofRangeLock(t, filepath.Join(src, "work", "new_held.txt"))
		}, "LOCKED_FILES", false},
		{"file_read_denied", func(t *testing.T, src string) {
			proofDeny(t, filepath.Join(src, "work", "held.txt"), "RD")
			proofDeny(t, filepath.Join(src, "work", "new_held.txt"), "RD")
		}, "PARTIAL", false},
		{"folder_listing_denied", func(t *testing.T, src string) {
			proofDeny(t, filepath.Join(src, "work"), "RD")
		}, "PARTIAL", false},
	}
	for _, kind := range []Kind{KindSMB, KindGCS} {
		for _, c := range cases {
			t.Run(string(kind)+"/"+c.name, func(t *testing.T) {
				work := t.TempDir()
				src, dst := filepath.Join(work, "src"), filepath.Join(work, "dst")
				proofWrite(t, filepath.Join(src, "work", "held.txt"), "old")
				proofWrite(t, filepath.Join(src, "other", "plain.txt"), "old")
				proofWrite(t, filepath.Join(src, "other", "removed.txt"), "old")
				if r := proofSync(t, exe, kind, src, dst, work); r.outcome.Status != "SUCCESS" {
					t.Fatalf("first backup: %+v", r.outcome)
				}

				// A day of work: edits, a new file, an ordinary deletion.
				proofWrite(t, filepath.Join(src, "work", "held.txt"), "edited today")
				proofWrite(t, filepath.Join(src, "work", "new_held.txt"), "created today")
				proofWrite(t, filepath.Join(src, "other", "plain.txt"), "edited today")
				if err := os.Remove(filepath.Join(src, "other", "removed.txt")); err != nil {
					t.Fatal(err)
				}
				c.trouble(t, src)
				r := proofSync(t, exe, kind, src, dst, work)
				inVersions := proofRead(filepath.Join(work, "versions", "work", "held.txt"))

				held := proofRead(filepath.Join(dst, "work", "held.txt"))
				newHeld := proofRead(filepath.Join(dst, "work", "new_held.txt"))
				plain := proofRead(filepath.Join(dst, "other", "plain.txt"))
				removed := proofRead(filepath.Join(dst, "other", "removed.txt"))
				t.Logf("copy now: held=%q new_held=%q plain=%q removed=%q; held in versions=%q", held, newHeld, plain, removed, inVersions)

				if r.outcome.Status != c.wantStatus {
					t.Errorf("status %s, want %s", r.outcome.Status, c.wantStatus)
				}
				if held == "<absent>" {
					t.Error("the earlier copy of the held file left the live copy")
				}
				if plain != "edited today" {
					t.Errorf("an unrelated file was not copied: %q", plain)
				}
				if c.heldCopied != (held == "edited today" && newHeld == "created today") {
					t.Errorf("held files copied = %t, want %t", !c.heldCopied, c.heldCopied)
				}
			})
		}
	}
}
