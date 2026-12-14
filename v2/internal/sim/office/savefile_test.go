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

// save_file (F13): a new document in a client folder of the given year, of the given size; a year that does not
// exist is an event error, never a silent no-op.
func TestSaveFile(t *testing.T) {
	s := lane(t)
	f := newFixture(t, s)
	if err := f.a.Seed(); err != nil {
		t.Fatal(err)
	}
	now := dayStart(s).Add(11 * time.Hour)
	before := map[string]bool{}
	for p := range f.a.fidx {
		before[p] = true
	}
	ev := scenario.Event{Actor: "office", Event: "save_file", Params: map[string]any{"year": "FY25-26", "size": "3MB"}}
	if err := f.a.officeEvent(ev, 1, 1, 1, now); err != nil {
		t.Fatal(err)
	}
	var added []string
	for p := range f.a.fidx {
		if !before[p] {
			added = append(added, p)
		}
	}
	if len(added) != 1 || !strings.HasPrefix(added[0], "FY25-26/") || strings.Count(added[0], "/") < 2 {
		t.Fatalf("added %v, want one file in a FY25-26 client folder", added)
	}
	fi, err := os.Stat(filepath.Join(f.root.Dir(), filepath.FromSlash(added[0])))
	if err != nil || fi.Size() != 3<<20 {
		t.Fatalf("on disk: %v %v", fi, err)
	}
	if err := f.a.officeEvent(scenario.Event{Actor: "office", Event: "save_file", Params: map[string]any{"year": "FY19-20"}}, 1, 1, 1, now); err == nil {
		t.Fatal("a year with no folder must be an event error")
	}
}
