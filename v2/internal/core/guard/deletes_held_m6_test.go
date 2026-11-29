package guard

// M6-C09 guard tests: the audit one-way rule that depends on deletes_held (13 s6.1 step d, R3 D;
// 03 s18.11; ER-12). Covered here: GRD-241 (held deletes and a missing row force --one-way) and
// GRD-242 (two-way only when the newest transferred backup is a healthy SYNC run that applied its deletes).
//
// Package guard (internal test), because the compile-only stub block at the bottom declares AuditOneWay and
// AuditBasis in this package. Same convention as internal/store/retention_m6_test.go.
//
// ID NOTE (decision log): spec 09 s13.6 also lists GRD-241/242 for source.NewestMtime (dir mtime, desktop.ini
// touch). Those rows are not covered here. This file follows the M6.md row for M6-C09.

import "testing"

func m6c09Bool(v bool) *bool { return &v }

// TestGRD241_HeldDeletesForceOneWay: held deletes, or no transferred backup row at all, always pass --one-way.
func TestGRD241_HeldDeletesForceOneWay(t *testing.T) {
	cases := []struct {
		name string
		b    *AuditBasis
	}{
		{"no transferred backup row", nil},
		{"good SYNC row with deletes_held true", &AuditBasis{Good: true, Mode: "SYNC", DeletesHeld: m6c09Bool(true)}},
		{"good COPY_ONLY row with deletes_held true", &AuditBasis{Good: true, Mode: "COPY_ONLY", DeletesHeld: m6c09Bool(true)}},
	}
	for _, tc := range cases {
		t.Run("GRD-241 "+tc.name, func(t *testing.T) {
			if got := AuditOneWay(tc.b); !got {
				t.Fatalf("AuditOneWay = false, want true (one-way)")
			}
		})
	}
}

// TestGRD242_TwoWayOnlyWhenHealthy: two-way only for a good SYNC row with deletes_held present and false.
// Every unhealthy or unknown state stays one-way.
func TestGRD242_TwoWayOnlyWhenHealthy(t *testing.T) {
	t.Run("GRD-242 good SYNC row with deletes_held false is two-way", func(t *testing.T) {
		b := &AuditBasis{Good: true, Mode: "SYNC", DeletesHeld: m6c09Bool(false)}
		if got := AuditOneWay(b); got {
			t.Fatalf("AuditOneWay = true, want false (two-way)")
		}
	})

	unknown := []struct {
		name string
		b    *AuditBasis
	}{
		{"FAILED newest row (not good) with deletes_held false", &AuditBasis{Good: false, Mode: "SYNC", DeletesHeld: m6c09Bool(false)}},
		{"good COPY_ONLY row with deletes_held false", &AuditBasis{Good: true, Mode: "COPY_ONLY", DeletesHeld: m6c09Bool(false)}},
		{"good SYNC row with deletes_held field missing", &AuditBasis{Good: true, Mode: "SYNC", DeletesHeld: nil}},
	}
	for _, tc := range unknown {
		t.Run("GRD-242 "+tc.name+" is one-way", func(t *testing.T) {
			if got := AuditOneWay(tc.b); !got {
				t.Fatalf("AuditOneWay = false, want true (one-way)")
			}
		})
	}
}

