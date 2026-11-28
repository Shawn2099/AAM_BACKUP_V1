package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func guardProblems(c *Config) []Problem {
	var out []Problem
	for _, p := range Validate(c, Env{}) {
		if p.Severity == SevError && strings.HasPrefix(p.Key, "guards.") {
			out = append(out, p)
		}
	}
	return out
}

// CFG-022: guards.max_delete_files edges.
func TestCFG022_MaxDeleteFilesEdges(t *testing.T) {
	for _, tc := range []struct {
		v  int64
		ok bool
	}{{-1, false}, {0, true}, {100000000, true}, {100000001, false}} {
		c := validTestConfig()
		c.Guards.MaxDeleteFiles = tc.v
		if got := len(guardProblems(c)) == 0; got != tc.ok {
			t.Errorf("max_delete_files=%d ok=%v, want %v", tc.v, got, tc.ok)
		}
	}
}

// CFG-023: guards.min_delete_floor_files edges.
func TestCFG023_MinDeleteFloorEdges(t *testing.T) {
	for _, tc := range []struct {
		v  int64
		ok bool
	}{{-1, false}, {0, true}, {100000, true}, {100001, false}} {
		c := validTestConfig()
		c.Guards.MinDeleteFloorFiles = tc.v
		if got := len(guardProblems(c)) == 0; got != tc.ok {
			t.Errorf("min_delete_floor_files=%d ok=%v, want %v", tc.v, got, tc.ok)
		}
	}
}

// CFG-024: max_delete_percent edges and decimals, through the TOML loader.
func TestCFG024_MaxDeletePercentEdgesAndDecimals(t *testing.T) {
	const base = `schema_version = 1
firm_name = "F"

[source]
mode = "whole_drive"
path = 'E:\Data'

[guards]
max_delete_percent = `
	const tail = `

[cloud]
bucket = "aam-v2-test-bucket"

[notifications]
smtp_username = "bot@example.in"
sender = "bot@example.in"
alerts = ["admin@example.in"]
`
	for _, tc := range []struct {
		in   string
		ok   bool
		want int64
	}{
		{"-0.01", false, 0}, {"0", true, 0}, {"100", true, 10000}, {"100.01", false, 0},
		{"10", true, 1000}, {"12.5", true, 1250}, {"12.25", true, 1225},
		{"12.255", false, 0}, {"0.3", true, 30},
	} {
		p := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(p, []byte(base+tc.in+tail), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(p)
		if tc.ok != (err == nil) {
			t.Errorf("percent %s: err=%v, want ok=%v", tc.in, err, tc.ok)
			continue
		}
		if tc.ok && int64(cfg.Guards.MaxDeletePercent) != tc.want {
			t.Errorf("percent %s = %d hundredths, want %s", tc.in, cfg.Guards.MaxDeletePercent, strconv.FormatInt(tc.want, 10))
		}
	}
}
