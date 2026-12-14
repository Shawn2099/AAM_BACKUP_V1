//go:build integration

package clockcheck_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/clockcheck"
)

// TestINT_CLK_001_RealGoogleDate runs the real check against https://storage.googleapis.com (SPK-19).
// Needs network access; run on the trial box with: go test -tags integration ./internal/clockcheck/
func TestINT_CLK_001_RealGoogleDate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := clockcheck.New()
	res := c.Check(ctx, time.Now(), time.Time{}, clockcheck.ForFY)
	if res.Kind != "OK" {
		t.Fatalf("Kind = %q (source %q, skew %d s, reason %q), want OK", res.Kind, res.Source, res.SkewS, res.Reason)
	}
	if res.Source != "google" {
		t.Fatalf("Source = %q, want google", res.Source)
	}
	if res.SkewS <= -5 || res.SkewS >= 5 {
		t.Fatalf("SkewS = %d s, want |skew| < 5 s", res.SkewS)
	}
}
