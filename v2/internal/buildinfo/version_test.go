package buildinfo

import "testing"

func TestParseBannerAndAtLeast(t *testing.T) {
	for _, tc := range []struct {
		out string
		ver string
		ok  bool
		n21 bool
	}{
		{"aam 2.1.0 (commit abc, built x) (expected rclone v1.76.0)\n", "2.1.0", true, true},
		{"aam 2.1.3-dirty (commit a, built b)", "2.1.3-dirty", true, true},
		{"aam 2.0.3 (commit a, built b)\r\n", "2.0.3", true, false},
		{"aam 3.0.0", "3.0.0", true, true},
		{"aam 0.0.0-dev (commit unknown)", "0.0.0-dev", true, false},
		{"", "", false, false},
		{"something else 2.1.0", "", false, false},
		{"aam 2", "2", true, false},
		{"aam x.y.z", "x.y.z", true, false},
	} {
		v, ok := ParseBanner(tc.out)
		if v != tc.ver || ok != tc.ok {
			t.Errorf("ParseBanner(%q) = %q,%v want %q,%v", tc.out, v, ok, tc.ver, tc.ok)
		}
		if ok && AtLeast(v, 2, 1) != tc.n21 {
			t.Errorf("AtLeast(%q,2,1) = %v want %v", v, !tc.n21, tc.n21)
		}
	}
}
