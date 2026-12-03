//go:build windows

package runner_test

// A NAS sync killed in the middle of a transfer (power cut) and the next night with the real rclone 1.76.0
// (gated: AAM_TEST_RCLONE=<path to rclone.exe>). Trial box lane L00d, night 2: rclone left
// `<name>.<8 hex>.partial` files in NAS main; the next sync failed to move them into `_versions` ("Couldn't move
// into backup dir ... cannot find the file") and the pass ended PARTIAL (docs/experiments/2026-12-04_partial_leftovers.md).
// SIMULATION.md row 80: after a power cut the next night is good.
//
// Run: AAM_TEST_RCLONE=...\rclone.exe go test ./internal/core/runner/ -run TestRealRclone_KilledNASSync -v

import (
	"crypto/rand"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/rclone"
)

func writeRandom(t *testing.T, path string, mb int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	for i := 0; i < mb; i++ {
		_, _ = rand.Read(buf)
		if _, err := f.Write(buf); err != nil {
			t.Fatal(err)
		}
	}
}

// filesUnder lists the files under root as slash paths relative to root.
func filesUnder(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out
}

func TestRealRclone_KilledNASSyncNextNightClean(t *testing.T) {
	g := newRealRig(t)
	exe := os.Getenv("AAM_TEST_RCLONE")
	year := filepath.Join(g.src, "FY26-27")
	main := filepath.Join(g.nasRoot, "FY26-27")
	versions := filepath.Join(g.nasRoot, "_versions")

	// Night 1: a clean backup. The client's own files whose names look like partial files must be backed up and
	// never deleted.
	writeFile(t, filepath.Join(year, "small.txt"), "v1")
	writeFile(t, filepath.Join(year, "real.partial"), "a client file named .partial")
	writeFile(t, filepath.Join(year, "Notes", "x.deadbeef.partial"), "rclone's old default pattern, but a client file")
	wantRow(t, g.night("nas"), "SUCCESS")

	// Staff add large files during the day.
	big := []string{"Ledger Nov.pdf", "Tally/Data/10000/LinkMgr.900", "big3.bin", "big4.bin"}
	for _, b := range big {
		writeRandom(t, filepath.Join(year, filepath.FromSlash(b)), 40)
	}

	// Night 2: the product's NAS sync argv, slowed down, killed in the middle of the transfers (power cut: the
	// service and rclone die together, so this is the process kill, not the runner's stop).
	runDir := t.TempDir()
	args, err := rclone.BuildTransfer(rclone.TransferArgs{Kind: rclone.KindSMB, Src: year, Remote: main, RunDir: runDir,
		MaxDuration: time.Hour, BwLimit: "20M", BackupDir: filepath.Join(versions, "killed_FY26-27")})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	partials := func() []string {
		var out []string
		for _, f := range filesUnder(t, main) {
			if rclone.IsPartialLeftover(f[strings.LastIndex(f, "/")+1:]) {
				out = append(out, f)
			}
		}
		return out
	}
	deadline := time.Now().Add(60 * time.Second)
	for len(partials()) < 2 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(time.Second)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	left := partials()
	if len(left) < 2 {
		t.Fatalf("the kill left %d partial files (%v); the test would prove nothing", len(left), filesUnder(t, main))
	}
	t.Logf("partial files left by the kill: %v", left)

	// Before night 3: one source file changes (it must go to `_versions`), and one big file gets a new time, so
	// its partial's fingerprint no longer matches (a stale partial the sync would not overwrite).
	writeFile(t, filepath.Join(year, "small.txt"), "v2")
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(year, "big3.bin"), old, old); err != nil {
		t.Fatal(err)
	}

	// Night 3: the real runner. SUCCESS, rclone exit 0, no leftovers anywhere, `_versions` holds only small.txt.
	row := g.night("nas")
	wantRow(t, row, "SUCCESS")
	d := detailOf(t, row)
	if d["exit_code"] != float64(0) {
		t.Fatalf("sync exit = %v; detail %s", d["exit_code"], row.DetailJSON)
	}
	pc, _ := d["partial_cleanup"].(map[string]any)
	if pc == nil || pc["error"] != nil || pc["deleted"].(float64) < float64(len(left)) {
		t.Fatalf("partial_cleanup = %v, want %d deleted and no error", pc, len(left))
	}
	if v := d["verify"].(map[string]any); v["Pass"] != true {
		t.Fatalf("quick check = %v", v)
	}
	if p := partials(); len(p) != 0 {
		t.Fatalf("partial files left after night 3: %v", p)
	}
	for _, f := range append([]string{"small.txt", "real.partial", "Notes/x.deadbeef.partial"}, big...) {
		if !exists(filepath.Join(main, filepath.FromSlash(f))) {
			t.Fatalf("%s missing from NAS main: %v", f, filesUnder(t, main))
		}
	}
	if got := readFile(t, filepath.Join(main, "small.txt")); got != "v2" {
		t.Fatalf("small.txt = %q", got)
	}
	var vs []string
	for _, f := range filesUnder(t, versions) {
		vs = append(vs, f[strings.Index(f, "/")+1:]) // drop the stamp folder
	}
	if len(vs) != 1 || vs[0] != "small.txt" {
		t.Fatalf("_versions holds %v, want only small.txt", filesUnder(t, versions))
	}
	checkRealTrace(t, g.trace)
}
