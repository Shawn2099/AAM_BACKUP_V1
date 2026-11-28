package nas

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// testNow is 2026-11-29 12:00 IST, the fixed clock for every purge row.
func testNow() time.Time {
	return time.Date(2026, time.November, 29, 12, 0, 0, 0, buildinfo.IST())
}

func istAt(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, buildinfo.IST())
}

// stampFor returns the `_versions` child name for a folder whose civil IST date is daysAgo days
// before now's IST date (negative = future). fy "" gives the whole_drive form.
func stampFor(now time.Time, daysAgo int, hhmm, fy string) string {
	d := now.In(buildinfo.IST())
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -daysAgo)
	name := day.Format("2006-01-02") + "_" + hhmm
	if fy != "" {
		name += "_" + fy
	}
	return name
}

// shortTempDir is a temp folder with a plain name. t.TempDir names carry subtest text (commas, spaces)
// that makes `cmd /c mklink /J` fail, so the junction rows use this instead.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "nasv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// newVersionsRoot makes a real temp `_versions` folder.
func newVersionsRoot(t *testing.T) string {
	t.Helper()
	vr := filepath.Join(shortTempDir(t), "_versions")
	if err := os.Mkdir(vr, 0o755); err != nil {
		t.Fatal(err)
	}
	return vr
}

// mkStampDir makes a real folder with one real file (a replaced file version) and returns its path.
func mkStampDir(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "replaced.bin"), []byte("old version"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// mkJunction creates a directory junction with `cmd /c mklink /J` as the doctor tests do; skips if it fails.
func mkJunction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("mklink /J unavailable on this PC: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
}

// mkSymlinkDir creates a directory symlink; skips if the PC refuses it (no privilege).
func mkSymlinkDir(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable on this PC: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
}

func mustExist(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); err != nil {
		t.Errorf("%s should still exist: %v", p, err)
	}
}

func mustBeGone(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("%s should be purged (stat err %v)", p, err)
	}
}

func assertPurged(t *testing.T, res PurgeResult, want ...string) {
	t.Helper()
	got := slices.Clone(res.Purged)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("Purged = %v, want %v", got, want)
	}
}

func failedNames(res PurgeResult) []string {
	var names []string
	for _, f := range res.Failed {
		names = append(names, f.Name)
	}
	return names
}

// TestNAS036_ParseStamp: the stamp pattern per mode, IST date and time, invalid dates rejected (s6.8).
func TestNAS036_ParseStamp(t *testing.T) {
	want := istAt(2026, time.November, 27, 1, 0)
	cases := []struct {
		name string
		mode string
		ok   bool
	}{
		{"2026-11-27_0100_FY26-27", ModeFY, true},
		{"2026-13-01_0100_FY26-27", ModeFY, false},
		{"2026-11-27_2500_FY26-27", ModeFY, false},
		{"2026-11-27_0100_FY26-27x", ModeFY, false},
		{"2026-11-27_0100", ModeFY, false},
		{"2026-11-27_0100", ModeWholeDrive, true},
		{"2026-11-27_0100_FY26-27", ModeWholeDrive, false},
		{"2026-02-30_0100", ModeWholeDrive, false},
		{"notes", ModeFY, false},
	}
	for _, c := range cases {
		t.Run(c.mode+"/"+c.name, func(t *testing.T) {
			got, ok := ParseStamp(c.name, c.mode)
			if ok != c.ok {
				t.Fatalf("ParseStamp(%q, %q) ok = %v, want %v", c.name, c.mode, ok, c.ok)
			}
			if ok && !got.Equal(want) {
				t.Errorf("ParseStamp(%q, %q) = %v, want %v (2026-11-27 01:00 IST)", c.name, c.mode, got, want)
			}
		})
	}
}

// TestNAS004_VersionsDirFY: fy mode --backup-dir is `<root>\_versions\<IST stamp>_<fy>` (s6.7).
func TestNAS004_VersionsDirFY(t *testing.T) {
	at := time.Date(2026, 11, 26, 19, 30, 0, 0, time.UTC) // 2026-11-27 01:00 IST
	got := VersionsDir(`\\nas01\b\Data`, ModeFY, "FY26-27", at)
	want := `\\nas01\b\Data\_versions\2026-11-27_0100_FY26-27`
	if got != want {
		t.Errorf("VersionsDir = %q, want %q", got, want)
	}
}

// TestNAS005_VersionsDirWholeDrive: whole_drive --backup-dir is a sibling `_versions` of the mirror (F12).
func TestNAS005_VersionsDirWholeDrive(t *testing.T) {
	at := time.Date(2026, 11, 26, 19, 30, 0, 0, time.UTC)
	got := VersionsDir(`\\nas01\b\Data`, ModeWholeDrive, "", at)
	want := `\\nas01\b\_versions\2026-11-27_0100`
	if got != want {
		t.Errorf("VersionsDir = %q, want %q", got, want)
	}
}

// TestNAS042_VersionsRootWholeDrive: whole_drive `_versions` lives in the PARENT of the mirror folder, and
// the purge of that folder only takes stamp folders without an FY suffix (s6.7, s6.8).
func TestNAS042_VersionsRootWholeDrive(t *testing.T) {
	pure := []struct{ root, mode, want string }{
		{`\\nas01\b\Data`, ModeWholeDrive, `\\nas01\b\_versions`},
		{`\\nas01\b\Data\Sub`, ModeWholeDrive, `\\nas01\b\Data\_versions`},
		{`\\nas01\b\Data`, ModeFY, `\\nas01\b\Data\_versions`},
	}
	for _, c := range pure {
		if got := VersionsRoot(c.root, c.mode); got != c.want {
			t.Errorf("VersionsRoot(%q, %q) = %q, want %q", c.root, c.mode, got, c.want)
		}
	}

	t.Run("purge on disk", func(t *testing.T) {
		now := testNow()
		base := t.TempDir()
		mirror := filepath.Join(base, "Data")
		if err := os.Mkdir(mirror, 0o755); err != nil {
			t.Fatal(err)
		}
		mkStampDir(t, mirror, "FY26-27")
		vr := VersionsRoot(mirror, ModeWholeDrive)
		if vr != filepath.Join(base, "_versions") {
			t.Fatalf("VersionsRoot = %q, want the sibling of the mirror", vr)
		}
		if err := os.Mkdir(vr, 0o755); err != nil {
			t.Fatal(err)
		}
		dueNoFY := mkStampDir(t, vr, stampFor(now, 100, "0100", ""))
		dueWithFY := mkStampDir(t, vr, stampFor(now, 100, "0100", "FY25-26"))

		res := PurgeVersions(vr, ModeWholeDrive, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		assertPurged(t, res, filepath.Base(dueNoFY))
		if res.Kept != 1 {
			t.Errorf("Kept = %d, want 1 (the FY-suffixed folder is not a whole_drive stamp)", res.Kept)
		}
		mustBeGone(t, dueNoFY)
		mustExist(t, dueWithFY)
		mustExist(t, filepath.Join(mirror, "FY26-27"))
	})
}

// TestNAS037_PurgeAgeBoundary: with retention 90, stamps 91 and 90 civil days old are purged; 89 days old
// and tomorrow are kept (s6.8, v1 `>=` parity). Age is civil IST days, not 24 h periods.
func TestNAS037_PurgeAgeBoundary(t *testing.T) {
	t.Run("retention 90 days", func(t *testing.T) {
		now := testNow()
		vr := newVersionsRoot(t)
		n91 := stampFor(now, 91, "0100", "FY25-26")
		n90 := stampFor(now, 90, "0100", "FY25-26")
		n89 := stampFor(now, 89, "0100", "FY26-27")
		nTomorrow := stampFor(now, -1, "0100", "FY26-27")
		for _, n := range []string{n91, n90, n89, nTomorrow} {
			mkStampDir(t, vr, n)
		}

		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		if res.Root != vr {
			t.Errorf("Root = %q, want %q", res.Root, vr)
		}
		if res.Skipped != "" {
			t.Errorf("Skipped = %q, want none", res.Skipped)
		}
		assertPurged(t, res, n91, n90)
		if res.Kept != 2 {
			t.Errorf("Kept = %d, want 2 (89 days old and tomorrow)", res.Kept)
		}
		if len(res.Failed) != 0 {
			t.Errorf("Failed = %v, want none", res.Failed)
		}
		mustBeGone(t, filepath.Join(vr, n91))
		mustBeGone(t, filepath.Join(vr, n90))
		mustExist(t, filepath.Join(vr, n89))
		mustExist(t, filepath.Join(vr, nTomorrow))
		mustExist(t, vr) // the _versions folder itself is never removed
	})

	t.Run("civil days, not 24 hour periods", func(t *testing.T) {
		// now is 00:10 IST. A stamp 90 civil days old at 23:00 is 89 days 1 h 10 min by duration; it must be purged.
		now := istAt(2026, time.November, 29, 0, 10)
		vr := newVersionsRoot(t)
		n90late := stampFor(now, 90, "2300", "FY25-26")
		n89early := stampFor(now, 89, "0005", "FY26-27")
		mkStampDir(t, vr, n90late)
		mkStampDir(t, vr, n89early)

		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		assertPurged(t, res, n90late)
		if res.Kept != 1 {
			t.Errorf("Kept = %d, want 1", res.Kept)
		}
		mustExist(t, filepath.Join(vr, n89early))
	})

	t.Run("evening UTC is the next IST day", func(t *testing.T) {
		// 2026-11-28 18:40 UTC is 2026-11-29 00:10 IST. Age must use the IST date: 90 days old is purged.
		now := time.Date(2026, time.November, 28, 18, 40, 0, 0, time.UTC)
		vr := newVersionsRoot(t)
		n90 := stampFor(now, 90, "0100", "FY25-26")
		n89 := stampFor(now, 89, "0100", "FY26-27")
		mkStampDir(t, vr, n90)
		mkStampDir(t, vr, n89)

		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		assertPurged(t, res, n90)
		mustExist(t, filepath.Join(vr, n89))
	})
}

// TestNAS038_PurgeKeeps: files, non-matching names, links and junctions are never purged, and a link
// whose name is due is kept without touching the folder it points at.
func TestNAS038_PurgeKeeps(t *testing.T) {
	now := testNow()
	due := stampFor(now, 400, "0100", "FY25-26")

	t.Run("file and non-matching names kept", func(t *testing.T) {
		vr := newVersionsRoot(t)
		stray := filepath.Join(vr, due) // a FILE with a due-looking name
		if err := os.WriteFile(stray, []byte("stray"), 0o644); err != nil {
			t.Fatal(err)
		}
		mkStampDir(t, vr, "notes")
		mkStampDir(t, vr, "2026-11-27_2500_FY26-27")

		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		assertPurged(t, res)
		if res.Kept != 3 {
			t.Errorf("Kept = %d, want 3", res.Kept)
		}
		mustExist(t, stray)
		mustExist(t, filepath.Join(vr, "notes"))
	})

	t.Run("junction with a due name kept, target untouched", func(t *testing.T) {
		vr := newVersionsRoot(t)
		outside := shortTempDir(t)
		keep := filepath.Join(outside, "keep.txt")
		if err := os.WriteFile(keep, []byte("not ours"), 0o644); err != nil {
			t.Fatal(err)
		}
		mkJunction(t, filepath.Join(vr, due), outside)

		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		assertPurged(t, res)
		if res.Kept != 1 {
			t.Errorf("Kept = %d, want 1", res.Kept)
		}
		mustExist(t, outside)
		mustExist(t, keep)
	})

	t.Run("symlink with a due name kept, target untouched", func(t *testing.T) {
		vr := newVersionsRoot(t)
		outside := shortTempDir(t)
		keep := filepath.Join(outside, "keep.txt")
		if err := os.WriteFile(keep, []byte("not ours"), 0o644); err != nil {
			t.Fatal(err)
		}
		mkSymlinkDir(t, filepath.Join(vr, due), outside)

		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		assertPurged(t, res)
		if res.Kept != 1 {
			t.Errorf("Kept = %d, want 1", res.Kept)
		}
		mustExist(t, outside)
		mustExist(t, keep)
	})
}

// TestNAS039_PurgeConfinement: a due folder that holds a junction to a folder outside `_versions` is
// removed, but the link is removed as a link and the outside file survives (os.Root confinement).
func TestNAS039_PurgeConfinement(t *testing.T) {
	now := testNow()
	vr := newVersionsRoot(t)
	outside := shortTempDir(t)
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("not ours"), 0o644); err != nil {
		t.Fatal(err)
	}
	dueName := stampFor(now, 400, "0100", "FY25-26")
	due := mkStampDir(t, vr, dueName)
	mkJunction(t, filepath.Join(due, "link"), outside)

	res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
	assertPurged(t, res, dueName)
	if len(res.Failed) != 0 {
		t.Errorf("Failed = %v, want none", res.Failed)
	}
	mustBeGone(t, due)
	mustExist(t, outside)
	mustExist(t, keep)
}

// TestNAS040_PurgeSkips: absent folder, SKEWED clock (nothing removed), UNVERIFIED clock (runs), and a
// `_versions` path that is a file (unreadable).
func TestNAS040_PurgeSkips(t *testing.T) {
	now := testNow()
	due := stampFor(now, 400, "0100", "FY25-26")

	t.Run("versions folder absent", func(t *testing.T) {
		vr := filepath.Join(t.TempDir(), "_versions")
		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		if res.Skipped != "absent" {
			t.Errorf("Skipped = %q, want absent", res.Skipped)
		}
		assertPurged(t, res)
		if len(res.Failed) != 0 {
			t.Errorf("Failed = %v, want none", res.Failed)
		}
	})

	t.Run("clock SKEWED removes nothing", func(t *testing.T) {
		vr := newVersionsRoot(t)
		dueDir := mkStampDir(t, vr, due)
		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockSkewed})
		if res.Skipped != "clock_skewed" {
			t.Errorf("Skipped = %q, want clock_skewed", res.Skipped)
		}
		assertPurged(t, res)
		mustExist(t, dueDir)
	})

	t.Run("clock UNVERIFIED still runs", func(t *testing.T) {
		vr := newVersionsRoot(t)
		dueDir := mkStampDir(t, vr, due)
		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockUnverified})
		if res.Skipped != "" {
			t.Errorf("Skipped = %q, want none", res.Skipped)
		}
		assertPurged(t, res, due)
		mustBeGone(t, dueDir)
	})

	t.Run("versions path is a file", func(t *testing.T) {
		vr := filepath.Join(t.TempDir(), "_versions")
		if err := os.WriteFile(vr, []byte("not a folder"), 0o644); err != nil {
			t.Fatal(err)
		}
		res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
		if res.Skipped != "unreadable" {
			t.Errorf("Skipped = %q, want unreadable", res.Skipped)
		}
		if len(res.Failed) != 1 || res.Failed[0].Error == "" {
			t.Errorf("Failed = %+v, want one entry with the error text", res.Failed)
		}
	})
}

// TestNAS041_PurgePartialFailure: a due folder that cannot be removed (a file in it is open without
// delete sharing) is listed in Failed; the other due folder is still purged and the run continues.
func TestNAS041_PurgePartialFailure(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the open-handle lock is a Windows sharing rule")
	}
	now := testNow()
	vr := newVersionsRoot(t)
	lockedName := stampFor(now, 400, "0100", "FY25-26")
	okName := stampFor(now, 401, "0100", "FY25-26")
	locked := mkStampDir(t, vr, lockedName)
	mkStampDir(t, vr, okName)

	// Registered after newVersionsRoot's TempDir cleanup, so the handle closes before the tree is removed.
	f, err := os.Open(filepath.Join(locked, "replaced.bin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })

	res := PurgeVersions(vr, ModeFY, 90, PurgeInput{Now: now, ClockResult: ClockOK})
	assertPurged(t, res, okName)
	if got := failedNames(res); !slices.Equal(got, []string{lockedName}) {
		t.Fatalf("Failed names = %v, want [%s]", got, lockedName)
	}
	if res.Failed[0].Error == "" {
		t.Errorf("Failed[0].Error is empty, want the removal error")
	}
	mustExist(t, locked)
	mustBeGone(t, filepath.Join(vr, okName))
	mustExist(t, vr)
}
