package fy_test

import (
	"errors"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
)

// TestFY001_009_MathAndParse verifies FY Of, Name, Prev, Next, Parse, Start, End, Contains.
func TestFY001_009_MathAndParse(t *testing.T) {
	ist := buildinfo.IST()

	// March 31 23:59:59 IST -> FY25-26; April 1 00:00:00 IST -> FY26-27
	mar31 := time.Date(2026, time.March, 31, 23, 59, 59, 0, ist)
	apr1 := time.Date(2026, time.April, 1, 0, 0, 0, 0, ist)
	if got := fy.Of(mar31); got.Name() != "FY25-26" {
		t.Errorf("Of(Mar 31) = %s, want FY25-26", got.Name())
	}
	f26 := fy.Of(apr1)
	if f26.Name() != "FY26-27" || f26.Prev().Name() != "FY25-26" || f26.Next().Name() != "FY27-28" {
		t.Errorf("FY26-27 prev/next = %s / %s", f26.Prev().Name(), f26.Next().Name())
	}

	// UTC crossing IST midnight on March 31 18:30Z == April 1 00:00 IST
	utcCross := time.Date(2026, time.March, 31, 18, 30, 0, 0, time.UTC)
	if got := fy.Of(utcCross); got.Name() != "FY26-27" {
		t.Errorf("Of(UTC crossing IST Apr 1) = %s, want FY26-27", got.Name())
	}

	if !f26.Contains(apr1) || f26.Contains(mar31) || f26.Contains(f26.End()) {
		t.Errorf("Contains boundary check failed for %s", f26.Name())
	}

	parsed, err := fy.Parse("FY26-27")
	if err != nil || parsed != f26 {
		t.Errorf("Parse(FY26-27) = (%v, %v)", parsed, err)
	}
	for _, bad := range []string{"", "FY26", "FY26-28", "fy26-27", "FY99-01"} {
		if _, err := fy.Parse(bad); !errors.Is(err, fy.ErrBadName) {
			t.Errorf("Parse(%q) err=%v, want ErrBadName", bad, err)
		}
	}
	if p99, err := fy.Parse("FY99-00"); err != nil || p99.Name() != "FY99-00" {
		t.Errorf("Parse(FY99-00) = (%v, %v)", p99, err)
	}
}
