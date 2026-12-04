//go:build windows

package rclone_test

// End-to-end proof of P70 with the real rclone v1.76.0: a source file that cannot be read during a run is
// skipped and named, everything else (other edits, new files, deletions) goes on as normal, and the pass ends
// SKIPPED_FILES. The pass is composed from the product's own pieces in the order the runner uses them
// (core/runner pipeline_pass.go S7a-S7c): BuildTransfer, Tool.Run, ParseRunEvidence, ClassifyDetailed, the
// source-open probe (source.ProbeReadable), DecideRerun, BuildExcludeList, the rerun with --exclude-from, and
// ClassifyPass. Only the destination is a local folder (the NAS flag set keeps old versions in a local folder,
// the cloud flag set is used as is). The source is the live drive: no snapshot, so SnapshotInUse is false.
//
// Gated by AAM_TEST_RCLONE (path to rclone.exe v1.76.0). Temp folders only.
//
// No ACL-deny case: the service enables SeBackupPrivilege and the rclone it starts inherits it, so a deny cannot
// stop the backup reader (F6, docs/reviews/2026-12-04_L20_stage1_triage.md). A denied file is backed up.

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"aam/internal/core/status"
	"aam/internal/rclone"
	"aam/internal/source"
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
	proofRangeLockAt(t, p, 0, 0xffffffff)
}

// proofRangeLockAt locks n bytes from offset off of an openly shared file (#53: Tally locks a range that need not
// start at byte 0, so a one-byte read at the start succeeds).
func proofRangeLockAt(t *testing.T, p string, off, n uint32) {
	t.Helper()
	h := proofOpen(t, p, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE)
	lock := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	ov := syscall.Overlapped{Offset: off}
	const exclusiveFailImmediately = 3
	if r, _, err := lock.Call(uintptr(h), exclusiveFailImmediately, 0, uintptr(n), 0, uintptr(unsafe.Pointer(&ov))); r == 0 {
		t.Fatal(err)
	}
}

// proofAttempt runs one rclone attempt like runner.runSync and reads its evidence.
func proofAttempt(t *testing.T, tool *rclone.Tool, step string, args []string, runDir, srcRoot, conf string) rclone.AttemptResult {
	t.Helper()
	res, err := tool.Run(context.Background(), rclone.Request{
		Step: step, Args: args, Env: []string{"RCLONE_CONFIG=" + conf}, RunDir: runDir, StallWatch: true,
		NoOutputLimit: 10 * time.Minute,
	})
	if err != nil && res.SpawnErr == nil {
		res.SpawnErr = err
	}
	f, ferr := os.Open(rclone.LogPath(runDir, step))
	if ferr != nil {
		t.Fatalf("%s log: %v", step, ferr)
	}
	defer f.Close()
	ev, perr := rclone.ParseRunEvidence(f)
	if perr != nil {
		t.Fatalf("%s evidence: %v", step, perr)
	}
	ev.SourceRoot = srcRoot
	for _, e := range ev.Errors {
		t.Logf("%s: rclone error line: object=%q msg=%q", step, e.Object, e.Msg)
	}
	return rclone.AttemptResult{Exit: res.Exit, Killed: res.Killed, SpawnErr: res.SpawnErr, Evidence: ev}
}

type proofPass struct {
	out      rclone.PassOutcome
	dec      rclone.RerunDecision
	first    rclone.AttemptResult
	second   *rclone.AttemptResult
	probed   map[string]bool // path -> readable
	rerunned bool
}

// proofComposedPass is the runner's S7a, S7b, S7c and ClassifyPass for one pass on the live drive.
func proofComposedPass(t *testing.T, exe string, kind rclone.Kind, src, dst, work, tag string) proofPass {
	t.Helper()
	runDir := filepath.Join(work, "run_"+tag)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(work, "none.conf")
	tool := rclone.NewTool(exe, nil, 10*time.Second, nil)
	ta := rclone.TransferArgs{Kind: kind, Src: src, Remote: dst, RunDir: runDir, MaxDuration: 5 * time.Minute}
	if kind == rclone.KindSMB {
		ta.BackupDir = filepath.Join(work, "versions") // one `_versions` folder for the night, shared by the rerun
	}
	args, err := rclone.BuildTransfer(ta)
	if err != nil {
		t.Fatal(err)
	}
	p := proofPass{probed: map[string]bool{}}
	p.first = proofAttempt(t, tool, "transfer", args, runDir, src, conf)
	t.Logf("first attempt: exit %d", p.first.Exit)

	if p.first.Exit != 0 && p.first.Exit != 10 {
		class := rclone.ClassifyDetailed(p.first.Evidence)
		var probes []rclone.ProbeResult
		for _, c := range class.Candidates {
			ok, why := source.ProbeReadable(src, c.Path, c.Kind == rclone.SkipFolder)
			probes = append(probes, rclone.ProbeResult{Path: c.Path, Readable: ok})
			p.probed[c.Path] = ok
			t.Logf("classify: candidate %s %q readable=%t (%s) msg=%q", c.Kind, c.Path, ok, why, c.Msg)
		}
		t.Logf("classify: candidates=%d unknown=%d dest_companion=%d stats_gap=%t", len(class.Candidates), len(class.Unknown), len(class.DestCompanion), class.StatsGap)
		p.dec = rclone.DecideRerun(rclone.RerunInput{
			Exit: p.first.Exit, Fatal: p.first.Evidence.HasFatal(), Class: class,
			SourceRootError: p.first.Evidence.HasSourceRootError(), SnapshotInUse: false,
			Probes: probes, Cap: rclone.DefaultRerunCap,
		})
		t.Logf("rerun decision: allowed=%t reason=%q conditions=%+v", p.dec.Allowed, p.dec.Reason, p.dec.Conditions)
		if p.dec.Allowed {
			list, err := rclone.BuildExcludeList(p.dec.Exclude)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(runDir, "exclude.txt")
			if err := os.WriteFile(file, list, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Logf("exclude.txt:\n%s", list)
			ta.LogStep, ta.ExcludeFrom = "rerun", file
			args2, err := rclone.BuildTransfer(ta)
			if err != nil {
				t.Fatal(err)
			}
			s := proofAttempt(t, tool, "rerun", args2, runDir, src, conf)
			t.Logf("rerun: exit %d", s.Exit)
			p.second, p.rerunned = &s, true
		}
	}
	in := rclone.PassInput{First: p.first, Rerun: p.dec}
	if p.second != nil {
		in.Second = p.second
	}
	p.out = rclone.ClassifyPass(in)
	skipped := make([]string, 0, len(p.out.Skipped))
	for _, c := range p.out.Skipped {
		skipped = append(skipped, c.Path)
	}
	sort.Strings(skipped)
	t.Logf("pass: status=%s reason=%q fault=%q row=%s refused=%q skipped=%v", p.out.Status, p.out.Reason, p.out.Fault, p.out.Row, p.out.RerunRefused, skipped)
	return p
}

func TestProofSkippedUnreadableSourceFiles(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("needs real rclone v1.76.0: set AAM_TEST_RCLONE to its rclone.exe path")
	}
	cases := []struct {
		name string
		// trouble is applied after the first good backup and the day's edits, and held through the whole pass.
		trouble    func(t *testing.T, src string)
		wantStatus status.Status
		wantSkip   []string
	}{
		// Control: an open file that is shared for reading is copied, nothing is skipped.
		{"open_but_shared", func(t *testing.T, src string) {
			share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE)
			proofOpen(t, filepath.Join(src, "work", "held.txt"), share)
			proofOpen(t, filepath.Join(src, "work", "new_held.txt"), share)
		}, status.Success, nil},
		// Tally style: opened with no sharing at all.
		{"opened_exclusively", func(t *testing.T, src string) {
			proofOpen(t, filepath.Join(src, "work", "held.txt"), 0)
			proofOpen(t, filepath.Join(src, "work", "new_held.txt"), 0)
		}, status.SkippedFiles, []string{"work/held.txt", "work/new_held.txt"}},
		// Database style: open for sharing, but the bytes are locked.
		{"byte_range_locked", func(t *testing.T, src string) {
			proofRangeLock(t, filepath.Join(src, "work", "held.txt"))
			proofRangeLock(t, filepath.Join(src, "work", "new_held.txt"))
		}, status.SkippedFiles, []string{"work/held.txt", "work/new_held.txt"}},
		// Tally style (#53): open for sharing, bytes 1000 to 2000 locked, byte 0 free. The files are made larger
		// than the lock offset first, or rclone's read would stop before the locked range.
		{"byte_range_locked_mid_file", func(t *testing.T, src string) {
			for _, n := range []string{"held.txt", "new_held.txt"} {
				p := filepath.Join(src, "work", n)
				proofWrite(t, p, proofRead(p)+strings.Repeat(".", 4000))
				proofRangeLockAt(t, p, 1000, 1000)
			}
		}, status.SkippedFiles, []string{"work/held.txt", "work/new_held.txt"}},
	}
	for _, kind := range []rclone.Kind{rclone.KindSMB, rclone.KindGCS} {
		for _, c := range cases {
			t.Run(string(kind)+"/"+c.name, func(t *testing.T) {
				work := t.TempDir()
				src, dst := filepath.Join(work, "src"), filepath.Join(work, "dst")
				proofWrite(t, filepath.Join(src, "work", "held.txt"), "old")
				proofWrite(t, filepath.Join(src, "other", "plain.txt"), "old")
				proofWrite(t, filepath.Join(src, "other", "removed.txt"), "old")
				if r := proofComposedPass(t, exe, kind, src, dst, work, "night1"); r.out.Status != status.Success {
					t.Fatalf("first backup: %+v", r.out)
				}

				// A day of work: edits, a new file, an ordinary deletion.
				proofWrite(t, filepath.Join(src, "work", "held.txt"), "edited today")
				proofWrite(t, filepath.Join(src, "work", "new_held.txt"), "created today")
				proofWrite(t, filepath.Join(src, "other", "plain.txt"), "edited today")
				proofWrite(t, filepath.Join(src, "other", "new_plain.txt"), "created today")
				if err := os.Remove(filepath.Join(src, "other", "removed.txt")); err != nil {
					t.Fatal(err)
				}
				c.trouble(t, src)
				r := proofComposedPass(t, exe, kind, src, dst, work, "night2")

				held := proofRead(filepath.Join(dst, "work", "held.txt"))
				newHeld := proofRead(filepath.Join(dst, "work", "new_held.txt"))
				plain := proofRead(filepath.Join(dst, "other", "plain.txt"))
				newPlain := proofRead(filepath.Join(dst, "other", "new_plain.txt"))
				removed := proofRead(filepath.Join(dst, "other", "removed.txt"))
				t.Logf("copy now: held=%q new_held=%q plain=%q new_plain=%q removed=%q; held in versions=%q",
					held, newHeld, plain, newPlain, removed, proofRead(filepath.Join(work, "versions", "work", "held.txt")))

				if r.out.Status != c.wantStatus {
					t.Errorf("status %s (%s, row %s), want %s", r.out.Status, r.out.Reason, r.out.Row, c.wantStatus)
				}
				// Everything else goes on as normal (P70): edits, new files and the deletion.
				if plain != "edited today" {
					t.Errorf("an edited unrelated file was not copied: %q", plain)
				}
				if newPlain != "created today" {
					t.Errorf("a new unrelated file was not copied: %q", newPlain)
				}
				if removed != "<absent>" {
					t.Errorf("the ordinary deletion was not applied: removed.txt = %q", removed)
				}
				if c.wantStatus == status.Success {
					if held != "edited today" || newHeld != "created today" {
						t.Errorf("shared open files must be copied: held=%q new_held=%q", held, newHeld)
					}
					return
				}
				// The skipped files are named, and the rerun ran and was the one that ended the pass.
				var got []string
				for _, s := range r.out.Skipped {
					got = append(got, s.Path)
				}
				sort.Strings(got)
				if strings.Join(got, ",") != strings.Join(c.wantSkip, ",") {
					t.Errorf("skipped %v, want %v", got, c.wantSkip)
				}
				if !r.rerunned || r.second == nil || r.second.Exit != 0 {
					t.Errorf("the skip rerun did not run clean: rerunned=%t", r.rerunned)
				}
				// The held files themselves are not copied while locked. P70 accepts losing the new or the old
				// copy of a skipped file, so what is left of the old copy is logged above, not asserted.
				if newHeld != "<absent>" || held == "edited today" {
					t.Errorf("a locked file was copied: held=%q new_held=%q", held, newHeld)
				}
			})
		}
	}
}
