package rclone

import (
	"fmt"
	"testing"
)

// P159: names ending in a dot or a space do not count toward the rerun cap; locked or unreadable files do.
func TestDecideRerunCapIgnoresUnsupportedNames(t *testing.T) {
	mk := func(odd, locked int) RerunInput {
		in := goodInput()
		in.Class.Candidates = nil
		in.Probes = nil
		for i := 0; i < odd; i++ {
			in.Class.Candidates = append(in.Class.Candidates, SkipCandidate{Path: fmt.Sprintf("odd%d.", i), Kind: SkipFile, Unsupported: true})
		}
		for i := 0; i < locked; i++ {
			p := fmt.Sprintf("lock%d.txt", i)
			in.Class.Candidates = append(in.Class.Candidates, SkipCandidate{Path: p, Kind: SkipFile})
			in.Probes = append(in.Probes, ProbeResult{Path: p, Readable: false})
		}
		return in
	}
	cases := []struct {
		odd, locked int
		allowed     bool
	}{
		{500, 0, true},
		{500, 200, true},
		{500, 201, false},
		{0, 201, false},
	}
	for _, c := range cases {
		d := DecideRerun(mk(c.odd, c.locked))
		if d.Allowed != c.allowed || (!c.allowed && d.Reason != ReasonOverCap) {
			t.Errorf("odd %d locked %d: allowed %v reason %q, want allowed %v", c.odd, c.locked, d.Allowed, d.Reason, c.allowed)
		}
		if c.allowed && len(d.Exclude) != c.odd+c.locked {
			t.Errorf("odd %d locked %d: excluded %d, want all", c.odd, c.locked, len(d.Exclude))
		}
	}
}
