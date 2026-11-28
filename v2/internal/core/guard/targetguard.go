package guard

import "strings"

// AdoptDecision represents an OPEN adopt_target decision for a target.
type AdoptDecision struct {
	ID           int64
	Action       string // "write" | "read"
	SeenMarkerID string
}

// TargetFacts holds the measured state of a backup destination for TargetGuard.
type TargetFacts struct {
	DestIsLocal   bool
	MarkerPresent bool
	RootEmpty     bool           // no entries other than the marker; true also when RootMissing
	RootMissing   bool           // probe exit 3 (root does not exist); implies RootEmpty
	FirstRun      bool           // setting first_run:<target> is set; ONLY condition for silent H7 adopt
	MarkerID      string         // valid UUID when MarkerPresent (else "")
	AdoptedID     string         // settings adopted_marker_id:<target>, "" = none
	Adopt         *AdoptDecision // newest OPEN adopt_target decision for this target, nil = none
}

// AdoptAction describes any marker write/read or decision update required by TargetGuard.
type AdoptAction struct {
	Kind           string // "" | "write" | "read"
	AdoptID        string // for "read": the id to adopt; for "write": ""
	SetBaseline    bool   // write baseline_since:<target> = now
	ClearFirstRun  bool   // delete setting first_run:<target> after marker write succeeds
	DecisionID     int64  // 0 = automatic; else mark this decision USED after success
	CancelDecision int64  // decision that no longer matches: runner sets it CANCELLED
}

// TargetGuard evaluates the merged G4+G5 target identity and adopt rules (09 s6.2).
func TargetGuard(f TargetFacts) (Verdict, AdoptAction) {
	markerID := strings.ToLower(f.MarkerID)
	adoptedID := strings.ToLower(f.AdoptedID)
	rootEmpty := f.RootEmpty || f.RootMissing

	metrics := map[string]any{
		"marker_present": f.MarkerPresent,
		"root_empty":     rootEmpty,
		"marker_id":      markerID,
		"adopted_id":     adoptedID,
	}

	// T1: local destination always blocks; any open adopt decision stays OPEN.
	if f.DestIsLocal {
		return Verdict{
			Guard:   "TARGET",
			Verdict: "BLOCK",
			Code:    "AAM-DST-07",
			Metrics: metrics,
		}, AdoptAction{}
	}

	// T2: explicit adopt write when marker is absent.
	if f.Adopt != nil && f.Adopt.Action == "write" && !f.MarkerPresent {
		return Verdict{
				Guard:   "TARGET",
				Verdict: "ADOPTED",
				Metrics: metrics,
			}, AdoptAction{
				Kind:        "write",
				SetBaseline: rootEmpty,
				DecisionID:  f.Adopt.ID,
			}
	}

	// T3: explicit adopt read when present marker matches seen id.
	if f.Adopt != nil && f.Adopt.Action == "read" && f.MarkerPresent && markerID == strings.ToLower(f.Adopt.SeenMarkerID) {
		return Verdict{
				Guard:   "TARGET",
				Verdict: "ADOPTED",
				Metrics: metrics,
			}, AdoptAction{
				Kind:       "read",
				AdoptID:    markerID,
				DecisionID: f.Adopt.ID,
			}
	}

	// T4: adopt decision did not match current target state -> cancel it and evaluate T5-T10.
	var cancelID int64
	if f.Adopt != nil {
		cancelID = f.Adopt.ID
	}

	// T5 / T5b / T6 / T7: marker is absent.
	if !f.MarkerPresent {
		if rootEmpty {
			if adoptedID == "" && f.FirstRun {
				// T5: silent first-run adopt (H7).
				return Verdict{
						Guard:   "TARGET",
						Verdict: "ADOPTED",
						Metrics: metrics,
					}, AdoptAction{
						Kind:           "write",
						SetBaseline:    true,
						ClearFirstRun:  true,
						CancelDecision: cancelID,
					}
			}
			// T5b (no FirstRun) and T6 (adoptedID != ""): block AAM-DST-09.
			return Verdict{
				Guard:   "TARGET",
				Verdict: "BLOCK",
				Code:    "AAM-DST-09",
				Metrics: metrics,
			}, AdoptAction{CancelDecision: cancelID}
		}
		// T7: populated root with no marker.
		return Verdict{
			Guard:   "TARGET",
			Verdict: "BLOCK",
			Code:    "AAM-DST-10",
			Metrics: metrics,
		}, AdoptAction{CancelDecision: cancelID}
	}

	// T8: marker present and nothing adopted yet -> adopt present marker.
	if adoptedID == "" {
		return Verdict{
				Guard:   "TARGET",
				Verdict: "ADOPTED",
				Metrics: metrics,
			}, AdoptAction{
				Kind:           "read",
				AdoptID:        markerID,
				CancelDecision: cancelID,
			}
	}

	// T9: marker present but differs from adopted id.
	if markerID != adoptedID {
		return Verdict{
			Guard:   "TARGET",
			Verdict: "BLOCK",
			Code:    "AAM-DST-08",
			Metrics: metrics,
		}, AdoptAction{CancelDecision: cancelID}
	}

	// T10: marker matches adopted id.
	return Verdict{
		Guard:   "TARGET",
		Verdict: "PASS",
		Metrics: metrics,
	}, AdoptAction{CancelDecision: cancelID}
}
