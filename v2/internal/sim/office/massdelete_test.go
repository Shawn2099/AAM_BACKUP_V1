//go:build sim && windows

package office

import (
	"fmt"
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
	before := len(f.a.filesUnder("FY26-27"))
	if err := f.a.massDelete("FY26-27", 25, dayStart(s).Add(40*time.Hour)); err != nil {
		t.Fatal(err)
	}
	after := len(f.a.filesUnder("FY26-27"))
	t.Logf("FY26-27 files %d -> %d", before, after)
	if before-after < 25 {
		t.Fatalf("deleted %d, want at least 25", before-after)
	}
}
