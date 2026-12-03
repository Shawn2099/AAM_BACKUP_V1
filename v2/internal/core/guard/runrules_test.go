package guard

import "testing"

func TestSourceSerial(t *testing.T) {
	cases := []struct {
		rec  string
		have bool
		cur  string
		want string
	}{
		{"", false, "1234-ABCD", SerialFirst},
		{"", true, "1234-ABCD", SerialFirst},
		{"1234-ABCD", true, "1234-ABCD", SerialSame},
		{"1234-ABCD", true, "9999-0000", SerialChanged},
		{"1234-ABCD", true, "", SerialUnknown},
		{"", false, "", SerialUnknown},
	}
	for _, c := range cases {
		if got := SourceSerial(c.rec, c.have, c.cur); got != c.want {
			t.Errorf("SourceSerial(%q,%v,%q) = %s, want %s", c.rec, c.have, c.cur, got, c.want)
		}
	}
}

func TestPurgeAllowed(t *testing.T) {
	cases := []struct {
		kind   string
		ok     bool
		reason string
	}{
		{"OK", true, ""},
		{"UNVERIFIED", false, "clock_UNVERIFIED"},
		{"SKEWED", false, "clock_SKEWED"},
		{"", false, "clock_not_checked"},
	}
	for _, c := range cases {
		ok, r := PurgeAllowed(c.kind)
		if ok != c.ok || r != c.reason {
			t.Errorf("PurgeAllowed(%q) = %v %q", c.kind, ok, r)
		}
	}
}
