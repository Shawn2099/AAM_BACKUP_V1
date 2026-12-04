//go:build sim

package rehearse

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/scenario"
)

func lanePlan(t *testing.T, s *scenario.Scenario) labfile.Plan {
	t.Helper()
	p, err := labfile.NewPlan(s.Lane.Name, s.LabIndex(), labfile.DefaultRoots)
	if err != nil {
		t.Fatal(err)
	}
	if s.Lab.NAS == "remote" {
		if err := p.UseRemoteNAS(s.Lab.NASPath, s.Lab.NASUser); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func distinctEvents(s *scenario.Scenario) [][2]string {
	seen := map[string]bool{}
	var out [][2]string
	for _, e := range s.Events {
		if k := e.Actor + " " + e.Event; !seen[k] {
			seen[k] = true
			out = append(out, [2]string{e.Actor, e.Event})
		}
	}
	return out
}

// TestDryPlayL20Events plays every event kind of the two-year lane's calendar against the lane's own plan
// (the real remote-NAS folder, the real lab roots) and fails when an event has no way to play or when the
// ledger would refuse anything it records. This is the check that would have caught H6 (internet_down:
// "outside the lane's lab folders") on day 1 instead of day 13.
func TestDryPlayL20Events(t *testing.T) {
	for _, name := range []string{"L20_two_year_remote.toml", "L20b_two_year_remote.toml", "L20c_two_year_remote.toml"} {
		t.Run(name, func(t *testing.T) { dryPlayL20(t, name) })
	}
}

func dryPlayL20(t *testing.T, name string) {
	s, err := scenario.Load(filepath.Join("..", "scenarios", name))
	if err != nil {
		t.Fatal(err)
	}
	p := lanePlan(t, s)
	if !p.NASRemote {
		t.Fatal("L20 is a remote-NAS lane")
	}
	kinds := distinctEvents(s)
	if len(kinds) < 20 {
		t.Fatalf("only %d event kinds read from the calendar", len(kinds))
	}
	for _, k := range kinds {
		actor, event := k[0], k[1]
		refused, err := Refusals(p, actor, event)
		if err != nil {
			t.Errorf("%s %s cannot play: %v", actor, event, err)
			continue
		}
		for _, r := range refused {
			t.Errorf("%s %s: the ledger refuses: %s", actor, event, r)
		}
	}
	// The events that matter most record something: a rehearsal that records nothing for them would pass
	// for the wrong reason.
	for _, k := range []string{"server internet_down", "server off", "nas unreachable"} {
		f := strings.Fields(k)
		in, err := For(p, f[0], f[1])
		if err != nil || len(in) == 0 {
			t.Errorf("%s: %v %v", k, in, err)
		}
	}
	if in, _ := For(p, "server", "internet_down"); !hasIntent(in, ledger.KindACL, p.CloudRoot) {
		t.Errorf("internet_down must reach the cloud stand-in root %s: %v", p.CloudRoot, in)
	}
}

// TestDryPlayWouldHaveCaughtH6: with the purge roots of before the fix (no folder for the cloud stand-in on
// the destination drive) the same dry play refuses internet_down. Guards the test itself.
func TestDryPlayWouldHaveCaughtH6(t *testing.T) {
	s, err := scenario.Load(filepath.Join("..", "scenarios", "L20_two_year_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	p := lanePlan(t, s)
	g := GuardFor(p)
	g.Roots = g.Roots[:3]
	in, err := For(p, "server", "internet_down")
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, i := range in {
		if g.Check(i.Kind, i.Name) != nil {
			refused++
		}
	}
	if refused != 1 {
		t.Fatalf("with 3 roots the guard should refuse exactly the cloud stand-in ACL, refused %d of %v", refused, in)
	}
}

// TestDryPlayEveryScenario: whatever the scenario, a plan's own events are never refused by its own ledger
// guard. (Events with no rehearsal entry are reported only for L20, whose calendar must play to the end.)
func TestDryPlayEveryScenario(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "scenarios", "*.toml"))
	if len(files) == 0 {
		t.Fatal("no scenarios found")
	}
	for _, f := range files {
		s, err := scenario.Load(f)
		if err != nil {
			continue // a scenario that does not load is another test's business
		}
		p := lanePlan(t, s)
		for _, k := range distinctEvents(s) {
			refused, err := Refusals(p, k[0], k[1])
			if err != nil {
				continue
			}
			for _, r := range refused {
				t.Errorf("%s: %s %s: the ledger refuses: %s", filepath.Base(f), k[0], k[1], r)
			}
		}
	}
}

// TestRehearsedPathsStayInTheLane: every name a rehearsed event records is the lane's own, on a stand-in plan
// and a remote plan alike, and none lies in a folder that is not a purge root's descendant.
func TestRehearsedPathsStayInTheLane(t *testing.T) {
	for _, remote := range []bool{false, true} {
		p, err := labfile.NewPlan("L20_two_year_remote", 20, labfile.DefaultRoots)
		if err != nil {
			t.Fatal(err)
		}
		if remote {
			if err := p.UseRemoteNAS(`\\HOST\aam_nas\aam_sim_L20`, `HOST\aambackup`); err != nil {
				t.Fatal(err)
			}
		}
		for _, k := range [][2]string{{"server", "off"}, {"server", "antivirus"}, {"server", "internet_down"}, {"cloud", "unreachable"},
			{"cloud", "key_removed"}, {"cloud", "marker_removed"}, {"nas", "unreachable"}, {"nas", "off"}} {
			if remote && k == [2]string{"nas", "off"} {
				continue
			}
			if !remote && k == [2]string{"nas", "unreachable"} {
				continue
			}
			refused, err := Refusals(p, k[0], k[1])
			if err != nil || len(refused) > 0 {
				t.Errorf("remote=%v %v: %v %v", remote, k, refused, err)
			}
		}
	}
}

func hasIntent(in []Intent, kind, name string) bool {
	for _, i := range in {
		if i.Kind == kind && i.Name == name {
			return true
		}
	}
	return false
}

// installTime kinds are recorded when a lane is built or the product is installed, not by a scenario event.
var installTime = map[string]bool{
	"KindUser": true, "KindShare": true, "KindIP": true, "KindVHD": true, "KindService": true, "KindProcess": true,
	"KindDir": true, "KindFiller": true, "KindShadowStor": true, "KindStartType": true, "KindSnapshot": true,
	"KindNetUse": true, "KindACL": true, "KindMove": true, "KindFirewall": true, "KindLimit": true,
	"KindSuspend": true, "KindServiceStop": true,
}

// TestEveryMakeKindIsRehearsed is the drift guard: the kinds the actors record through Make/Intent in cmd/aamsim
// are all kinds this package knows, so a new kind (a new guard rule) cannot appear without a rehearsal entry.
func TestEveryMakeKindIsRehearsed(t *testing.T) {
	re := regexp.MustCompile(`(?:\.Make|\.Intent)\(\s*ledger\.(Kind\w+)`)
	known := map[string]bool{}
	for k := range installTime {
		known[k] = true
	}
	root := filepath.Join("..", "..", "..", "cmd", "aamsim")
	used := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(used) < 8 {
		t.Fatalf("only %d kinds found in the actors' source; the scan is broken: %v", len(used), used)
	}
	var unknown []string
	for k := range used {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	if len(unknown) > 0 {
		t.Fatalf("actors record ledger kinds the dry play does not know: %v (add them to rehearse.For and to this test)", unknown)
	}
}
