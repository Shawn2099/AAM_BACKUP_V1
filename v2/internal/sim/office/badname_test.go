//go:build sim

package office

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/sim/scenario"
)

func TestBadNameAndFix(t *testing.T) {
	s := lane(t)
	f := newFixture(t, s)
	if err := f.a.Seed(); err != nil {
		t.Fatal(err)
	}
	now := dayStart(s).Add(11 * time.Hour)
	if err := f.a.officeEvent(scenario.Event{Actor: "office", Event: "bad_name", Params: map[string]any{"kind": "dot"}}, 1, 1, 1, now); err != nil {
		t.Fatal(err)
	}
	if len(f.a.badNames) != 1 || !strings.HasSuffix(f.a.badNames[0], ".") {
		t.Fatalf("bad names %v", f.a.badNames)
	}
	rel := f.a.badNames[0]
	p := filepath.Join(f.root.Dir(), filepath.FromSlash(rel))
	if _, err := os.Stat(longPrefix(p)); err != nil {
		t.Fatalf("the file with a trailing dot is not on disk: %v", err)
	}
	// Staff never pick it.
	for i := 0; i < 200; i++ {
		if f.a.pickFile(nil) == rel {
			t.Fatal("staff picked a bad name")
		}
	}
	if err := f.a.officeEvent(scenario.Event{Actor: "office", Event: "bad_name_fix"}, 2, 2, 2, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(f.a.badNames) != 0 {
		t.Fatalf("not fixed: %v", f.a.badNames)
	}
	if _, err := os.Stat(longPrefix(p)); err == nil {
		t.Fatal("the bad name is still there")
	}
}
