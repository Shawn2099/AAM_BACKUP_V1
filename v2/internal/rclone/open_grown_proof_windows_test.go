//go:build windows

package rclone_test

// Proof of finding A1 (L20b night 1, docs/experiments/2026-12-04_a1_open_grown_file.md): a file that a program
// holds open and has grown in place (Tally style) was copied right from the run's snapshot, and then the quick
// check said "sizes differ" and the pass ended CHECK_FAILED AAM-CHK-01.
//
// Mechanism: NTFS updates a file's size in its folder entry when the file is next opened or closed; until then a
// folder listing shows the old size, while a lookup of the file itself shows the real one. On the live drive the
// copy itself opens the file, which refreshes the entry. A snapshot is read-only, so the entry inside it stays
// stale for good: the copy reads (and writes) the full new length, and a check that LISTS the source folder
// compares the old listed size with the copy.
//
// The pass is the product's own pieces (proofComposedPass from locked_proof_windows_test.go, then the runner's
// S7d quick check: QuickPrecheck, BuildCheckList, Tool.Run, ParseCombined, source.Mtimes, verify.DecideDaily).
//
// Gated by AAM_TEST_RCLONE. Live mode always runs (the holder shares reading, so the copy can read the file).
// Snapshot mode needs AAM_TEST_VSS=1 and AAM_TEST_VSS_BASE (a lab folder on the volume to snapshot) and an
// elevated run: the holder opens the file exclusively, as Tally does and as in L20b; one snapshot is made for the
// whole test and deleted by its ID at the end.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/rclone"
	"aam/internal/source"
	"aam/internal/winsys"
)

const (
	grownSeed  = 99488  // Company.900 before the day's entries (L20b journal)
	grownAfter = 124064 // after the in-place write at lab 17:25
)

// holdWriteAt writes b at off through h with a positioned (overlapped-offset) write, as the simulator's Tally does
// (sim/office holders_windows.go writeAt).
func holdWriteAt(t *testing.T, h syscall.Handle, b []byte, off int64) {
	t.Helper()
	for len(b) > 0 {
		ol := &syscall.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
		var done uint32
		if err := syscall.WriteFile(h, b, &done, ol); err != nil {
			t.Fatal(err)
		}
		b, off = b[done:], off+int64(done)
	}
}

// grownHold opens p with the given share mode and writes like the simulator's Tally session (sim/office work.go
// tallyWrite): read the whole file through the handle, change a 4 KB block in place, append a tail. No flush; the
// handle stays open.
func grownHold(t *testing.T, p string, share uint32, grow int, fill byte) {
	t.Helper()
	h := proofOpen(t, p, share)
	cur := make([]byte, grownSeed)
	var got uint32
	if err := syscall.ReadFile(h, cur, &got, &syscall.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	holdWriteAt(t, h, []byte(strings.Repeat(string(fill), 4096)), 8192)
	holdWriteAt(t, h, []byte(strings.Repeat(string(fill), grow)), int64(got))
}

// sameLengthHold opens p with the given share mode, overwrites a 4 KB block in place and keeps the handle open.
func sameLengthHold(t *testing.T, p string, share uint32) {
	t.Helper()
	h := proofOpen(t, p, share)
	holdWriteAt(t, h, []byte(strings.Repeat("Z", 4096)), 8192)
}

// proofQuickCheck is the runner's S7d (core/runner pipeline_check.go quickCheck) on the copied list of one pass.
func proofQuickCheck(t *testing.T, exe string, kind rclone.Kind, readSrc, dst, runDir string, p proofPass, syncStarted time.Time) verify.DailyVerdict {
	t.Helper()
	copied := append([]string(nil), p.first.Evidence.Copied...)
	if p.second != nil {
		copied = append(copied, p.second.Evidence.Copied...)
	}
	var transfers int64
	known := true
	for _, a := range []*rclone.AttemptResult{&p.first, p.second} {
		if a == nil {
			continue
		}
		if a.Evidence.Stats == nil {
			known = false
			continue
		}
		transfers += a.Evidence.Stats.Transfers
	}
	if run, why, pre := verify.QuickPrecheck(len(copied), transfers, known); !run {
		t.Logf("quick check not run: %q", why)
		return *pre
	}
	list := filepath.Join(runDir, "copied.txt")
	if err := os.WriteFile(list, []byte(strings.Join(copied, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff := filepath.Join(runDir, "diff.txt")
	args, err := rclone.BuildCheckList(kind, readSrc, dst, runDir, list, "check", diff)
	if err != nil {
		t.Fatal(err)
	}
	tool := rclone.NewTool(exe, nil, 10*time.Second, nil)
	res, rerr := tool.Run(context.Background(), rclone.Request{Step: "check", Args: args,
		Env: []string{"RCLONE_CONFIG=" + filepath.Join(runDir, "none.conf")}, RunDir: runDir, Limit: 5 * time.Minute})
	f, err := os.Open(diff)
	var entries []verify.Entry
	parsed := false
	if err == nil {
		comb, perr := rclone.ParseCombined(f)
		f.Close()
		if perr == nil {
			parsed = true
			for _, e := range comb.Entries {
				entries = append(entries, verify.Entry{Sym: verify.Sym(e.Sym), Path: e.Path})
			}
		}
	}
	if b, err := os.ReadFile(rclone.LogPath(runDir, "check")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, `"level":"error"`) || strings.Contains(l, "differences found") {
				t.Logf("check log: %s", l)
			}
		}
	}
	var need []string
	for _, e := range entries {
		if e.Sym == '+' || e.Sym == '*' {
			need = append(need, e.Path)
		}
	}
	times := map[string]verify.TimeInfo{}
	for pth, m := range source.Mtimes(readSrc, need) {
		if !m.Missing && m.Err == nil {
			times[verify.NormPath(pth)] = verify.TimeInfo{T: m.T, Known: true}
		}
	}
	locked := map[string]bool{}
	for _, c := range p.out.Skipped {
		locked[verify.NormPath(c.Path)] = true
	}
	v := verify.DecideDaily(verify.DailyInput{Exit: res.Exit, Killed: res.Killed, SpawnErr: rerr != nil || res.SpawnErr != nil,
		DiffParsed: parsed, Entries: entries, SourceTimes: times, Locked: locked, SyncStartedAt: syncStarted,
		Now: time.Now(), Listed: copied})
	t.Logf("quick check: argv tail %v exit %d entries %v verdict %+v", args[len(args)-6:], res.Exit, entries, v)
	return v
}

func TestProofOpenGrownFileQuickCheck(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("needs real rclone v1.76.0: set AAM_TEST_RCLONE to its rclone.exe path")
	}
	vss := os.Getenv("AAM_TEST_VSS") == "1"
	base := t.TempDir()
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE) // live: the copy must be able to read
	if vss {
		b := os.Getenv("AAM_TEST_VSS_BASE")
		if b == "" {
			t.Fatal("AAM_TEST_VSS=1 needs AAM_TEST_VSS_BASE")
		}
		base = filepath.Join(b, time.Now().Format("150405"))
		if err := os.MkdirAll(base, 0o755); err != nil {
			t.Fatal(err)
		}
		share = 0 // Tally style, as in L20b: no sharing at all; only the snapshot can be read
	}
	mode := map[bool]string{false: "live", true: "snapshot"}[vss]

	type tc struct {
		name    string
		prior   bool                            // a backup of the closed seed exists before the day
		trouble func(t *testing.T, file string) // held through the pass
		// tamper changes the copy (dstFile) or the live source (liveSrc) between the copy and the check.
		tamper   func(t *testing.T, dstFile, liveSrc string, k rclone.Kind)
		liveOnly bool                             // the tamper changes the live source: meaningless in a snapshot
		want     func(v verify.DailyVerdict) bool // the honest verdict
		wantTxt  string
	}
	pass := func(v verify.DailyVerdict) bool { return v.Pass }
	chk01 := func(v verify.DailyVerdict) bool { return !v.Pass && v.Fault == "AAM-CHK-01" }
	grow := func(t *testing.T, f string) { grownHold(t, f, share, grownAfter-grownSeed, 'N') }
	flip := func(t *testing.T, dstFile, _ string, _ rclone.Kind) {
		b, err := os.ReadFile(dstFile)
		if err != nil {
			t.Fatal(err)
		}
		b[len(b)/2] ^= 0xFF
		if err := os.WriteFile(dstFile, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	truncate := func(t *testing.T, dstFile, _ string, _ rclone.Kind) {
		if err := os.Truncate(dstFile, grownSeed); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(t *testing.T, dstFile, _ string, _ rclone.Kind) {
		if err := os.Remove(dstFile); err != nil {
			t.Fatal(err)
		}
	}
	srcGone := func(t *testing.T, _, liveSrc string, k rclone.Kind) {
		if err := os.Remove(filepath.Join(liveSrc, "other", "gone_"+string(k)+".txt")); err != nil {
			t.Fatal(err)
		}
	}
	cases := []tc{
		// L20b night 1: open, grown, copied that night (first backup). The copy is right: the check must pass.
		{"grown_open_copied", false, grow, nil, false, pass, "pass"},
		// Stage 1 night 6 (P158): open and grown, but the listed size and time still equal the destination's,
		// so nothing is copied, the check has nothing to compare and the destination keeps the last save.
		{"grown_open_not_copied", true, grow, nil, false, pass, "pass (nothing copied, old copy kept)"},
		// Open, same length, content changed, copied that night.
		{"same_length_open_copied", false, func(t *testing.T, f string) { sameLengthHold(t, f, share) }, nil, false, pass, "pass"},
		// Honesty: the same file copied wrong must still fail: damaged (same size), cut short, or gone.
		{"grown_open_copy_damaged", false, grow, flip, false, chk01, "CHECK_FAILED AAM-CHK-01"},
		{"grown_open_copy_truncated", false, grow, truncate, false, chk01, "CHECK_FAILED AAM-CHK-01"},
		{"grown_open_copy_deleted", false, grow, remove, false, chk01, "CHECK_FAILED AAM-CHK-01"},
		// A copied source file deleted before the check (live drive only) is still left without an entry, so the
		// coverage rule of R1-5 (the runner's Vanished excuse) sees it exactly as before.
		{"source_deleted_after_copy", false, grow, srcGone, true,
			func(v verify.DailyVerdict) bool { return !v.Pass && v.Uncompared == 1 }, "no entry for the deleted file (Uncompared 1)"},
	}
	if vss {
		kept := cases[:0]
		for _, c := range cases {
			if !c.liveOnly {
				kept = append(kept, c)
			}
		}
		cases = kept
	}
	kinds := []rclone.Kind{rclone.KindSMB, rclone.KindGCS}
	dir := func(c tc, k rclone.Kind, part string) string { return filepath.Join(base, c.name, string(k), part) }
	file := func(c tc) string { return filepath.Join(base, c.name, "src", "Tally", "Data", "10000", "Company.900") }

	envDur := func(name string, def time.Duration) time.Duration {
		if s := os.Getenv(name); s != "" {
			d, err := time.ParseDuration(s)
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		return def
	}
	// diag is a held file no pass reads: only it gets per-file lookups (a lookup refreshes the folder entry).
	diag := filepath.Join(base, "diag", "Company.900")
	proofWrite(t, diag, strings.Repeat("S", grownSeed))
	// The seed, closed, and the prior backups.
	for _, c := range cases {
		proofWrite(t, file(c), strings.Repeat("S", grownSeed))
		proofWrite(t, filepath.Join(filepath.Dir(file(c)), "Master.900"), strings.Repeat("M", 92500))
		proofWrite(t, filepath.Join(base, c.name, "src", "other", "plain.txt"), "plain")
		for _, k := range kinds {
			proofWrite(t, filepath.Join(base, c.name, "src", "other", "gone_"+string(k)+".txt"), "deleted after the copy")
		}
		if c.prior {
			for _, k := range kinds {
				if r := proofComposedPass(t, exe, k, filepath.Join(base, c.name, "src"), dir(c, k, "dst"), dir(c, k, "work"), "prior"); r.out.Status != status.Success {
					t.Fatalf("%s/%s prior backup: %+v", c.name, k, r.out)
				}
			}
		}
	}
	// In the office the seed is days old when Tally opens it (AAM_TEST_A1_SEED_AGE; snapshot mode default 60s).
	if age := envDur("AAM_TEST_A1_SEED_AGE", map[bool]time.Duration{false: 0, true: time.Minute}[vss]); age > 0 {
		t.Logf("seed age %s", age)
		time.Sleep(age)
	}
	// The day's work, held open through the run.
	for _, c := range cases {
		c.trouble(t, file(c))
	}
	grow(t, diag)
	diagLook := func(where, root string) {
		ents, _ := os.ReadDir(filepath.Join(root, "diag"))
		for _, e := range ents {
			if info, err := e.Info(); err == nil {
				t.Logf("diag %s: folder listing size %d time %s", where, info.Size(), info.ModTime().Format("15:04:05.000"))
			}
		}
	}

	// What a folder listing shows for the held file (a listing does not open the file, so it changes nothing).
	listing := func(where, root string) {
		for _, c := range cases {
			ents, _ := os.ReadDir(filepath.Join(root, c.name, "src", "Tally", "Data", "10000"))
			for _, e := range ents {
				if info, err := e.Info(); err == nil {
					t.Logf("%s %s: folder listing size %d", where, c.name, info.Size())
				}
			}
		}
	}
	listing("live, after the write", base)
	readBase := base
	if vss {
		// The office's write lies hours before the night's snapshot. The settle time lets Windows write the
		// cached data to disk first, as it does long before midnight (AAM_TEST_A1_SETTLE, default 30s).
		settle := envDur("AAM_TEST_A1_SETTLE", 30*time.Second)
		t.Logf("settle %s before the snapshot", settle)
		time.Sleep(settle)
		diagLook("live, before the snapshot", base)
		readBase = proofSnapshot(t, base)
		diagLook("live, after the snapshot", base)
		listing("snapshot", readBase)
		diagLook("snapshot, listing", readBase)
		listed := int64(-1)
		if ents, err := os.ReadDir(filepath.Join(readBase, "diag")); err == nil && len(ents) == 1 {
			if info, err := ents[0].Info(); err == nil {
				listed = info.Size()
			}
		}
		info, err := os.Lstat(filepath.Join(readBase, "diag", "Company.900"))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("diag snapshot, lookup: size %d time %s", info.Size(), info.ModTime().Format("15:04:05.000"))
		diagLook("snapshot, listing after the lookup", readBase)
		// The proof means something only when the snapshot shows the A1 state: a stale folder entry.
		if listed != grownSeed || info.Size() != grownAfter {
			t.Fatalf("the snapshot did not keep a stale folder entry (listing %d, lookup %d): A1 not reproduced, nothing proven", listed, info.Size())
		}
	}
	time.Sleep(1100 * time.Millisecond)
	syncStarted := time.Now()

	for _, c := range cases {
		for _, k := range kinds {
			t.Run(mode+"/"+string(k)+"/"+c.name, func(t *testing.T) {
				readSrc := filepath.Join(readBase, c.name, "src")
				dst, work := dir(c, k, "dst"), dir(c, k, "work")
				p := proofComposedPass(t, exe, k, readSrc, dst, work, "night")
				if p.out.Status != status.Success {
					t.Fatalf("pass status %s (%s), want SUCCESS", p.out.Status, p.out.Reason)
				}
				dstFile := filepath.Join(dst, "Tally", "Data", "10000", "Company.900")
				if c.tamper != nil {
					c.tamper(t, dstFile, filepath.Join(base, c.name, "src"), k)
				}
				v := proofQuickCheck(t, exe, k, readSrc, dst, filepath.Join(work, "run_night"), p, syncStarted)
				size := int64(-1)
				if st, err := os.Stat(dstFile); err == nil {
					size = st.Size()
				}
				t.Logf("copied %v; destination Company.900 size %d", p.first.Evidence.Copied, size)
				if !c.want(v) {
					t.Errorf("quick check verdict pass=%t reason=%q fault=%q failing=%d uncompared=%d, want %s", v.Pass, v.Reason, v.Fault, v.Failing, v.Uncompared, c.wantTxt)
				}
				if c.prior && size != grownSeed {
					t.Logf("note: the held file was copied (size %d), not left at the last save", size)
				}
			})
		}
	}
}

// proofSnapshot makes one VSS snapshot of base's volume (the product's winsys calls, as core/snap does) and returns
// base read through it. The snapshot and its name are removed at the end of the test.
func proofSnapshot(t *testing.T, base string) string {
	t.Helper()
	ctx := context.Background()
	v := winsys.VSS{}
	vi, err := winsys.VolumeOf(base)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := v.CreateSnapshot(ctx, vi.GUIDPath)
	if snap.ID != "" {
		t.Cleanup(func() {
			if derr := v.DeleteSnapshot(context.Background(), snap.ID); derr != nil {
				t.Errorf("delete snapshot %s: %v", snap.ID, derr)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	root, err := v.AliasSnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v.UnaliasSnapshot(snap.ID, snap.DevicePath) })
	p, err := winsys.SnapshotPathUnder(snap, root, vi.Mount, vi.RealPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("snapshot %s read as %s", snap.ID, p)
	return p
}
