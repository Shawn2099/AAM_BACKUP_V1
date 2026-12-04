//go:build sim

package labfile

import (
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/sim/ledger"
)

// TestPurgeRootsRemoteIncludesCloudLane (H6): a remote-NAS lane keeps its cloud stand-in on the destination
// drive, outside the NAS folder (which is on the share). That folder must be a purge root, or the ledger
// refuses every cloud event ("outside the lane's lab folders") and --purge leaves the stand-in behind. The
// first three roots keep their positions (remote_nas_test.go asserts index 2).
func TestPurgeRootsRemoteIncludesCloudLane(t *testing.T) {
	p, err := NewPlan("L20_two_year_remote", -1, DefaultRoots)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.UseRemoteNAS(`\\HOST\aam_nas\aam_sim_L20`, `HOST\aambackup`); err != nil {
		t.Fatal(err)
	}
	roots := p.PurgeRoots()
	want := []string{`C:\aam_sim\L20`, `E:\aam_sim\L20`, `\\HOST\aam_nas\aam_sim_L20`, `F:\aam_sim\L20`}
	if len(roots) != len(want) {
		t.Fatalf("roots %v, want %v", roots, want)
	}
	for i := range want {
		if !strings.EqualFold(roots[i], want[i]) {
			t.Errorf("root[%d] = %s, want %s (new roots are appended, never inserted)", i, roots[i], want[i])
		}
	}
	// The cloud stand-in root and a file in it are inside the lane's folders.
	g := ledger.Guard{Prefix: p.Prefix, Roots: p.PurgeRoots()}
	for _, in := range []string{p.CloudRoot, filepath.Join(p.CloudRoot, ".AAM_TARGET_MOUNTED"), p.CloudKey, filepath.Join(p.Bin, "rclone.exe")} {
		if !g.Inside(in) {
			t.Errorf("%s is outside the lane's folders", in)
		}
	}
	// Nothing outside the lane: not the destination drive, aam_sim, the share, another lane, a neighbour.
	for _, out := range []string{`F:\`, `F:\aam_sim`, `F:\aam_sim\L21\cloud`, `F:\aam_sim_x`, `F:\aam_sim\L20x\cloud`, `\\HOST\aam_nas`,
		`\\HOST\aam_nas\FY26-27`, `\\HOST\aam_nas\aam_sim_L21`, `C:\AAMBackup`, `F:\aam_sim\L20\..\L21`, `F:\aam_sim\L20_evidence`} {
		if g.Inside(out) {
			t.Errorf("%s is inside the lane's folders", out)
		}
	}
}

// TestPurgeAllowed: --purge removes only folders that are the lane's own, whatever the plan lists.
func TestPurgeAllowed(t *testing.T) {
	for _, remote := range []bool{false, true} {
		p, err := NewPlan("L20_two_year_remote", -1, DefaultRoots)
		if err != nil {
			t.Fatal(err)
		}
		if remote {
			if err := p.UseRemoteNAS(`\\HOST\aam_nas\aam_sim_L20`, `HOST\aambackup`); err != nil {
				t.Fatal(err)
			}
		}
		for _, r := range p.PurgeRoots() {
			if !p.PurgeAllowed(r) {
				t.Errorf("remote=%v: own root %s not allowed", remote, r)
			}
			if strings.EqualFold(filepath.Clean(r), filepath.Clean(DefaultRoots.Dest)) || filepath.Dir(filepath.Clean(r)) == filepath.Clean(r) {
				t.Errorf("remote=%v: root %s is a drive or the aam_sim folder", remote, r)
			}
		}
		for _, bad := range []string{`F:\`, `F:\aam_sim`, `E:\aam_sim`, `C:\aam_sim`, `C:\`, `\\HOST\aam_nas`, `\\HOST\aam_nas\aam_sim_L99`,
			`F:\aam_sim\L21`, `F:\aam_sim\L20\cloud`, `F:\aam_sim\L20\..`, `C:\AAMBackup`, ``, `.`} {
			if p.PurgeAllowed(bad) {
				t.Errorf("remote=%v: %q allowed", remote, bad)
			}
		}
	}
	// A plan whose root list was wrongly extended still cannot purge the drive: PurgeAllowed checks the name.
	p, _ := NewPlan("L20_two_year_remote", -1, Roots{Lab: `C:\aam_sim`, Src: `E:\aam_sim`, Dest: `F:\`})
	p.CloudRoot = `F:\cloud`
	for _, r := range p.PurgeRoots() {
		if p.PurgeAllowed(r) && (filepath.Dir(r) == r || !strings.EqualFold(filepath.Base(r), p.Short)) && !strings.EqualFold(r, p.Base) {
			t.Errorf("purge allowed for %s", r)
		}
	}
}
