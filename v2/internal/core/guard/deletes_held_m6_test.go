package guard

// M6-C09 guard tests: the audit one-way rule (13 s6.1 step d). Since P43 deletions are never held; they
// are skipped only when rclone saw a read error, so the rule keys on the newest transferred row ending
// SUCCESS. GRD-241: a missing row or a row that did not end SUCCESS forces --one-way. GRD-242: two-way
// only after a SUCCESS row.

import "testing"

// TestGRD241_NotSuccessForcesOneWay: no transferred backup row, or one that did not end SUCCESS
// (SKIPPED_FILES, PARTIAL, FAILED...), always passes --one-way.
func TestGRD241_NotSuccessForcesOneWay(t *testing.T) {
	cases := []struct {
		name string
		b    *AuditBasis
	}{
		{"no transferred backup row", nil},
		{"newest row did not end SUCCESS", &AuditBasis{Success: false}},
	}
	for _, tc := range cases {
		t.Run("GRD-241 "+tc.name, func(t *testing.T) {
			if got := AuditOneWay(tc.b); !got {
				t.Fatalf("AuditOneWay = false, want true (one-way)")
			}
		})
	}
}

// TestGRD242_TwoWayOnlyAfterSuccess: a SUCCESS row applied every deletion, so the audit is two-way.
func TestGRD242_TwoWayOnlyAfterSuccess(t *testing.T) {
	if got := AuditOneWay(&AuditBasis{Success: true}); got {
		t.Fatalf("AuditOneWay = true, want false (two-way)")
	}
}
