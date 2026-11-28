package guard

import "time"

const (
	// DecisionTTL is the validity lifetime of an allow_deletes decision (09 s8).
	DecisionTTL = 48 * time.Hour
	// DecisionToleranceFloor is the minimum extra files added to Cap (09 s8).
	DecisionToleranceFloor int64 = 20
	// DecisionTolerancePercent is the percentage tolerance added to Cap (09 s8).
	DecisionTolerancePercent int64 = 20
)

// AllowDecision represents an allow_deletes decision record.
type AllowDecision struct {
	ID          int64
	Target      string
	FY          string
	State       string
	ExpiresAt   time.Time
	Cap         int64
	UsedDeleted int64 // sum files_deleted of runs with decision_id = ID
}

// ExpiresAt returns the expiry timestamp for a decision created at createdAt.
func ExpiresAt(createdAt time.Time) time.Time {
	return createdAt.Add(DecisionTTL)
}

// ValidAllow reports whether d is OPEN, matches (target, fy), and has not reached ExpiresAt.
func ValidAllow(d AllowDecision, target, fy string, now time.Time) bool {
	return d.State == "OPEN" && d.Target == target && d.FY == fy && now.Before(d.ExpiresAt)
}

// Cap computes the allow_deletes cap from plannedReal: N + max(20, ceil(20% of N)).
func Cap(plannedReal int64) int64 {
	if plannedReal < 0 {
		plannedReal = 0
	}
	tol := max(DecisionToleranceFloor, (plannedReal*DecisionTolerancePercent+99)/100)
	return plannedReal + tol
}

// RemainingCap returns the remaining delete allowance for d, clamped to 0.
func RemainingCap(d AllowDecision) int64 {
	return max(0, d.Cap-d.UsedDeleted)
}
