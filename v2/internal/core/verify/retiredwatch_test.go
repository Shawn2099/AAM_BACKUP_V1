package verify

// Tests for DecideRetiredWatch (13 s3.1, s6.6 step 3, VER-080).
//
// This file is in package verify (not verify_test), same as audit_test.go, so it can reach the
// COMPILE-ONLY STUB block at the bottom. The code writer deletes exactly that block when
// core/verify/retiredwatch.go lands. Every test here must stay frozen.
//
// Not in this file: VER-100..105 (weekly audit component tests with fakerclone, the one-way choice
// of 13 s6.4 step d). Spec 13 s2 places VER-100..VER-199 in internal/core/audit/audit_test.go, and
// the one-way rule is part of the io driver, not a pure function of this package. See the report.

import (
	"testing"
	"time"
)

// retiredAt is the fy_retired_at value of the FY under watch (13 s6.6 step 1).
var retiredAt = time.Date(2026, 7, 1, 2, 0, 0, 0, time.UTC)

// TestVER080_RetiredWatch: DecideRetiredWatch(n, retiredAt) = n.Known && n.T > retiredAt (strict).
// A newest time after retiredAt is a change; equal is not (the watch is strict, 13 s14); an unknown
// time never raises, whatever its value (13 s6.6 step 2: error or missing folder = Known=false).
func TestVER080_RetiredWatch(t *testing.T) {
	t.Run("newest after retired_at changed", func(t *testing.T) {
		n := TimeInfo{T: retiredAt.Add(time.Second), Known: true}
		if !DecideRetiredWatch(n, retiredAt) {
			t.Fatalf("want changed=true for %v after %v", n.T, retiredAt)
		}
	})

	t.Run("newest equal to retired_at not changed (strict)", func(t *testing.T) {
		n := TimeInfo{T: retiredAt, Known: true}
		if DecideRetiredWatch(n, retiredAt) {
			t.Fatalf("want changed=false for T == retiredAt")
		}
	})

	t.Run("newest before retired_at not changed", func(t *testing.T) {
		n := TimeInfo{T: retiredAt.Add(-time.Second), Known: true}
		if DecideRetiredWatch(n, retiredAt) {
			t.Fatalf("want changed=false for T before retiredAt")
		}
	})

	t.Run("unknown time not changed even when later", func(t *testing.T) {
		n := TimeInfo{T: retiredAt.Add(365 * 24 * time.Hour), Known: false}
		if DecideRetiredWatch(n, retiredAt) {
			t.Fatalf("want changed=false when Known is false")
		}
	})

	t.Run("zero TimeInfo not changed", func(t *testing.T) {
		if DecideRetiredWatch(TimeInfo{}, retiredAt) {
			t.Fatalf("want changed=false for the zero TimeInfo")
		}
	})
}
