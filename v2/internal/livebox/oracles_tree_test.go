//go:build livebox

package livebox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/nas"
)

// oraTreeMTime is the mtime of every seed file (00:30 IST of the simulated write day, as the churn model does).
var oraTreeMTime = time.Date(2026, 11, 20, 0, 30, 0, 0, time.UTC)

// oraTreeWrite writes content to root\rel (slash-separated rel), creating the parent folders, and sets the mtime.
func oraTreeWrite(t *testing.T, root, rel, content string, mtime time.Time) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// oraTreeDir creates an empty folder root\rel.
func oraTreeDir(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
}

// oraTreeSource is the reference tree: a.txt and sub\b.txt, both with oraTreeMTime.
func oraTreeSource(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	oraTreeWrite(t, src, "a.txt", "alpha", oraTreeMTime)
	oraTreeWrite(t, src, "sub/b.txt", "bravo", oraTreeMTime)
	return src
}

// oraTreeCopyOf is an identical copy of oraTreeSource.
func oraTreeCopyOf(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	oraTreeWrite(t, dst, "a.txt", "alpha", oraTreeMTime)
	oraTreeWrite(t, dst, "sub/b.txt", "bravo", oraTreeMTime)
	return dst
}

// oraWantVerdict fails the test unless c has the verdict want.
func oraWantVerdict(t *testing.T, c Check, want string) {
	t.Helper()
	if c.Verdict != want {
		t.Fatalf("%s verdict %s, want %s (observed %v, evidence %v)", c.ID, c.Verdict, want, c.Observed, c.Evidence)
	}
}

// oraWantEvidence fails the test unless one evidence line of c contains substr.
func oraWantEvidence(t *testing.T, c Check, substr string) {
	t.Helper()
	for _, e := range c.Evidence {
		if strings.Contains(e, substr) {
			return
		}
	}
	t.Fatalf("%s evidence %v has no line containing %q", c.ID, c.Evidence, substr)
}

// TestLBORA18TreeMatch covers GO-TREE-01: the source folder equals every copy, in cheap and full mode.
func TestLBORA18TreeMatch(t *testing.T) {
	t.Run("pass_identical_copy_ignores_marker", func(t *testing.T) {
		src := oraTreeSource(t)
		for _, mode := range []TreeMode{TreeCheap, TreeFull} {
			cp := oraTreeCopyOf(t)
			oraTreeWrite(t, cp, TreeIgnoreName, "marker", time.Now())
			c := CheckTreeMatch(src, []string{cp}, mode)
			oraWantVerdict(t, c, Pass)
			if c.Observed != "1 copies compared in mode "+string(mode) {
				t.Fatalf("observed %v", c.Observed)
			}
		}
	})

	t.Run("fail_no_copies_listed_fails_closed", func(t *testing.T) {
		// An empty copy list compares nothing, so it must not pass (fail closed).
		src := oraTreeSource(t)
		oraWantVerdict(t, CheckTreeMatch(src, nil, TreeCheap), Fail)
	})

	t.Run("fail_missing_file", func(t *testing.T) {
		src := oraTreeSource(t)
		cp := t.TempDir()
		oraTreeWrite(t, cp, "a.txt", "alpha", oraTreeMTime)
		c := CheckTreeMatch(src, []string{cp}, TreeCheap)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "files 1 (want 2)")
		c = CheckTreeMatch(src, []string{cp}, TreeFull)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "missing=[sub/b.txt]")
	})

	t.Run("fail_extra_file", func(t *testing.T) {
		src := oraTreeSource(t)
		cp := oraTreeCopyOf(t)
		oraTreeWrite(t, cp, "c.txt", "charlie", oraTreeMTime)
		c := CheckTreeMatch(src, []string{cp}, TreeCheap)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "files 3 (want 2)")
		c = CheckTreeMatch(src, []string{cp}, TreeFull)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "extra=[c.txt]")
	})

	t.Run("cheap_misses_same_size_same_mtime_edit_full_catches_it", func(t *testing.T) {
		src := oraTreeSource(t)
		cp := oraTreeCopyOf(t)
		oraTreeWrite(t, cp, "a.txt", "ALPHA", oraTreeMTime) // same size and mtime, different bytes
		oraWantVerdict(t, CheckTreeMatch(src, []string{cp}, TreeCheap), Pass)
		c := CheckTreeMatch(src, []string{cp}, TreeFull)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "differing=[a.txt]")
	})

	t.Run("fail_newer_mtime_in_cheap_mode", func(t *testing.T) {
		src := oraTreeSource(t)
		cp := oraTreeCopyOf(t)
		later := oraTreeMTime.Add(48 * time.Hour)
		oraTreeWrite(t, cp, "a.txt", "alpha", later)
		c := CheckTreeMatch(src, []string{cp}, TreeCheap)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "newest mtime")
		// Full mode compares content only, so the same bytes with a new mtime pass.
		oraWantVerdict(t, CheckTreeMatch(src, []string{cp}, TreeFull), Pass)
	})

	t.Run("fail_one_of_two_copies_names_that_copy", func(t *testing.T) {
		src := oraTreeSource(t)
		good := oraTreeCopyOf(t)
		bad := t.TempDir()
		c := CheckTreeMatch(src, []string{good, bad}, TreeCheap)
		oraWantVerdict(t, c, Fail)
		if len(c.Evidence) != 1 {
			t.Fatalf("want one evidence line for the bad copy, got %v", c.Evidence)
		}
		oraWantEvidence(t, c, bad)
	})

	t.Run("fail_source_unreadable", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "gone")
		c := CheckTreeMatch(missing, []string{oraTreeCopyOf(t)}, TreeCheap)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "source unreadable")
	})

	t.Run("fail_copy_unreadable_is_not_an_empty_tree", func(t *testing.T) {
		src := oraTreeSource(t)
		missing := filepath.Join(t.TempDir(), "gone")
		c := CheckTreeMatch(src, []string{missing}, TreeCheap)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "unreadable")
	})

	t.Run("fail_unknown_mode", func(t *testing.T) {
		src := oraTreeSource(t)
		c := CheckTreeMatch(src, []string{oraTreeCopyOf(t)}, TreeMode("bogus"))
		oraWantVerdict(t, c, Fail)
	})
}

// TestLBORA19EmptyDirs covers GO-TREE-02: NAS only, the empty folders of source and NAS must match.
func TestLBORA19EmptyDirs(t *testing.T) {
	buildSource := func(t *testing.T) string {
		t.Helper()
		src := t.TempDir()
		oraTreeDir(t, src, "empty1")
		oraTreeDir(t, src, "a/empty2")
		oraTreeWrite(t, src, "a/file.txt", "x", oraTreeMTime)
		return src
	}
	buildNAS := func(t *testing.T) string {
		t.Helper()
		nasDir := t.TempDir()
		oraTreeDir(t, nasDir, "empty1")
		oraTreeDir(t, nasDir, "a/empty2")
		oraTreeWrite(t, nasDir, "a/file.txt", "x", oraTreeMTime)
		return nasDir
	}

	t.Run("pass_same_empty_folders", func(t *testing.T) {
		src, nasDir := buildSource(t), buildNAS(t)
		oraWantVerdict(t, CheckEmptyDirs(src, nasDir), Pass)
	})

	t.Run("pass_folder_holding_only_marker_counts_as_empty", func(t *testing.T) {
		src, nasDir := buildSource(t), buildNAS(t)
		oraTreeWrite(t, nasDir, "empty1/"+TreeIgnoreName, "m", time.Now())
		oraWantVerdict(t, CheckEmptyDirs(src, nasDir), Pass)
	})

	t.Run("fail_empty_folder_missing_on_nas", func(t *testing.T) {
		src := buildSource(t)
		nasDir := t.TempDir()
		oraTreeDir(t, nasDir, "empty1")
		oraTreeWrite(t, nasDir, "a/file.txt", "x", oraTreeMTime)
		c := CheckEmptyDirs(src, nasDir)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "missing=[a/empty2]")
	})

	t.Run("fail_extra_empty_folder_on_nas", func(t *testing.T) {
		src, nasDir := buildSource(t), buildNAS(t)
		oraTreeDir(t, nasDir, "empty3")
		c := CheckEmptyDirs(src, nasDir)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "extra=[empty3]")
	})

	t.Run("fail_source_unreadable", func(t *testing.T) {
		c := CheckEmptyDirs(filepath.Join(t.TempDir(), "gone"), buildNAS(t))
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "source unreadable")
	})

	t.Run("fail_nas_unreadable", func(t *testing.T) {
		c := CheckEmptyDirs(buildSource(t), filepath.Join(t.TempDir(), "gone"))
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "nas unreadable")
	})
}

// TestLBORA20Frozen covers GO-TREE-03: a retired tree equals the snapshot taken at retirement.
func TestLBORA20Frozen(t *testing.T) {
	const label = "FY25-26"

	t.Run("pass_unchanged_full_and_cheap", func(t *testing.T) {
		root := oraTreeCopyOf(t)
		full, err := TakeTreeSnapshot(root, TreeFull)
		if err != nil {
			t.Fatal(err)
		}
		cheap, err := TakeTreeSnapshot(root, TreeCheap)
		if err != nil {
			t.Fatal(err)
		}
		oraWantVerdict(t, CheckFrozen(label, full, root), Pass)
		oraWantVerdict(t, CheckFrozen(label, cheap, root), Pass)
	})

	t.Run("fail_same_size_edit_in_full_mode", func(t *testing.T) {
		root := oraTreeCopyOf(t)
		full, err := TakeTreeSnapshot(root, TreeFull)
		if err != nil {
			t.Fatal(err)
		}
		oraTreeWrite(t, root, "a.txt", "ALPHA", oraTreeMTime)
		c := CheckFrozen(label, full, root)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "changed since snapshot")
		oraWantEvidence(t, c, "differing=[a.txt]")
	})

	t.Run("fail_added_file_in_cheap_mode", func(t *testing.T) {
		root := oraTreeCopyOf(t)
		cheap, err := TakeTreeSnapshot(root, TreeCheap)
		if err != nil {
			t.Fatal(err)
		}
		oraTreeWrite(t, root, "new.txt", "n", oraTreeMTime)
		c := CheckFrozen(label, cheap, root)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "files 3 (want 2)")
	})

	t.Run("fail_deleted_file_in_cheap_mode", func(t *testing.T) {
		root := oraTreeCopyOf(t)
		cheap, err := TakeTreeSnapshot(root, TreeCheap)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(root, "sub", "b.txt")); err != nil {
			t.Fatal(err)
		}
		oraWantVerdict(t, CheckFrozen(label, cheap, root), Fail)
	})

	t.Run("fail_root_unreadable", func(t *testing.T) {
		root := oraTreeCopyOf(t)
		cheap, err := TakeTreeSnapshot(root, TreeCheap)
		if err != nil {
			t.Fatal(err)
		}
		gone := filepath.Join(t.TempDir(), "gone")
		c := CheckFrozen(label, cheap, gone)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "unreadable")
	})

	t.Run("take_snapshot_rejects_unknown_mode", func(t *testing.T) {
		if _, err := TakeTreeSnapshot(oraTreeCopyOf(t), TreeMode("nope")); err == nil {
			t.Fatal("unknown mode accepted")
		}
	})
}

// TestLBORA21VersionsPlacement covers GO-TREE-04: stamp folders only under _versions, none inside the mirror.
func TestLBORA21VersionsPlacement(t *testing.T) {
	const stamp = "2026-12-01_0230_FY26-27"

	// newRoot returns a mirror root with the FY26-27 mirror folder holding one file.
	newRoot := func(t *testing.T) (root, mirror string) {
		t.Helper()
		root = t.TempDir()
		mirror = filepath.Join(root, "FY26-27")
		oraTreeWrite(t, mirror, "f.txt", "f", oraTreeMTime)
		return root, mirror
	}

	t.Run("pass_stamp_folders_under_versions_root", func(t *testing.T) {
		root, mirror := newRoot(t)
		vr := nas.VersionsRoot(root, nas.ModeFY)
		oraTreeWrite(t, vr, stamp+"/f.txt", "old", oraTreeMTime)
		c := CheckVersionsPlacement(root, mirror)
		oraWantVerdict(t, c, Pass)
	})

	t.Run("pass_no_versions_folder_yet", func(t *testing.T) {
		root, mirror := newRoot(t)
		oraWantVerdict(t, CheckVersionsPlacement(root, mirror), Pass)
	})

	t.Run("pass_mirror_folder_missing", func(t *testing.T) {
		root := t.TempDir()
		mirror := filepath.Join(root, "FY26-27")
		oraWantVerdict(t, CheckVersionsPlacement(root, mirror), Pass)
	})

	t.Run("fail_stamp_folder_inside_mirror", func(t *testing.T) {
		root, mirror := newRoot(t)
		oraTreeDir(t, mirror, stamp)
		c := CheckVersionsPlacement(root, mirror)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "stamp folder inside mirror")
	})

	t.Run("fail_versions_folder_inside_mirror_any_case", func(t *testing.T) {
		root, mirror := newRoot(t)
		oraTreeDir(t, mirror, "_VERSIONS")
		c := CheckVersionsPlacement(root, mirror)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "versions folder inside mirror")
	})

	t.Run("fail_child_does_not_parse_as_stamp", func(t *testing.T) {
		root, mirror := newRoot(t)
		oraTreeDir(t, nas.VersionsRoot(root, nas.ModeFY), "random-name")
		c := CheckVersionsPlacement(root, mirror)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "does not parse as stamp: random-name")
	})

	t.Run("fail_file_directly_in_versions_root", func(t *testing.T) {
		root, mirror := newRoot(t)
		oraTreeWrite(t, nas.VersionsRoot(root, nas.ModeFY), "stray.txt", "s", oraTreeMTime)
		c := CheckVersionsPlacement(root, mirror)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "file directly in versions root: stray.txt")
	})
}

// TestLBORA22VersionsPurge covers GO-TREE-05: no stamp folder younger than the retention is removed.
// Days are IST civil days: a stamp at 23:30 IST on day D is day D.
func TestLBORA22VersionsPurge(t *testing.T) {
	const (
		oldStamp      = "2026-12-01_0230_FY26-27" // 9 days old
		boundaryStamp = "2026-12-07_2330_FY26-27" // civil age 3 on 2026-12-10, equal to retention
		recentStamp   = "2026-12-08_0230_FY26-27" // civil age 2
		keptStamp     = "2026-12-09_0230_FY26-27" // civil age 1
	)
	now := time.Date(2026, 12, 10, 2, 0, 0, 0, buildinfo.IST())
	before := []string{oldStamp, boundaryStamp, recentStamp, keptStamp}

	// setup creates the versions root with the folders in present.
	setup := func(t *testing.T, present ...string) string {
		t.Helper()
		root := t.TempDir()
		vr := nas.VersionsRoot(root, nas.ModeFY)
		for _, p := range present {
			oraTreeDir(t, vr, p)
		}
		return root
	}

	t.Run("pass_only_stamps_older_than_retention_removed", func(t *testing.T) {
		root := setup(t, recentStamp, keptStamp)
		c := CheckVersionsPurge(root, before, 3, now)
		oraWantVerdict(t, c, Pass)
		observed, _ := c.Observed.(string)
		if !strings.Contains(observed, oldStamp) || !strings.Contains(observed, boundaryStamp) {
			t.Fatalf("observed %q should list the two removed stamps", observed)
		}
	})

	t.Run("pass_nothing_removed", func(t *testing.T) {
		root := setup(t, before...)
		oraWantVerdict(t, CheckVersionsPurge(root, before, 3, now), Pass)
	})

	t.Run("pass_versions_root_gone_and_all_old", func(t *testing.T) {
		root := t.TempDir()
		old := []string{oldStamp}
		oraWantVerdict(t, CheckVersionsPurge(root, old, 3, now), Pass)
	})

	t.Run("fail_recent_stamp_removed", func(t *testing.T) {
		root := setup(t, keptStamp)
		c := CheckVersionsPurge(root, before, 3, now)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, recentStamp+" removed at age 2 days (retention 3)")
	})

	t.Run("fail_removed_name_does_not_parse", func(t *testing.T) {
		root := setup(t, recentStamp, keptStamp)
		c := CheckVersionsPurge(root, []string{"not-a-stamp"}, 3, now)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "does not parse as stamp: not-a-stamp")
	})

	t.Run("fail_file_where_versions_folder_should_be", func(t *testing.T) {
		// A file named _versions is not a folder: nothing can be purged from it, and every listed stamp
		// must be reported as gone rather than silently kept.
		root := t.TempDir()
		oraTreeWrite(t, root, "_versions", "not a folder", oraTreeMTime)
		c := CheckVersionsPurge(root, before, 3, now)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, recentStamp+" removed at age 2 days")
	})
}
