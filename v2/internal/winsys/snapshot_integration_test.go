//go:build integration && windows

// Real VSS tests (ARCHITECTURE s5, proof at phase B). Run elevated or as SYSTEM on Windows Server 2016.
//
// Environment:
//
//	AAM_INT_VSS_VOLUME  volume to snapshot, e.g. E:\ (required by every test here except the list check)
//	AAM_INT_VSS_SRC     lab folder on that volume read through the snapshot, e.g. E:\aam_b1\src (optional)
//	AAM_INT_VSS_HELD    file below AAM_INT_VSS_SRC held open exclusively by another process (optional)
//	AAM_INT_VSS_LONG    file below AAM_INT_VSS_SRC whose full path is longer than 260 characters (optional)
//	AAM_INT_VSS_UNICODE file below AAM_INT_VSS_SRC with a non-ASCII (Malayalam) name (optional)
//	AAM_INT_VSS_LIST    1 = run only the read-only list and shadow-storage check (no volume needed)
//
// Only snapshots made by these tests are deleted, by the ID they returned.
package winsys_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"aam/internal/winsys"
)

var (
	reIntDevice = regexp.MustCompile(`^\\\\\?\\GLOBALROOT\\Device\\HarddiskVolumeShadowCopy\d+$`)
	reIntGUID   = regexp.MustCompile(`^\\\\\?\\Volume\{[0-9a-fA-F-]{36}\}\\$`)
)

func intVolume(t *testing.T) string {
	t.Helper()
	v := os.Getenv("AAM_INT_VSS_VOLUME")
	if v == "" {
		t.Skip("set AAM_INT_VSS_VOLUME (e.g. E:\\) to run real VSS tests")
	}
	return v
}

func TestINT_VSS_001_ListAndStorage(t *testing.T) {
	if os.Getenv("AAM_INT_VSS_LIST") != "1" {
		intVolume(t)
	}
	ctx := context.Background()
	v := winsys.VSS{}
	t0 := time.Now()
	list, err := v.ListSnapshots(ctx)
	t.Logf("ListSnapshots: %d snapshots, err %v, %v", len(list), err, time.Since(t0).Round(time.Millisecond))
	if errors.Is(err, winsys.ErrSnapOutput) {
		t.Fatalf("script output unreadable: %v", err)
	}
	for _, s := range list {
		t.Logf("  %s %s %s %s", s.ID, s.Volume, s.DevicePath, s.CreatedAt.Format(time.RFC3339))
	}
	st, serr := v.ShadowStorage(ctx, "")
	if errors.Is(serr, winsys.ErrSnapOutput) {
		t.Fatalf("storage output unreadable: %v", serr)
	}
	for _, s := range st {
		t.Logf("  storage for %s (%s) on %s (%s): used %d allocated %d max %d unbounded %v", s.VolumeName, s.Volume, s.DiffVolumeName, s.DiffVolume, s.Used, s.Allocated, s.Max, s.MaxUnbounded)
	}
	t.Logf("ShadowStorage: %d associations, err %v", len(st), serr)
	if os.Getenv("AAM_INT_VSS_VOLUME") != "" && (err != nil || serr != nil) {
		t.Fatalf("elevated run must list: %v / %v", err, serr)
	}
}

func TestINT_VSS_002_VolumeOf(t *testing.T) {
	vol := intVolume(t)
	vi, err := winsys.VolumeOf(vol)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("VolumeOf(%s) = %+v serial %s", vol, vi, vi.SerialText())
	if vi.CannotSnapshot != "" || !strings.EqualFold(vi.Mount, vol) || !reIntGUID.MatchString(vi.GUIDPath) || vi.Serial == 0 || vi.DriveType != "fixed" {
		t.Fatalf("unexpected volume info %+v", vi)
	}
	src := os.Getenv("AAM_INT_VSS_SRC")
	if src == "" {
		return
	}
	si, err := winsys.VolumeOf(src)
	if err != nil || si.GUIDPath != vi.GUIDPath || si.Serial != vi.Serial {
		t.Fatalf("VolumeOf(%s) = %+v, %v", src, si, err)
	}
	// A junction on another volume pointing at the source resolves to the source's volume (B4).
	link := filepath.Join(t.TempDir(), "src_link")
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, src).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	defer os.Remove(link)
	ji, err := winsys.VolumeOf(link)
	if err != nil || ji.GUIDPath != vi.GUIDPath || !strings.EqualFold(ji.RealPath, src) {
		t.Fatalf("VolumeOf(junction %s) = %+v, %v", link, ji, err)
	}
	t.Logf("junction %s -> real %s on %s", link, ji.RealPath, ji.Mount)
}

func mustDelete(t *testing.T, v winsys.VSS, id string) {
	t.Helper()
	if err := v.DeleteSnapshot(context.Background(), id); err != nil {
		t.Errorf("cleanup delete %s: %v", id, err)
	}
}

func TestINT_VSS_003_CreateReadDelete(t *testing.T) {
	vol := intVolume(t)
	ctx := context.Background()
	v := winsys.VSS{}
	vi, err := winsys.VolumeOf(vol)
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range []struct{ name, arg string }{{"guid", vi.GUIDPath}, {"mount", vi.Mount}} {
		t.Run(form.name, func(t *testing.T) {
			t0 := time.Now()
			snap, err := v.CreateSnapshot(ctx, form.arg)
			took := time.Since(t0)
			if snap.ID != "" {
				t.Cleanup(func() { mustDelete(t, v, snap.ID) })
			}
			if err != nil {
				t.Fatalf("CreateSnapshot(%s): %v", form.arg, err)
			}
			t.Logf("created %s device %s volume %s at %s in %v", snap.ID, snap.DevicePath, snap.Volume, snap.CreatedAt.Format(time.RFC3339), took.Round(time.Millisecond))
			if !reIntDevice.MatchString(snap.DevicePath) || !winsys.SameVolume(snap.Volume, vi.GUIDPath) || time.Since(snap.CreatedAt) > 10*time.Minute {
				t.Fatalf("unexpected snapshot %+v", snap)
			}
			if ex, err := v.SnapshotExists(ctx, snap.ID); !ex || err != nil {
				t.Fatalf("SnapshotExists = (%v, %v)", ex, err)
			}
			root, err := winsys.SnapshotPath(snap, vi.Mount, vi.Mount)
			if err != nil || !strings.HasSuffix(root, `\`) {
				t.Fatalf("root path = (%q, %v)", root, err)
			}
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatalf("os.ReadDir(%s): %v", root, err)
			}
			t.Logf("os.ReadDir(%s): %d entries", root, len(entries))
			if src := os.Getenv("AAM_INT_VSS_SRC"); src != "" && form.name == "guid" {
				readThrough(t, snap, vi, src)
			}
			if form.name == "guid" {
				// With a snapshot present the volume has a shadow storage association: parse a real one.
				st, err := v.ShadowStorage(ctx, vi.GUIDPath)
				if err != nil || len(st) == 0 {
					t.Fatalf("ShadowStorage(%s) = (%+v, %v)", vi.GUIDPath, st, err)
				}
				for _, s := range st {
					t.Logf("storage for %s (%s) on %s (%s): used %d allocated %d max %d unbounded %v", s.VolumeName, s.Volume, s.DiffVolumeName, s.DiffVolume, s.Used, s.Allocated, s.Max, s.MaxUnbounded)
					if !strings.EqualFold(s.VolumeName, vi.Mount) || !reIntGUID.MatchString(s.DiffVolume) || s.DiffVolumeName == "" || s.Max == 0 {
						t.Errorf("storage row not fully read: %+v", s)
					}
				}
			}

			t1 := time.Now()
			if err := v.DeleteSnapshot(ctx, snap.ID); err != nil {
				t.Fatalf("DeleteSnapshot: %v", err)
			}
			t.Logf("deleted %s in %v", snap.ID, time.Since(t1).Round(time.Millisecond))
			if ex, err := v.SnapshotExists(ctx, snap.ID); ex || err != nil {
				t.Fatalf("after delete SnapshotExists = (%v, %v)", ex, err)
			}
			if err := v.DeleteSnapshot(ctx, snap.ID); err != nil {
				t.Fatalf("second delete of a gone ID: %v", err)
			}
			if _, err := os.ReadDir(root); err == nil {
				t.Errorf("snapshot path still readable after delete")
			}
		})
	}
}

// readThrough walks the source inside the snapshot with Go's own calls (open question in ARCHITECTURE s5).
func readThrough(t *testing.T, snap winsys.Snapshot, vi winsys.VolumeInfo, src string) {
	t.Helper()
	real, err := winsys.ResolveFinalPath(src)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := winsys.SnapshotPath(snap, vi.Mount, real)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sp); err != nil {
		t.Fatalf("os.Stat(%s): %v", sp, err)
	}
	files, bytes, maxLen := 0, int64(0), 0
	err = filepath.WalkDir(sp, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.Copy(io.Discard, f)
		if err != nil {
			return err
		}
		files++
		bytes += n
		for _, r := range p {
			if r > 127 {
				t.Logf("non-ASCII name read through the snapshot: %s (%d bytes)", p, n)
				break
			}
		}
		if l := len([]rune(p)); l > maxLen {
			maxLen = l
		}
		return nil
	})
	if err != nil {
		t.Fatalf("filepath.WalkDir(%s): %v", sp, err)
	}
	t.Logf("WalkDir through snapshot %s: %d files, %d bytes, longest path %d characters", sp, files, bytes, maxLen)
	if files == 0 {
		t.Fatal("no files read through the snapshot")
	}
	check := func(env, what string) {
		rel := os.Getenv(env)
		if rel == "" {
			return
		}
		live := filepath.Join(real, rel)
		inSnap := sp + `\` + rel
		b, err := os.ReadFile(inSnap)
		if err != nil {
			t.Fatalf("%s: read %s through the snapshot: %v", what, inSnap, err)
		}
		sum := sha256.Sum256(b)
		_, liveErr := os.ReadFile(`\\?\` + live)
		t.Logf("%s: %s read through the snapshot, %d bytes, sha256 %x; live read error: %v", what, rel, len(b), sum[:6], liveErr)
	}
	check("AAM_INT_VSS_HELD", "held file")
	check("AAM_INT_VSS_LONG", "long path")
	check("AAM_INT_VSS_UNICODE", "unicode name")
	if os.Getenv("AAM_INT_VSS_HELD") != "" {
		if _, err := os.ReadFile(filepath.Join(real, os.Getenv("AAM_INT_VSS_HELD"))); err == nil {
			t.Errorf("held file is readable live: the holder is not holding it, the lock proof is void")
		}
	}
}

func TestINT_VSS_004_BadInputsStartNothing(t *testing.T) {
	intVolume(t)
	ctx := context.Background()
	v := winsys.VSS{}
	if err := v.DeleteSnapshot(ctx, "{6A1B2C3D-0000-4E5F-8A9B-0123456789AB}' ; vssadmin delete shadows /all /quiet ; '"); !errors.Is(err, winsys.ErrSnapBadID) {
		t.Fatalf("hostile ID = %v", err)
	}
	// An ID that never existed: success.
	if err := v.DeleteSnapshot(ctx, "{00000000-0000-0000-0000-0000000000AA}"); err != nil {
		t.Fatalf("delete of an unknown ID = %v", err)
	}
	var other *winsys.ErrSnapOther
	if _, err := v.CreateSnapshot(ctx, `Q:\`); err == nil || !(errors.As(err, &other) || errors.Is(err, winsys.ErrSnapUnavailable)) {
		t.Fatalf("create on a missing volume = %v", err)
	} else {
		t.Logf("create on missing volume Q:\\ = %v", err)
	}
}
