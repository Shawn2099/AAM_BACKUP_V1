//go:build sim && windows

package actors

import (
	"errors"
	"testing"
)

// vss_disabled never runs where the real install's service exists (VSS is machine-wide), nor when that cannot be
// told; only a machine without it may turn VSS off.
func TestRefuseVSSWithRealInstall(t *testing.T) {
	cases := []struct {
		name   string
		state  string
		err    error
		refuse bool
	}{
		{"no real install", "", nil, false},
		{"real install running", "running", nil, true},
		{"real install stopped", "stopped", nil, true},
		{"cannot query", "", errors.New("access denied"), true},
	}
	for _, c := range cases {
		got := RefuseVSSWithRealInstall(func(name string) (string, uint32, error) {
			if name != RealInstallService {
				t.Fatalf("queried %q", name)
			}
			return c.state, 0, c.err
		})
		if (got != nil) != c.refuse {
			t.Errorf("%s: %v, want refuse %v", c.name, got, c.refuse)
		}
	}
}
