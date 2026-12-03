package faults

import "testing"

// Every catalogue code has a mail policy with a document reason, and no policy names a code that is not in the
// catalogue (C1).
func TestMailPolicyCoversCatalogue(t *testing.T) {
	for _, f := range All() {
		p, ok := mailPolicy[f.Code]
		if !ok {
			t.Errorf("%s has no mail policy", f.Code)
			continue
		}
		if p.Reason == "" {
			t.Errorf("%s mail policy has no reason", f.Code)
		}
	}
	for code := range mailPolicy {
		if _, ok := byCode[code]; !ok {
			t.Errorf("mail policy for %s, which is not in the catalogue", code)
		}
	}
}

// C1: warnings are dashboard-only, except the warnings a decision mails explicitly. Critical faults are always
// mailed.
func TestMailPolicyC1(t *testing.T) {
	explicitWarnings := map[string]bool{
		CodeRUN01: true, // P190: after 3 nights in a row
		CodeRUN03: true, // P201: after 3 nights in a row
		CodeDST14: true, // P183: one switch-off mail
		CodeSVC02: true, // P155: kill mail
		CodeSVC04: true, // P155: kill mail
	}
	for _, f := range All() {
		got := Mailed(f.Code)
		switch {
		case f.Critical && !got:
			t.Errorf("%s is critical but not mailed", f.Code)
		case f.Kind == KindWarning && got != explicitWarnings[f.Code]:
			t.Errorf("%s (WARNING) mailed = %v, want %v", f.Code, got, explicitWarnings[f.Code])
		case f.Kind == KindNone && got:
			t.Errorf("%s (NONE) must not be mailed", f.Code)
		}
	}
	for _, c := range []string{CodeRUN02, CodeRUN06, CodeRUN07, CodeAUD02, CodeNAS06, CodeFY03, CodeCLK02, CodeSYS10} {
		if Mailed(c) {
			t.Errorf("%s must be dashboard-only (C1)", c)
		}
	}
	for _, c := range []string{CodeCLK03, CodeFY04, CodeFY05, CodeFY06, CodeNAM01, CodeRUN01, CodeRUN03, CodeSYS03, CodeDST14} {
		if !Mailed(c) {
			t.Errorf("%s must be mailed", c)
		}
	}
	if !Mailed("AAM-XYZ-99") {
		t.Error("an unknown code takes AAM-SYS-13's policy (mailed)")
	}
}
