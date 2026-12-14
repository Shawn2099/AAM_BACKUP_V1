//go:build livebox

// Package livebox is the Go port of the Python livebox harness (docs/v2-lean/plan/LIVEBOX_GO_TESTMATRIX_2026-11-29.md).
// It is never imported by the product (guard LB-GUARD-01).
package livebox

// Verdict values of a Check.
const (
	Pass    = "PASS"
	Fail    = "FAIL"
	Finding = "FINDING"
	Known   = "KNOWN"
	NotRun  = "NOT_RUN"
)

// Check is one oracle or safety result, the unit written to checks.jsonl.
type Check struct {
	ID       string   `json:"check_id"`
	Verdict  string   `json:"verdict"`
	Expected any      `json:"expected,omitempty"`
	Observed any      `json:"observed,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
	Day      string   `json:"day,omitempty"` // YYYY-MM-DD, simulated
}
