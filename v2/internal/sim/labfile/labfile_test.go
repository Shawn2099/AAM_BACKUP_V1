//go:build sim

package labfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"aam/internal/nas"
)

// TestVersionsForMatchesProduct: the harness looks for `_versions` where the product writes it, for the
// nas.path the lab install sets (<share>\main): inside main in year mode, at the share root in whole mode.
func TestVersionsForMatchesProduct(t *testing.T) {
	p := plan(t)
	for mode, cfgMode := range map[string]string{"year": nas.ModeFY, "whole": nas.ModeWholeDrive} {
		want := nas.VersionsRoot(p.NASMain, cfgMode)
		if got := p.VersionsFor(mode); !strings.EqualFold(got, want) {
			t.Errorf("mode %s: harness %s, product %s", mode, got, want)
		}
	}
}

func plan(t *testing.T) Plan {
	t.Helper()
	p, err := NewPlan("L00_demo", -1, DefaultRoots)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanNames(t *testing.T) {
	p := plan(t)
	if p.Short != "L00" || p.ServiceName != "AamLab_L00" || p.TaskName != "AamLabWatchdog_L00" {
		t.Fatalf("names: %+v", p)
	}
	if p.Home != `C:\aam_sim\L00\home` || p.NASIP != "192.0.2.10" || p.ShareName != "aam_sim_L00_nas" {
		t.Fatalf("plan: %+v", p)
	}
	q, _ := NewPlan("L07_april", -1, DefaultRoots)
	if q.DashboardPort == p.DashboardPort || q.NASIP == p.NASIP || q.Prefix == p.Prefix {
		t.Fatal("two lanes share a name, port or address")
	}
	if _, err := NewPlan("demo", -1, DefaultRoots); err == nil {
		t.Fatal("lane without L<nn> accepted")
	}
	if len(p.NASUser) > 20 || len(p.NASUser2) > 20 {
		t.Fatal("local user names are limited to 20 characters")
	}
}

// The rendered file is valid TOML with every contract key, and reads back to the same settings.
func TestRenderRoundTrip(t *testing.T) {
	s := plan(t).Settings()
	s.Home = `C:\aam_sim\L00\home "quoted"`
	b := s.Render()
	var m map[string]any
	if err := toml.Unmarshal(b, &m); err != nil {
		t.Fatalf("not TOML: %v\n%s", err, b)
	}
	for _, k := range Keys {
		if _, ok := m[k]; !ok {
			t.Errorf("key %s missing", k)
		}
	}
	if len(m) != len(Keys) {
		t.Errorf("%d keys, want %d", len(m), len(Keys))
	}
	var back Settings
	if err := toml.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back != s {
		t.Fatalf("round trip:\n%+v\n%+v", back, s)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "lab.toml")
	if err := s.Write(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || got != s {
		t.Fatalf("Load: %v %+v", err, got)
	}
	// An incomplete file is refused.
	_ = os.WriteFile(p, []byte("lane = \"x\"\n"), 0o644)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("incomplete file: %v", err)
	}
}

func TestOffsetFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "off.txt")
	if _, err := ReadOffset(p); err == nil {
		t.Fatal("missing file read as an offset")
	}
	for _, d := range []time.Duration{0, 30 * 24 * time.Hour, -2 * 24 * time.Hour, 1500*time.Millisecond + 0} {
		tr := d/2 - 7*time.Hour
		if err := WriteOffsets(p, d, tr); err != nil {
			t.Fatal(err)
		}
		got, err := ReadOffset(p)
		if err != nil || got != d.Truncate(time.Second) {
			t.Fatalf("offset %v: got %v %v", d, got, err)
		}
		o, err := ReadOffsets(p)
		if err != nil || o.Program != d.Truncate(time.Second) || !o.HasTrue || o.True != tr.Truncate(time.Second) {
			t.Fatalf("offsets %v %v: got %+v %v", d, tr, o, err)
		}
	}
	// The exact bytes the lab build's reader is pinned to (internal/lab TestLAB005).
	if err := WriteOffsets(p, 2595600*time.Second, 2592000*time.Second); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "2595600 2592000\n" {
		t.Fatalf("offset file bytes %q", b)
	}
	for _, bad := range []string{"", "1.5", "abc", "99999999999999", "1 2 3", "1 x", "1 99999999999999"} {
		if _, err := ParseOffsets([]byte(bad)); err == nil {
			t.Errorf("offset %q accepted", bad)
		}
	}
	if d, err := ParseOffset([]byte(" -60\r\n")); err != nil || d != -time.Minute {
		t.Fatalf("CRLF offset: %v %v", d, err)
	}
	// The older one-number file is still read: program offset only, no true offset.
	if o, err := ParseOffsets([]byte("2592000\n")); err != nil || o.Program != 30*24*time.Hour || o.HasTrue {
		t.Fatalf("one-number file: %+v %v", o, err)
	}
}

func TestSafetyPairings(t *testing.T) {
	good := plan(t).Settings()
	if err := CheckSafety(good, Program{Wake: true, Shutdown: true}); err != nil {
		t.Fatalf("good lane refused: %v", err)
	}
	cases := []struct {
		name string
		mod  func(*Settings, *Program)
		want string
	}{
		{"nas_local_ok without stand-in", func(s *Settings, _ *Program) { s.ShutdownExe = "" }, "nas_local_ok is set but shutdown_exe is empty"},
		{"real shutdown.exe", func(s *Settings, _ *Program) { s.ShutdownExe = `C:\Windows\System32\shutdown.exe` }, "real shutdown.exe"},
		{"remote NAS with wake", func(s *Settings, p *Program) { p.NASRemote = true; s.NASLocalOK = false }, "wake and shutdown must both be off"},
		{"remote NAS without stand-in", func(s *Settings, p *Program) {
			p.NASRemote, p.Wake, p.Shutdown = true, false, false
			s.NASLocalOK, s.ShutdownExe = false, ""
		}, "stand-in must still be set"},
		{"production service", func(s *Settings, _ *Program) { s.ServiceName = "AamBackup" }, "production name"},
		{"production home", func(s *Settings, _ *Program) { s.Home = `C:\AAMBackup` }, "production folder"},
		{"home outside lab", func(s *Settings, _ *Program) { s.Home = `C:\Temp\x` }, "not inside an aam_sim"},
		{"wake to the network", func(s *Settings, _ *Program) { s.WakeAddr = "10.10.153.255:9" }, "loopback"},
		{"no wake address", func(s *Settings, _ *Program) { s.WakeAddr = "" }, "wake_addr is empty"},
		{"production port", func(s *Settings, _ *Program) { s.DashboardPort = 8443 }, "production port"},
		{"relative path", func(s *Settings, _ *Program) { s.ClockOffsetFile = "off.txt" }, "absolute"},
		{"nettime elsewhere", func(s *Settings, _ *Program) { s.NettimeURL = "https://time.example/" }, "loopback"},
	}
	for _, c := range cases {
		s, p := good, Program{Wake: true, Shutdown: true}
		c.mod(&s, &p)
		err := CheckSafety(s, p)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
	// A real NAS with wake and shutdown off and the stand-in set is accepted.
	s := good
	s.NASLocalOK = false
	if err := CheckSafety(s, Program{NASRemote: true}); err != nil {
		t.Fatalf("remote NAS, both off, stand-in set: %v", err)
	}
}
