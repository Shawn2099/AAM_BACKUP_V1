//go:build sim

package labfile

import (
	"strings"
	"testing"

	"aam/internal/nas"
)

// TestUseRemoteNAS: a remote lane's NAS paths are all inside its own folder on the real share: nas.path is
// <folder>\main, `_versions` is where the product writes it (nas.VersionsRoot) in both modes and stays in
// the folder, and the purge removes that folder, never the share.
func TestUseRemoteNAS(t *testing.T) {
	p := plan(t)
	const dir = `\\HOST\aam_nas\aam_sim_L00d`
	if err := p.UseRemoteNAS(dir+`\`, `HOST\aambackup`); err != nil {
		t.Fatal(err)
	}
	if !p.NASRemote || p.NASShareRoot != `\\HOST\aam_nas` || p.NASDir != dir || p.NASMainUNC() != dir+`\main` || p.NASUser != `HOST\aambackup` {
		t.Fatalf("plan %+v", p)
	}
	for mode, cfgMode := range map[string]string{"year": nas.ModeFY, "whole": nas.ModeWholeDrive} {
		got, want := p.VersionsFor(mode), nas.VersionsRoot(p.NASMainUNC(), cfgMode)
		if !strings.EqualFold(got, want) {
			t.Errorf("mode %s: harness %s, product %s", mode, got, want)
		}
		if !strings.HasPrefix(strings.ToLower(want), strings.ToLower(dir+`\`)) {
			t.Errorf("mode %s: product _versions %s is outside the lane folder", mode, want)
		}
	}
	roots := p.PurgeRoots()
	if roots[2] != dir {
		t.Fatalf("purge roots %v", roots)
	}
	for _, r := range roots {
		if strings.EqualFold(r, p.NASShareRoot) {
			t.Fatalf("purge would remove the share root: %v", roots)
		}
	}
	// The stand-in plan keeps its old paths.
	s := plan(t)
	if s.NASMainUNC() != `\\192.0.2.10\aam_sim_L00_nas\main` || s.PurgeRoots()[2] != `F:\aam_sim\L00` {
		t.Fatalf("stand-in plan changed: %s %v", s.NASMainUNC(), s.PurgeRoots())
	}
	for _, bad := range []string{`\\HOST\aam_nas`, `\\HOST\aam_nas\FY26-27`, `\\HOST\aam_nas\_versions`, `F:\aam_sim_x`} {
		q := plan(t)
		if err := q.UseRemoteNAS(bad, "u"); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	q := plan(t)
	if err := q.UseRemoteNAS(dir, " "); err == nil {
		t.Error("empty user accepted")
	}
}
