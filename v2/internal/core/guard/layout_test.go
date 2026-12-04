package guard

import "testing"

// #19 (P260): a destination that holds one source layout blocks backups in the other.
func TestLayoutGuardTable(t *testing.T) {
	cases := []struct {
		stored, mode string
		pass         bool
	}{
		{"", "fy", true},          // not known yet (an install upgraded from 2.0.3): never blocks
		{"", "whole_drive", true}, // idem
		{"fy", "fy", true},        // unchanged
		{"whole_drive", "whole_drive", true},
		{"fy", "whole_drive", false}, // year folders -> whole folder
		{"whole_drive", "fy", false}, // whole folder -> year folders
	}
	for _, c := range cases {
		v, ok := LayoutGuard(c.stored, c.mode)
		if ok != c.pass {
			t.Errorf("LayoutGuard(%q, %q) = %v, want %v", c.stored, c.mode, ok, c.pass)
		}
		if !ok && (v.Verdict != "BLOCK" || v.Code != CodeLayoutChanged) {
			t.Errorf("LayoutGuard(%q, %q) verdict %+v, want BLOCK %s", c.stored, c.mode, v, CodeLayoutChanged)
		}
	}
}

// Decide applies the layout rule after the target guard: an earlier adopted destination in the other layout is
// BLOCKED (reason target, AAM-DST-15) before anything is measured; a destination adopted by this run is not
// checked (the adopt stores the current layout); a target block comes first.
func TestLayoutInDecide(t *testing.T) {
	adopted := &TargetFacts{MarkerPresent: true, MarkerID: "m1", AdoptedID: "m1"}
	fresh := &TargetFacts{MarkerPresent: true, MarkerID: "m2"} // nothing adopted yet: T8 adopt read
	foreign := &TargetFacts{MarkerPresent: true, MarkerID: "m2", AdoptedID: "m1"}
	cases := []struct {
		name    string
		m       Measurement
		stored  string
		outcome string
		code    string
		need    string
	}{
		{"switched, adopted earlier", Measurement{Target: adopted}, "fy", "block", CodeLayoutChanged, ""},
		{"unchanged", Measurement{Target: adopted}, "whole_drive", "", "", "size"},
		{"not known yet", Measurement{Target: adopted}, "", "", "", "size"},
		{"adopted by this run", Measurement{Target: fresh, AdoptDone: true}, "fy", "", "", "size"},
		{"adopt still to do", Measurement{Target: fresh}, "fy", "", "", "adopt"},
		{"target block first", Measurement{Target: foreign}, "fy", "block", "AAM-DST-08", ""},
	}
	for _, c := range cases {
		res := Decide(c.m, Inputs{Target: "nas", Mode: "whole_drive", StoredLayout: c.stored})
		if res.Outcome != c.outcome || res.Code != c.code || res.Need != c.need {
			t.Errorf("%s: outcome %q code %q need %q, want %q %q %q", c.name, res.Outcome, res.Code, res.Need, c.outcome, c.code, c.need)
		}
		if c.code == CodeLayoutChanged && res.Reason != "target" {
			t.Errorf("%s: reason %q, want target", c.name, res.Reason)
		}
	}
}
