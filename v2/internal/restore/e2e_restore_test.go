package restore

// E2E-170 (04 FLOWS s16, F-RESTORE): aam restore never overwrites. The operator types a destination that already
// holds a.txt. The non-empty folder is refused and asked again, Enter takes the new RestoreRoot\<stamp> folder,
// and the copy runs with --ignore-existing. The pre-existing folder and its a.txt stay untouched.
//
// Rig: the RST-001 fixture (fakerclone scripted by the default rules, fakeWin elevated) with the scripted
// answers of ansCloudFYHappy, one line per prompt: cloud, FY26-27, Everything, destination, YES.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2E170_RestoreNeverOverwritesExistingFolder(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", true), cloudFYRules()...)

	existing := filepath.Join(f.base, "existing")
	if err := os.MkdirAll(existing, 0o750); err != nil {
		t.Fatal(err)
	}
	const keep = "keep-me"
	if err := os.WriteFile(filepath.Join(existing, "a.txt"), []byte(keep), 0o644); err != nil {
		t.Fatal(err)
	}

	// cloud, FY26-27, Everything, the existing folder (refused: not empty), Enter (default stamp folder), YES.
	f.answer("1\n1\n0\n" + existing + "\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	if !strings.Contains(f.out.String(), notEmptyMessage) {
		t.Errorf("the non-empty destination was not refused; out:\n%s", f.out.String())
	}

	copies := f.calls("copy")
	if len(copies) != 1 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	argv := copies[0].Argv
	if !containsStr(argv, "--ignore-existing") {
		t.Errorf("copy argv lacks --ignore-existing: %v", argv)
	}
	if len(argv) < 3 {
		t.Fatalf("copy argv too short: %v", argv)
	}
	newDest := filepath.Join(f.restoreRoot, restoreStamp)
	if argv[2] != newDest {
		t.Errorf("copy dest = %q, want the new stamp folder %q", argv[2], newDest)
	}
	if argv[2] == existing {
		t.Errorf("copy wrote into the pre-existing folder %q", existing)
	}
	if fi, err := os.Stat(newDest); err != nil || !fi.IsDir() {
		t.Errorf("new stamp folder %q was not created: %v", newDest, err)
	}

	if b, err := os.ReadFile(filepath.Join(existing, "a.txt")); err != nil || string(b) != keep {
		t.Errorf("pre-existing a.txt changed: %q, %v", b, err)
	}
}
