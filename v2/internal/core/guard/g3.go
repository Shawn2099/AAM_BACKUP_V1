package guard

import (
	"math"
	"time"
)

// CountRealDeletes returns the number of real planned deletions from a dry-run.
// With --track-renames, moves are already excluded from raw delete lines (09 s6.3).
func CountRealDeletes(rawDeleteLines, _ int64) int64 {
	return rawDeleteLines
}

// Allowance computes the remaining G3 delete allowance for an occurrence (09 s6.3, XR-1).
func Allowance(destFiles, already int64, l Limits) int64 {
	if destFiles < 0 {
		destFiles = 0
	}
	if already < 0 {
		already = 0
	}
	base := destFiles + already
	var byPct int64
	if l.PercentHundredths > 0 {
		if base > math.MaxInt64/10000 || base > math.MaxInt64/l.PercentHundredths {
			byPct = math.MaxInt64
		} else {
			byPct = base * l.PercentHundredths / 10000
		}
	}
	limit := min(l.MaxFiles, max(l.FloorFiles, byPct))
	return max(0, limit-already)
}

// G3Input holds the dry-run measurements and decision context for G3.
type G3Input struct {
	Target    string // "cloud" | "nas"
	Raw       int64  // planned delete lines
	Moves     int64  // planned move lines
	Uploads   int64
	Bytes     int64
	DestFiles int64
	Already   int64 // sum files_deleted of earlier rows of this (occurrence, fy)
	Limits    Limits
	Decision  *AllowDecision // newest OPEN allow_deletes of (target, fy), nil = none
	Now       time.Time
}

// G3Result is the outcome of G3 evaluation.
type G3Result struct {
	Mode       Mode
	MaxDelete  int64
	DecisionID int64
	Real       int64
	Allowance  int64
	Verdict    Verdict
}

// G3 evaluates the mass-delete guard and computes Mode and --max-delete (09 s6.4, ER-01).
func G3(in G3Input, fy string) G3Result {
	real := CountRealDeletes(in.Raw, in.Moves)
	allow := Allowance(in.DestFiles, in.Already, in.Limits)
	var extra int64
	if in.Target == "cloud" {
		extra = in.Moves
	}

	var mode Mode
	var maxDelete int64
	var decisionID int64
	var decisionCap int64
	var verdictStr string
	var code string

	if real <= allow {
		mode = ModeSync
		maxDelete = allow + extra
		verdictStr = "PASS"
	} else if in.Decision != nil && ValidAllow(*in.Decision, in.Target, fy, in.Now) && RemainingCap(*in.Decision) >= real {
		rem := RemainingCap(*in.Decision)
		mode = ModeSync
		maxDelete = rem + extra
		decisionID = in.Decision.ID
		decisionCap = in.Decision.Cap
		verdictStr = "PASS"
	} else {
		mode = ModeCopyOnly
		maxDelete = 0
		verdictStr = "COPY_ONLY"
		code = "AAM-DEL-01"
	}

	metrics := map[string]any{
		"planned_deletes_raw": in.Raw,
		"planned_moves":       in.Moves,
		"planned_real":        real,
		"planned_uploads":     in.Uploads,
		"planned_bytes":       in.Bytes,
		"allowance":           allow,
		"already_deleted":     in.Already,
		"max_delete":          maxDelete,
		"decision_cap":        decisionCap,
	}
	if decisionID != 0 {
		metrics["decision_id"] = decisionID
	}

	return G3Result{
		Mode:       mode,
		MaxDelete:  maxDelete,
		DecisionID: decisionID,
		Real:       real,
		Allowance:  allow,
		Verdict: Verdict{
			Guard:   "G3",
			Verdict: verdictStr,
			Code:    code,
			Metrics: metrics,
		},
	}
}

// Backstop produces the post-transfer BACKSTOP verdict and any decision ID to cancel (09 s6.6).
func Backstop(mode Mode, maxDeleteHit bool, decisionID int64) (*Verdict, int64) {
	if mode == ModeCopyOnly {
		return nil, 0
	}
	if maxDeleteHit {
		return &Verdict{
			Guard:   "BACKSTOP",
			Verdict: "BLOCK",
			Code:    "AAM-DEL-03",
		}, decisionID
	}
	return &Verdict{
		Guard:   "BACKSTOP",
		Verdict: "PASS",
	}, 0
}
