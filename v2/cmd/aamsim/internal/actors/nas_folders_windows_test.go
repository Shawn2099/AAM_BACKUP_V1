//go:build sim && windows

package actors

import (
	"os"
	"testing"

	"aam/internal/sim/labfile"
)

// The NAS root the product backs up to must be empty before the product's first run: a pre-made _versions inside it
// is a populated root with no marker (AAM-DST-10, every night blocked).
func TestPrepareNASFoldersLeavesRootEmpty(t *testing.T) {
	for _, mode := range []string{"year", "whole"} {
		root := t.TempDir()
		p, err := labfile.NewPlan("L01_x", -1, labfile.Roots{Lab: root, Src: root, Dest: root})
		if err != nil {
			t.Fatal(err)
		}
		if err := PrepareNASFolders(p, mode); err != nil {
			t.Fatal(err)
		}
		ents, err := os.ReadDir(p.NASMain)
		if err != nil || len(ents) != 0 {
			t.Fatalf("mode %s: NAS root %s: err %v, entries %d, want an existing empty folder", mode, p.NASMain, err, len(ents))
		}
		if mode == "whole" {
			if st, err := os.Stat(p.NASVersions); err != nil || !st.IsDir() {
				t.Fatalf("whole mode: versions parent %s not made: %v", p.NASVersions, err)
			}
		}
	}
}
