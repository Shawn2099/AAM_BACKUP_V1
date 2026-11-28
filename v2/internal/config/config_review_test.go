package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/config"
)

// Review C3: max_delete_percent must be range-checked before x*100 (int64 wraps modulo 2^64).
func TestReview_C3_MaxDeletePercentOverflowRejected(t *testing.T) {
	cases := []struct {
		name, val string
		ok        bool
	}{
		{"wraps to 50 percent", "4611686018427387954", false},
		{"wraps to 0", "184467440737095516", false},
		{"101", "101", false},
		{"negative", "-1", false},
		{"huge float", "1e30", false},
		{"100", "100", true},
		{"0", "0", true},
		{"12.5", "12.5", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			toml := strings.Replace(minWholeDriveTOML, "[cloud]", "[guards]\nmax_delete_percent = "+c.val+"\n\n[cloud]", 1)
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(toml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(p)
			if c.ok {
				if err != nil {
					t.Fatalf("Load(%s) = %v, want ok", c.val, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Load(%s) accepted, percent=%d hundredths", c.val, cfg.Guards.MaxDeletePercent)
			}
		})
	}
}
