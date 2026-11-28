package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// m3Head is a valid fy-mode config without [nas]. %[1]s = source.mode, %[2]s = extra [cloud] keys.
const m3Head = `schema_version = 1
firm_name = "Acme"

[source]
mode = "%[1]s"
path = 'D:\Clients'

[cloud]
bucket = "acme-backups"
%[2]s

[notifications]
smtp_username = "aam@example.com"
sender = "aam@example.com"
alerts = ["alerts@example.com"]
`

// m3NASPath is a valid UNC nas.path line (raw TOML literal string).
const m3NASPath = `path = '\\nas01\backups'` + "\n"

// m3Doc renders a TOML document: head with mode and extra cloud keys, then nasBlock appended.
func m3Doc(mode, cloudExtra, nasBlock string) string {
	return fmt.Sprintf(m3Head, mode, cloudExtra) + nasBlock
}

// m3NASDoc is the fy-mode document with a [nas] table holding the valid path plus extra lines.
func m3NASDoc(extra string) string {
	return m3Doc("fy", "", "[nas]\n"+m3NASPath+extra)
}

// m3Env is a fixed host environment: this machine is AAM-BOX with IP 192.168.1.50.
func m3Env() Env {
	return Env{
		PathExists: func(string) (bool, error) { return true, nil },
		LocalNames: func() []string { return []string{"aam-box"} },
		LocalIPs:   func() []net.IP { return []net.IP{net.ParseIP("192.168.1.50")} },
	}
}

// m3Load writes doc to a temp config.toml and loads it, failing the test on any load problem.
func m3Load(t *testing.T, doc string) *Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v\n%s", err, doc)
	}
	return cfg
}

// m3Problems returns the error-severity problems whose key equals key or starts with key+".".
func m3Problems(probs []Problem, key string, sev Severity) []Problem {
	var out []Problem
	for _, p := range probs {
		if p.Severity == sev && (p.Key == key || strings.HasPrefix(p.Key, key+".")) {
			out = append(out, p)
		}
	}
	return out
}

// m3NASErrs returns error problems under the nas.* keys.
func m3NASErrs(probs []Problem) []Problem {
	return m3Problems(probs, "nas", SevError)
}

// TestCFG_M3_Fixture guards the shared fixture: the base document with no NAS is error-free,
// so every "ok" row below fails only if its own NAS value is wrong.
func TestCFG_M3_Fixture(t *testing.T) {
	cfg := m3Load(t, m3Doc("fy", "", ""))
	if cfg.NAS != nil {
		t.Fatalf("NAS = %+v, want nil", cfg.NAS)
	}
	var errs []Problem
	for _, p := range Validate(cfg, m3Env()) {
		if p.Severity == SevError {
			errs = append(errs, p)
		}
	}
	if len(errs) != 0 {
		t.Fatalf("fixture has error problems: %+v", errs)
	}
}

// CFG-010 (M3 half): each required key missing, including nas.path inside [nas].
func TestCFG010_M3_RequiredKeysIncludingNASPath(t *testing.T) {
	removals := []struct {
		key, line string
	}{
		{"schema_version", "schema_version = 1\n"},
		{"firm_name", "firm_name = \"Acme\"\n"},
		{"source.mode", "mode = \"fy\"\n"},
		{"source.path", "path = 'D:\\Clients'\n"},
		{"cloud.bucket", "bucket = \"acme-backups\"\n"},
		{"notifications.smtp_username", "smtp_username = \"aam@example.com\"\n"},
		{"notifications.sender", "sender = \"aam@example.com\"\n"},
	}
	for _, rm := range removals {
		t.Run(rm.key, func(t *testing.T) {
			doc := m3Doc("fy", "", "")
			if strings.Count(doc, rm.line) != 1 {
				t.Fatalf("fixture line %q not found exactly once", rm.line)
			}
			doc = strings.Replace(doc, rm.line, "", 1)
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(p)
			inv, ok := err.(*Invalid)
			if !ok {
				t.Fatalf("Load err = %v (%T), want *Invalid", err, err)
			}
			found := false
			for _, prob := range inv.Problems {
				if prob.Code == "required" && prob.Key == rm.key {
					found = true
				}
			}
			if !found {
				t.Errorf("no required problem for %q in %+v", rm.key, inv.Problems)
			}
		})
	}

	t.Run("nas.path", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(p, []byte(m3Doc("fy", "", "[nas]\nmax_hours = 4\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(p)
		inv, ok := err.(*Invalid)
		if !ok {
			t.Fatalf("Load err = %v (%T), want *Invalid", err, err)
		}
		if len(inv.Problems) != 1 || inv.Problems[0].Code != "required" || inv.Problems[0].Key != "nas.path" {
			t.Errorf("problems = %+v, want exactly one required nas.path", inv.Problems)
		}
	})
}

// CFG-011: an empty [nas] table is a required error for nas.path, not "NAS off".
func TestCFG011_M3_EmptyNASTableIsRequiredError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(m3Doc("fy", "", "[nas]\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(p)
	inv, ok := err.(*Invalid)
	if !ok {
		t.Fatalf("Load err = %v (%T), want *Invalid", err, err)
	}
	if len(inv.Problems) != 1 || inv.Problems[0].Code != "required" || inv.Problems[0].Key != "nas.path" {
		t.Errorf("problems = %+v, want exactly one required nas.path", inv.Problems)
	}
}

// CFG-019: nas.max_hours edges 0,1,23,24 -> err,ok,ok,err.
func TestCFG019_M3_NASMaxHoursEdges(t *testing.T) {
	for _, tc := range []struct {
		v  int
		ok bool
	}{{0, false}, {1, true}, {23, true}, {24, false}} {
		cfg := m3Load(t, m3NASDoc(fmt.Sprintf("max_hours = %d\n", tc.v)))
		got := len(m3NASErrs(Validate(cfg, m3Env()))) == 0
		if got != tc.ok {
			t.Errorf("nas.max_hours=%d ok=%v, want %v", tc.v, got, tc.ok)
		}
	}
}

// CFG-021: nas.versions_retention_days edges 6,7,3650,3651 -> err,ok,ok,err.
func TestCFG021_M3_NASVersionsRetentionEdges(t *testing.T) {
	for _, tc := range []struct {
		v  int
		ok bool
	}{{6, false}, {7, true}, {3650, true}, {3651, false}} {
		cfg := m3Load(t, m3NASDoc(fmt.Sprintf("versions_retention_days = %d\n", tc.v)))
		got := len(m3NASErrs(Validate(cfg, m3Env()))) == 0
		if got != tc.ok {
			t.Errorf("nas.versions_retention_days=%d ok=%v, want %v", tc.v, got, tc.ok)
		}
	}
}

// CFG-034: nas.path forms (fy mode).
func TestCFG034_M3_NASPathForms(t *testing.T) {
	for _, tc := range []struct {
		path string
		ok   bool
	}{
		{`\\h\s`, true},
		{`\\h\s\f`, true},
		{`\\h`, false},
		{`\\h\s\`, false},
		{`C:\x`, false},
		{`\\h\s\..\x`, false},
	} {
		doc := m3Doc("fy", "", "[nas]\npath = '"+tc.path+"'\n")
		cfg := m3Load(t, doc)
		got := len(m3NASErrs(Validate(cfg, m3Env()))) == 0
		if got != tc.ok {
			t.Errorf("nas.path=%q ok=%v, want %v", tc.path, got, tc.ok)
		}
	}
}

// CFG-035: NAS host is this machine -> error (name case diff, localhost, loopback, local IP, ::1);
// a different IP is accepted.
func TestCFG035_M3_NASHostIsThisMachine(t *testing.T) {
	for _, tc := range []struct {
		path string
		ok   bool
	}{
		{`\\Aam-Box\backups`, false},
		{`\\localhost\backups`, false},
		{`\\127.0.0.5\backups`, false},
		{`\\192.168.1.50\backups`, false},
		{`\\::1\backups`, false},
		{`\\192.168.1.60\backups`, true},
	} {
		doc := m3Doc("fy", "", "[nas]\npath = '"+tc.path+"'\n")
		cfg := m3Load(t, doc)
		got := len(m3NASErrs(Validate(cfg, m3Env()))) == 0
		if got != tc.ok {
			t.Errorf("nas.path=%q ok=%v, want %v", tc.path, got, tc.ok)
		}
	}
}

// CFG-036: whole_drive needs a folder below the share (rule 24); fy mode accepts the share root.
func TestCFG036_M3_WholeDriveNASShareRoot(t *testing.T) {
	for _, tc := range []struct {
		mode, path string
		ok         bool
	}{
		{"whole_drive", `\\h\s`, false},
		{"whole_drive", `\\h\s\f`, true},
		{"fy", `\\h\s`, true},
	} {
		doc := m3Doc(tc.mode, "", "[nas]\npath = '"+tc.path+"'\n")
		cfg := m3Load(t, doc)
		got := len(m3NASErrs(Validate(cfg, m3Env()))) == 0
		if got != tc.ok {
			t.Errorf("mode=%s nas.path=%q ok=%v, want %v", tc.mode, tc.path, got, tc.ok)
		}
	}
}

// CFG-037: nas.username forms.
func TestCFG037_M3_NASUsernameForms(t *testing.T) {
	for _, tc := range []struct {
		user string
		ok   bool
	}{
		{"", true},
		{"u", true},
		{`D\u`, true},
		{`H\u`, true},
		{`a\b\c`, false},
		{"u@x", false},
	} {
		cfg := m3Load(t, m3NASDoc("username = '"+tc.user+"'\n"))
		got := len(m3NASErrs(Validate(cfg, m3Env()))) == 0
		if got != tc.ok {
			t.Errorf("nas.username=%q ok=%v, want %v", tc.user, got, tc.ok)
		}
	}
}

// CFG-038: WoL MAC rules, only when nas.wol.enabled.
func TestCFG038_M3_WoLMAC(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		mac     string
		ok      bool
	}{
		{"colon ok", true, "00:11:22:33:44:55", true},
		{"dash ok", true, "00-11-22-33-44-55", true},
		{"mixed separators", true, "00:11-22:33:44:55", false},
		{"all zero", true, "00:00:00:00:00:00", false},
		{"all FF", true, "FF:FF:FF:FF:FF:FF", false},
		{"empty when enabled", true, "", false},
		{"empty when disabled", false, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extra := fmt.Sprintf("[nas.wol]\nenabled = %t\nmac = '%s'\nbroadcast = '192.168.1.255'\n", tc.enabled, tc.mac)
			cfg := m3Load(t, m3NASDoc(extra))
			probs := m3NASErrs(Validate(cfg, m3Env()))
			if got := len(probs) == 0; got != tc.ok {
				t.Errorf("enabled=%t mac=%q ok=%v, want %v (problems %+v)", tc.enabled, tc.mac, got, tc.ok, probs)
			}
		})
	}
}

// CFG-039: WoL broadcast must be IPv4 when WoL is enabled.
func TestCFG039_M3_WoLBroadcast(t *testing.T) {
	for _, tc := range []struct {
		name, bcast string
		ok          bool
	}{
		{"ipv4 ok", "192.168.1.255", true},
		{"ipv6 err", "::1", false},
		{"garbage err", "x", false},
		{"empty err", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extra := fmt.Sprintf("[nas.wol]\nenabled = true\nmac = '00:11:22:33:44:55'\nbroadcast = '%s'\n", tc.bcast)
			cfg := m3Load(t, m3NASDoc(extra))
			probs := m3NASErrs(Validate(cfg, m3Env()))
			if got := len(probs) == 0; got != tc.ok {
				t.Errorf("broadcast=%q ok=%v, want %v (problems %+v)", tc.bcast, got, tc.ok, probs)
			}
		})
	}
}

// CFG-046: warning wol_shutdown when shutdown_after_backup is true and WoL is off; none otherwise.
func TestCFG046_M3_WoLShutdownWarning(t *testing.T) {
	for _, tc := range []struct {
		name  string
		extra string
		warn  bool
	}{
		{
			name:  "shutdown true, wol false",
			extra: "shutdown_after_backup = true\n",
			warn:  true,
		},
		{
			name:  "shutdown true, wol true",
			extra: "shutdown_after_backup = true\n[nas.wol]\nenabled = true\nmac = '00:11:22:33:44:55'\nbroadcast = '192.168.1.255'\n",
			warn:  false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := m3Load(t, m3NASDoc(tc.extra))
			probs := Validate(cfg, m3Env())
			if n := len(m3NASErrs(probs)); n != 0 {
				t.Fatalf("unexpected nas error problems: %+v", m3NASErrs(probs))
			}
			var warns []Problem
			for _, p := range probs {
				if p.Severity == SevWarning && p.Code == "wol_shutdown" {
					warns = append(warns, p)
				}
			}
			if len(warns) > 1 || (len(warns) == 1) != tc.warn {
				t.Errorf("wol_shutdown warnings = %+v, want present=%v", warns, tc.warn)
			}
			for _, w := range warns {
				if w.Key != "nas.shutdown_after_backup" {
					t.Errorf("warning key = %q, want nas.shutdown_after_backup", w.Key)
				}
			}
		})
	}
}

// CFG-214: cloud.seed_bwlimit uses the same checker as bwlimit (CFG-041); default is accepted;
// it is only read in the first-upload state (runtime, not checked here).
func TestCFG214_M3_SeedBWLimit(t *testing.T) {
	t.Run("default accepted", func(t *testing.T) {
		cfg := m3Load(t, m3Doc("fy", "", ""))
		if cfg.Cloud.SeedBWLimit != "08:00,2M 20:00,off" {
			t.Fatalf("default seed_bwlimit = %q", cfg.Cloud.SeedBWLimit)
		}
		if probs := m3Problems(Validate(cfg, m3Env()), "cloud.seed_bwlimit", SevError); len(probs) != 0 {
			t.Errorf("default rejected: %+v", probs)
		}
	})
	for _, tc := range []struct {
		val string
		ok  bool
	}{
		{"", true},
		{"off", true},
		{"08:00,2M 20:00,off", true},
		{"08:00,2X", false},
		{"8:00,2M", false},
	} {
		t.Run(fmt.Sprintf("%q", tc.val), func(t *testing.T) {
			cfg := m3Load(t, m3Doc("fy", "seed_bwlimit = '"+tc.val+"'", ""))
			probs := m3Problems(Validate(cfg, m3Env()), "cloud.seed_bwlimit", SevError)
			if got := len(probs) == 0; got != tc.ok {
				t.Errorf("seed_bwlimit=%q ok=%v, want %v (problems %+v)", tc.val, got, tc.ok, probs)
			}
		})
	}
}
