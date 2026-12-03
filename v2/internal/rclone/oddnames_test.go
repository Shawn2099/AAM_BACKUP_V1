package rclone

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"testing"

	"aam/internal/core/status"
)

// P159: names ending in a dot or a space. The real log names every such path in its object field; the pass skips
// them with the exclude rerun, without a source probe, and ends SKIPPED_FILES (not FAILED, deletions applied).
func TestP159OddNamesRealLog(t *testing.T) {
	ev := realLog(t, "p159_odd_names.jsonl")
	c := ClassifyDetailed(ev)
	if len(c.Unknown) != 0 || len(c.DestCompanion) != 0 || c.StatsGap {
		t.Fatalf("unknown=%v dest=%v gap=%v %s", c.Unknown, c.DestCompanion, c.StatsGap, c.StatsGapDetail)
	}
	var got []string
	for _, cand := range c.Candidates {
		if !cand.Unsupported {
			t.Errorf("candidate %q not marked unsupported", cand.Path)
		}
		got = append(got, string(cand.Kind)+":"+cand.Path)
	}
	sort.Strings(got)
	want := []string{"file:trailing dot.", "file:trailing space.txt ", "folder:dir dot.", "folder:dir space "}
	if !sameSet(got, want) {
		t.Fatalf("candidates %q, want %q", got, want)
	}

	// No probe results at all: the unsupported names need none.
	dec := DecideRerun(RerunInput{Exit: 1, Class: c})
	if !dec.Allowed || len(dec.Exclude) != 4 || len(dec.Refused) != 0 {
		t.Fatalf("decision %+v", dec)
	}
	list, err := BuildExcludeList(dec.Exclude)
	if err != nil {
		t.Fatal(err)
	}
	if string(list) != "/dir dot./**\n/dir space /**\n/trailing dot.\n/trailing space.txt[ ]\n" {
		t.Errorf("exclude list %q", list)
	}

	second := AttemptResult{Exit: 0, Evidence: Evidence{Stats: &Stats{Deletes: 1}}}
	out := ClassifyPass(PassInput{First: AttemptResult{Exit: 1, Evidence: ev}, Rerun: dec, Second: &second})
	if out.Status != status.SkippedFiles || len(out.Skipped) != 4 {
		t.Fatalf("pass %+v", out)
	}
	for _, s := range out.Skipped {
		if !s.Unsupported {
			t.Errorf("skipped %q lost its unsupported mark", s.Path)
		}
	}
}

// A locked file next to an odd name still needs its probe: an unreadable probe allows the rerun, a readable one
// refuses it (the odd name never refuses).
func TestP159MixedWithLockedFile(t *testing.T) {
	ev := realLog(t, "p159_odd_names.jsonl")
	c := ClassifyDetailed(ev)
	c.Candidates = append(c.Candidates, SkipCandidate{Path: "Tally.mdb", Kind: SkipFile, Msg: msgCopyOpenSource + " sharing violation"})
	dec := DecideRerun(RerunInput{Exit: 1, Class: c, Probes: []ProbeResult{{Path: "Tally.mdb", Readable: false}}})
	if !dec.Allowed || len(dec.Exclude) != 5 {
		t.Fatalf("locked unreadable: %+v", dec)
	}
	dec = DecideRerun(RerunInput{Exit: 1, Class: c, Probes: []ProbeResult{{Path: "Tally.mdb", Readable: true}}})
	if dec.Allowed || dec.Reason != ReasonProbeReadable || len(dec.Refused) != 1 || dec.Refused[0].Path != "Tally.mdb" {
		t.Fatalf("locked readable: %+v", dec)
	}
}

// With a real rclone on Windows (AAM_TEST_RCLONE=<path to rclone.exe>): such names make the sync exit 1 and
// withhold deletions; the classified exclude list makes the rerun exit 0 and apply them.
func TestP159OddNamesWithRealRclone(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("AAM_TEST_RCLONE not set")
	}
	if runtime.GOOS != "windows" {
		t.Skip("Windows names")
	}
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	long := func(p string) string { return `\\?\` + p }
	write := func(p, s string) {
		if err := os.WriteFile(long(p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{src, dst, filepath.Join(src, "dir dot."), filepath.Join(src, "dir space ")} {
		if err := os.MkdirAll(long(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(src, "plain.txt"), "a")
	write(filepath.Join(src, "trailing dot."), "b")
	write(filepath.Join(src, "trailing space.txt "), "c")
	write(filepath.Join(src, "dir dot.", "in.txt"), "d")
	write(filepath.Join(src, "dir space ", "in.txt"), "e")
	write(filepath.Join(dst, "old.txt"), "old")

	sync := func(log string, extra ...string) (int, Evidence) {
		args := append([]string{"sync", src, dst, "--use-json-log", "--log-level", "INFO", "--retries", "1", "--log-file", log}, extra...)
		err := exec.Command(exe, args...).Run()
		exit := 0
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		b, rerr := os.ReadFile(log)
		if rerr != nil {
			t.Fatal(rerr)
		}
		ev, perr := ParseRunEvidence(bytes.NewReader(b))
		if perr != nil {
			t.Fatal(perr)
		}
		return exit, ev
	}
	exit, ev := sync(filepath.Join(root, "first.jsonl"))
	if exit != 1 {
		t.Fatalf("first exit %d", exit)
	}
	c := ClassifyDetailed(ev)
	dec := DecideRerun(RerunInput{Exit: exit, Class: c})
	if !dec.Allowed || len(dec.Exclude) != 4 {
		t.Fatalf("decision %+v (unknown %v)", dec, c.Unknown)
	}
	list, err := BuildExcludeList(dec.Exclude)
	if err != nil {
		t.Fatal(err)
	}
	ex := filepath.Join(root, "ex.txt")
	if err := os.WriteFile(ex, list, 0o600); err != nil {
		t.Fatal(err)
	}
	exit, ev2 := sync(filepath.Join(root, "rerun.jsonl"), "--exclude-from", ex, "--ignore-case")
	if exit != 0 || ev2.ErrorLineCount() != 0 || len(ev2.CloudDeleted) != 1 {
		t.Fatalf("rerun exit %d errors %v deleted %v", exit, ev2.Errors, ev2.CloudDeleted)
	}
	if _, err := os.Stat(filepath.Join(dst, "old.txt")); !os.IsNotExist(err) {
		t.Errorf("old.txt not deleted: %v", err)
	}
}
