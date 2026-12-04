//go:build sim && windows

package office

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/sim/scenario"
)

// TestMassDeleteReachesCount: the L00e lane's mistake on day 2 deletes at least the asked number of files of a seeded year (enough to pass the large-deletion limit of 20).
func TestMassDeleteReachesCount(t *testing.T) {
	s, err := scenario.Load(filepath.Join("..", "scenarios", "L00e_demo_cut_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, s)
	if err := f.a.Seed(); err != nil {
		t.Fatal(err)
	}
	f.a.started = true
	var cl []string
	for _, c := range f.a.clients {
		if strings.HasPrefix(c, "FY26-27/") {
			cl = append(cl, fmt.Sprintf("%s=%d", c, len(f.a.filesUnder(c))))
		}
	}
	t.Logf("clients %v", cl)
	// Count only names the product copies (not Thumbs.db, desktop.ini, ~$ or .tmp files): those are what the
	// destination's deletion count sees. The limit is 20 for a year of under 200 files; the lane asks for
	// files = 34, so a margin remains for files staff add or a busy folder skipped.
	backed := func() int {
		n := 0
		for _, p := range f.a.filesUnder("FY26-27") {
			if !isExcludedName(path.Base(p)) {
				n++
			}
		}
		return n
	}
	var want int64
	for _, e := range s.Events {
		if e.Event == "mass_delete" {
			want = int64(e.ParamInt("files", 0))
		}
	}
	before := backed()
	if err := f.a.massDelete("FY26-27", int(want), dayStart(s).Add(40*time.Hour)); err != nil {
		t.Fatal(err)
	}
	after := backed()
	t.Logf("FY26-27 copied files %d -> %d (asked %d)", before, after, want)
	if before-after <= 25 {
		t.Fatalf("deleted %d copied files, want over 25 (limit 20 plus a margin)", before-after)
	}
}
