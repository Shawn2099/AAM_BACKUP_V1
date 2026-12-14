package config

import (
	"os"
	"path/filepath"
	"testing"
)

// m4FYDoc is a valid document (see nas_m3_test.go m3Doc) plus a [fy] table holding one line.
func m4FYDoc(line string) string {
	return m3Doc("fy", "", "") + "\n[fy]\n" + line + "\n"
}

// m4Write writes doc to a temp config.toml and returns its path.
func m4Write(t *testing.T, doc string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// CFG-013: MMDD format. Each input is tried as fy.overlap_activate_on and as fy.old_year_deadline.
// Only the format is checked here (range rules are CFG-014 and CFG-015): `12-31` parses,
// everything else is a "format" problem reported by Load.
func TestCFG013_FY_MMDDFormats(t *testing.T) {
	cases := []struct {
		in string
		ok bool
	}{
		{"12-31", true},
		{"1-31", false},
		{"13-01", false},
		{"02-30", false},
		{"02-29", false},
		{"ab-cd", false},
	}
	for _, key := range []string{"overlap_activate_on", "old_year_deadline"} {
		for _, tc := range cases {
			t.Run(key+"="+tc.in, func(t *testing.T) {
				fyKey := "fy." + key
				p := m4Write(t, m4FYDoc(key+" = '"+tc.in+"'"))
				cfg, err := Load(p)
				gotFormatErr := false
				if err != nil {
					inv, ok := err.(*Invalid)
					if !ok {
						t.Fatalf("Load err = %v (%T), want *Invalid or nil", err, err)
					}
					for _, prob := range inv.Problems {
						if prob.Key == fyKey && prob.Code == "format" {
							gotFormatErr = true
						}
					}
				}
				if gotFormatErr == tc.ok {
					t.Fatalf("%s=%q: format error=%v, want %v (Load err %v)", key, tc.in, gotFormatErr, !tc.ok, err)
				}
				if tc.ok {
					if err != nil {
						t.Fatalf("%s=%q: Load err = %v, want nil", key, tc.in, err)
					}
					got := cfg.FY.OverlapActivateOn
					if key == "old_year_deadline" {
						got = cfg.FY.OldYearDeadline
					}
					if got != (MMDD{Month: 12, Day: 31}) {
						t.Errorf("%s=%q parsed as %s, want 12-31", key, tc.in, got)
					}
				}
			})
		}
	}
}

// CFG-014: fy.overlap_activate_on range edges (10-01..12-31 or 01-01..03-31).
func TestCFG014_FY_OverlapActivateOnRangeEdges(t *testing.T) {
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{"09-30", false},
		{"10-01", true},
		{"12-31", true},
		{"01-01", true},
		{"03-31", true},
		{"04-01", false},
	} {
		t.Run(tc.in, func(t *testing.T) {
			cfg := m3Load(t, m4FYDoc("overlap_activate_on = '"+tc.in+"'"))
			if cfg.FY.OverlapActivateOn.String() != tc.in {
				t.Fatalf("parsed overlap_activate_on = %s, want %s", cfg.FY.OverlapActivateOn, tc.in)
			}
			probs := m3Problems(Validate(cfg, m3Env()), "fy.overlap_activate_on", SevError)
			if got := len(probs) == 0; got != tc.ok {
				t.Errorf("overlap_activate_on=%s ok=%v, want %v (problems %+v)", tc.in, got, tc.ok, probs)
			}
		})
	}
}

// CFG-015: fy.old_year_deadline range edges (04-02..06-30).
func TestCFG015_FY_OldYearDeadlineRangeEdges(t *testing.T) {
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{"04-01", false},
		{"04-02", true},
		{"06-30", true},
		{"07-01", false},
	} {
		t.Run(tc.in, func(t *testing.T) {
			cfg := m3Load(t, m4FYDoc("old_year_deadline = '"+tc.in+"'"))
			if cfg.FY.OldYearDeadline.String() != tc.in {
				t.Fatalf("parsed old_year_deadline = %s, want %s", cfg.FY.OldYearDeadline, tc.in)
			}
			probs := m3Problems(Validate(cfg, m3Env()), "fy.old_year_deadline", SevError)
			if got := len(probs) == 0; got != tc.ok {
				t.Errorf("old_year_deadline=%s ok=%v, want %v (problems %+v)", tc.in, got, tc.ok, probs)
			}
		})
	}
}
