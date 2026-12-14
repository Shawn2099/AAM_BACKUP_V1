package source_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
	"aam/internal/source"
)

const fyReadmeName = "README_FY.txt"

// fyfTime returns an IST wall-clock instant for the FY folder tests.
func fyfTime(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, buildinfo.IST())
}

// mustFY parses a canonical FY name or fails the test.
func mustFY(t *testing.T, name string) fy.FY {
	t.Helper()
	f, err := fy.Parse(name)
	if err != nil {
		t.Fatalf("fy.Parse(%q): %v", name, err)
	}
	return f
}

// wantFY2627Readme is the README text (09 s6.9 step 5) for FY26-27 with the given "D Mon YYYY" date.
func wantFY2627Readme(dmy string) string {
	return "This folder is for the FY26-27 financial year (1 April 2026 to 31 March 2027).\r\n" +
		"It was created automatically by AAM Backup on " + dmy + ".\r\n" +
		"Everything saved in this folder is backed up every night.\r\n" +
		"You may keep or delete this note; the backup does not need it.\r\n"
}

// fyExists reports whether p exists (any type), following the OS's own name rules.
func fyExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// TestGRD220_CreateFYFolderWritesReadme checks that a missing FY folder is created one level
// deep under the parent, with README_FY.txt holding the exact CRLF text (09 s6.9 steps 3-5).
func TestGRD220_CreateFYFolderWritesReadme(t *testing.T) {
	parent := t.TempDir()
	f := mustFY(t, "FY26-27")
	now := fyfTime(2026, time.November, 29, 10, 0)

	res, err := source.CreateFYFolder(parent, f, now)
	if err != nil {
		t.Fatalf("CreateFYFolder err = %v, want nil", err)
	}
	if !res.Created {
		t.Errorf("Created = false, want true")
	}
	if !res.ReadmeWritten {
		t.Errorf("ReadmeWritten = false, want true (ReadmeErr = %v)", res.ReadmeErr)
	}
	if res.ReadmeErr != nil {
		t.Errorf("ReadmeErr = %v, want nil", res.ReadmeErr)
	}

	dir := filepath.Join(parent, "FY26-27")
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("FY folder %s: stat err=%v, want a directory", dir, err)
	}

	got, err := os.ReadFile(filepath.Join(dir, fyReadmeName))
	if err != nil {
		t.Fatalf("read README: %v", err)
	}
	want := wantFY2627Readme("29 Nov 2026")
	if string(got) != want {
		t.Errorf("README bytes = %q, want %q", got, want)
	}
	if string(got) != source.ReadmeText(f, now) {
		t.Errorf("README on disk differs from ReadmeText(f, now)")
	}
}

// TestGRD220_ReadmeTextFormat checks the pure README text rules: IST date, day without padding
// (decision: "D Mon YYYY" read as unpadded), ASCII, CRLF only, no BOM.
func TestGRD220_ReadmeTextFormat(t *testing.T) {
	f := mustFY(t, "FY26-27")
	cases := []struct {
		id   string
		now  time.Time
		want string
	}{
		{"GRD-220 exact text 2026-11-29 IST", fyfTime(2026, time.November, 29, 10, 0), wantFY2627Readme("29 Nov 2026")},
		{"GRD-220 IST date, UTC 2026-11-30T20:00Z is 1 Dec IST", time.Date(2026, time.November, 30, 20, 0, 0, 0, time.UTC), wantFY2627Readme("1 Dec 2026")},
		{"GRD-220 decision unpadded day 5", fyfTime(2026, time.December, 5, 9, 0), wantFY2627Readme("5 Dec 2026")},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			got := source.ReadmeText(f, c.now)
			if got != c.want {
				t.Errorf("ReadmeText = %q, want %q", got, c.want)
			}
			if strings.HasPrefix(got, "\xef\xbb\xbf") {
				t.Errorf("ReadmeText starts with a BOM")
			}
			for i := 0; i < len(got); i++ {
				if got[i] >= 0x80 {
					t.Fatalf("ReadmeText has non-ASCII byte 0x%02x at %d", got[i], i)
				}
				if got[i] == '\n' && (i == 0 || got[i-1] != '\r') {
					t.Fatalf("ReadmeText has a bare LF at %d", i)
				}
			}
		})
	}
}

// TestGRD221_ExistingFolderUntouched checks that an existing FY folder is reported as not created,
// gets no README, and keeps its contents. The Windows case-only-different name is a sub-case
// (NTFS is case-insensitive; elsewhere it is a different folder and is skipped).
func TestGRD221_ExistingFolderUntouched(t *testing.T) {
	f := mustFY(t, "FY26-27")
	now := fyfTime(2026, time.November, 29, 10, 0)

	t.Run("exact name exists", func(t *testing.T) {
		parent := t.TempDir()
		dir := filepath.Join(parent, "FY26-27")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		notes := filepath.Join(dir, "notes.txt")
		if err := os.WriteFile(notes, []byte("keep me"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		res, err := source.CreateFYFolder(parent, f, now)
		if err != nil {
			t.Fatalf("CreateFYFolder err = %v, want nil", err)
		}
		if res.Created {
			t.Errorf("Created = true, want false")
		}
		if res.ReadmeWritten {
			t.Errorf("ReadmeWritten = true, want false")
		}
		if fyExists(filepath.Join(dir, fyReadmeName)) {
			t.Errorf("README_FY.txt was written into an existing folder")
		}
		got, err := os.ReadFile(notes)
		if err != nil || string(got) != "keep me" {
			t.Errorf("existing file changed: data=%q err=%v", got, err)
		}
	})

	t.Run("different case on Windows", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("case-only name match needs a case-insensitive file system (Windows)")
		}
		parent := t.TempDir()
		if err := os.Mkdir(filepath.Join(parent, "fy26-27"), 0o755); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}

		res, err := source.CreateFYFolder(parent, f, now)
		if err != nil {
			t.Fatalf("CreateFYFolder err = %v, want nil", err)
		}
		if res.Created {
			t.Errorf("Created = true, want false (NTFS is case-insensitive)")
		}
		if res.ReadmeWritten || fyExists(filepath.Join(parent, "FY26-27", fyReadmeName)) {
			t.Errorf("README written into case-different existing folder")
		}
	})
}

// TestGRD222_ParentMissing checks that a missing parent gives ErrParentMissing and that the parent
// is never created (one level only, no MkdirAll). A parent that is a file counts as not a directory.
func TestGRD222_ParentMissing(t *testing.T) {
	f := mustFY(t, "FY26-27")
	now := fyfTime(2026, time.November, 29, 10, 0)

	t.Run("parent absent", func(t *testing.T) {
		parent := filepath.Join(t.TempDir(), "absent")
		res, err := source.CreateFYFolder(parent, f, now)
		if !errors.Is(err, source.ErrParentMissing) {
			t.Fatalf("err = %v, want ErrParentMissing", err)
		}
		if !reflect.DeepEqual(res, source.CreateResult{}) {
			t.Errorf("result = %+v, want zero value", res)
		}
		if fyExists(parent) {
			t.Errorf("parent was created; CreateFYFolder must not MkdirAll")
		}
	})

	t.Run("parent is a file", func(t *testing.T) {
		parent := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(parent, []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		_, err := source.CreateFYFolder(parent, f, now)
		if !errors.Is(err, source.ErrParentMissing) {
			t.Fatalf("err = %v, want ErrParentMissing", err)
		}
		if data, err := os.ReadFile(parent); err != nil || string(data) != "x" {
			t.Errorf("parent file changed: data=%q err=%v", data, err)
		}
	})
}

// TestGRD223_NameExistsAsFile checks that a plain file at the FY folder name gives ErrNotDir,
// the file is left alone, and no README is written.
func TestGRD223_NameExistsAsFile(t *testing.T) {
	parent := t.TempDir()
	clash := filepath.Join(parent, "FY26-27")
	if err := os.WriteFile(clash, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	res, err := source.CreateFYFolder(parent, mustFY(t, "FY26-27"), fyfTime(2026, time.November, 29, 10, 0))
	if !errors.Is(err, source.ErrNotDir) {
		t.Fatalf("err = %v, want ErrNotDir", err)
	}
	if res.Created || res.ReadmeWritten {
		t.Errorf("result = %+v, want Created and ReadmeWritten false", res)
	}
	if data, err := os.ReadFile(clash); err != nil || string(data) != "x" {
		t.Errorf("file at FY name changed: data=%q err=%v", data, err)
	}
}

// TestGRD225_ExistingReadmeNeverOverwritten checks that an README_FY.txt already present in an
// existing FY folder keeps its exact content (no overwrite, no append).
func TestGRD225_ExistingReadmeNeverOverwritten(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "FY26-27")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	const own = "my own note\r\n"
	readme := filepath.Join(dir, fyReadmeName)
	if err := os.WriteFile(readme, []byte(own), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	res, err := source.CreateFYFolder(parent, mustFY(t, "FY26-27"), fyfTime(2026, time.November, 29, 10, 0))
	if err != nil {
		t.Fatalf("CreateFYFolder err = %v, want nil", err)
	}
	if res.Created || res.ReadmeWritten {
		t.Errorf("result = %+v, want Created and ReadmeWritten false", res)
	}
	got, err := os.ReadFile(readme)
	if err != nil || string(got) != own {
		t.Errorf("README content = %q (err %v), want %q unchanged", got, err, own)
	}
}
