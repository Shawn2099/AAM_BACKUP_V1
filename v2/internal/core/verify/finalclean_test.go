package verify

import "testing"

// TestFinalCompareClean: the final backup's full-comparison fact is read from the stored detail.full_check.
// Only a check that ran to the end with nothing left counts. A nothing_to_do pass carries no full check, so it
// is not clean (an empty old year is held, P185); a cut-off check is not clean (P186).
func TestFinalCompareClean(t *testing.T) {
	cases := []struct {
		name, detail string
		want         bool
	}{
		{"verified", `{"full_check":{"ran":true,"result":"verified"}}`, true},
		{"repaired then clean", `{"full_check":{"ran":true,"result":"repaired","repaired_paths":2}}`, true},
		{"nothing to compare", `{"full_check":{"ran":true,"result":"nothing_to_compare"}}`, true},
		{"nothing_to_do pass", `{"nothing_to_do":true}`, false},
		{"differences", `{"full_check":{"ran":true,"result":"differences","check_fails":true}}`, false},
		{"incomplete (budget)", `{"full_check":{"ran":true,"result":"incomplete"}}`, false},
		{"could not check", `{"full_check":{"ran":true,"result":"could_not_check"}}`, false},
		{"did not run", `{"full_check":{"ran":false,"why":"backup_not_good"}}`, false},
		{"ran false but verified result", `{"full_check":{"ran":false,"result":"verified"}}`, false},
		{"quick check only", `{"verify":{"Pass":true}}`, false},
		{"empty detail", ``, false},
		{"bad json", `{"full_check":`, false},
	}
	for _, c := range cases {
		if got := FinalCompareClean(c.detail); got != c.want {
			t.Errorf("%s: FinalCompareClean = %v, want %v", c.name, got, c.want)
		}
	}
}
