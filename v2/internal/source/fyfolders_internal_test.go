package source

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
)

// TestGRD224_ReadmeFailureIsNotFatal injects a failure into the README open seam (openReadme).
// Spec 09 GRD-224 says "pre-create a dir named README_FY.txt", but the FY folder is created by
// this call, so it is empty and a README path inside it cannot already exist. The seam is the
// only deterministic way to make the README write fail. The test also checks the open call:
// right path, O_CREATE|O_EXCL (GRD-225 mechanism).
func TestGRD224_ReadmeFailureIsNotFatal(t *testing.T) {
	orig := openReadme
	t.Cleanup(func() { openReadme = orig })

	parent := t.TempDir()
	wantPath := filepath.Join(parent, "FY26-27", "README_FY.txt")
	var gotName string
	var gotFlag int
	calls := 0
	openReadme = func(name string, flag int, perm os.FileMode) (*os.File, error) {
		calls++
		gotName, gotFlag = name, flag
		return nil, errors.New("injected README failure")
	}

	f, err := fy.Parse("FY26-27")
	if err != nil {
		t.Fatalf("fy.Parse: %v", err)
	}
	now := time.Date(2026, time.November, 29, 10, 0, 0, 0, buildinfo.IST())
	res, err := CreateFYFolder(parent, f, now)
	if err != nil {
		t.Fatalf("CreateFYFolder err = %v, want nil (README is best effort)", err)
	}
	if !res.Created {
		t.Errorf("Created = false, want true")
	}
	if res.ReadmeWritten {
		t.Errorf("ReadmeWritten = true, want false")
	}
	if res.ReadmeErr == nil {
		t.Errorf("ReadmeErr = nil, want the README failure")
	}
	if info, err := os.Stat(filepath.Dir(wantPath)); err != nil || !info.IsDir() {
		t.Errorf("FY folder missing after README failure: err=%v", err)
	}
	if calls != 1 {
		t.Fatalf("openReadme calls = %d, want 1", calls)
	}
	if gotName != wantPath {
		t.Errorf("openReadme path = %q, want %q", gotName, wantPath)
	}
	if gotFlag&os.O_CREATE == 0 || gotFlag&os.O_EXCL == 0 || gotFlag&os.O_WRONLY == 0 {
		t.Errorf("openReadme flags = %#x, want O_WRONLY|O_CREATE|O_EXCL", gotFlag)
	}
}
