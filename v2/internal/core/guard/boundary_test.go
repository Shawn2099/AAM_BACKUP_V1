package guard

import (
	"math"
	"testing"
)

func TestAllowanceBoundaries(t *testing.T) {
	l := Limits{MaxFiles: 1000, PercentHundredths: 1000, FloorFiles: 5} // 10%
	for _, tc := range []struct {
		dest, already, want int64
	}{
		{0, 0, 5},
		{-100, 0, 5},
		{1000, -50, 100}, // a negative "already" must not raise the allowance
		{1000, 40, 64},   // 10% of 1040, less the 40 already used
		{math.MaxInt64 / 10000, 0, 1000},
	} {
		if got := Allowance(tc.dest, tc.already, l); got != tc.want {
			t.Errorf("Allowance(%d,%d) = %d, want %d", tc.dest, tc.already, got, tc.want)
		}
	}
	// At the overflow limit the percentage is still computed exactly; one past it saturates.
	big := Limits{MaxFiles: math.MaxInt64, PercentHundredths: 1}
	edge := int64(math.MaxInt64 / 10000)
	if got := Allowance(edge, 0, big); got != edge/10000 {
		t.Errorf("at the overflow limit: %d, want %d", got, edge/10000)
	}
	if got := Allowance(edge+1, 0, big); got != math.MaxInt64 {
		t.Errorf("past the overflow limit: %d, want saturation", got)
	}
}

func TestG3DecisionIDMetricOnlyWithDecision(t *testing.T) {
	r := G3(G3Input{Target: "cloud", Raw: 1, DestFiles: 100, Limits: Limits{MaxFiles: 10, PercentHundredths: 1000, FloorFiles: 5}}, "")
	if _, ok := r.Verdict.Metrics["decision_id"]; ok {
		t.Errorf("decision_id reported without a decision: %v", r.Verdict.Metrics)
	}
}
