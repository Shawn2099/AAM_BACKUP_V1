// Package guard implements pure (L0) backup safety rules: G1, target guard, G3, decisions, and Decide.
package guard

// Mode is the rclone transfer mode decided by G3.
type Mode string

const (
	ModeSync     Mode = "SYNC"
	ModeCopyOnly Mode = "COPY_ONLY"
)

// Verdict is one element of runs.detail_json.verdicts (03 s3.6).
type Verdict struct {
	Guard   string         `json:"guard"`
	Verdict string         `json:"verdict"`
	Code    string         `json:"code,omitempty"`
	Metrics map[string]any `json:"metrics,omitempty"`
}

// Limits holds the G3 guard thresholds from config (percent stored in hundredths, 03 s8.1).
type Limits struct {
	MaxFiles          int64
	PercentHundredths int64
	FloorFiles        int64
}

// Walk describes the outcome of source.FirstRegularFile as mapped by the runner.
type Walk struct {
	Missing       bool
	ParentMissing bool
	Unlistable    bool
	FirstFile     string
}

// G1Outcome is the control-flow result of G1.
type G1Outcome int

const (
	G1Pass G1Outcome = iota
	G1NothingToDo
	G1Block
	G1Fail
)

// G1 evaluates the source-has-real-files rule (09 s6.1, 03 s18.5 step 5).
func G1(w Walk, destFiles int64) (Verdict, G1Outcome) {
	if w.ParentMissing || w.Missing {
		return Verdict{
			Guard:   "G1",
			Verdict: "FAIL",
			Code:    "AAM-SRC-01",
		}, G1Fail
	}
	if w.Unlistable {
		return Verdict{
			Guard:   "G1",
			Verdict: "FAIL",
			Code:    "AAM-SRC-02",
		}, G1Fail
	}
	if w.FirstFile != "" {
		return Verdict{
			Guard:   "G1",
			Verdict: "PASS",
			Metrics: map[string]any{"first_file": w.FirstFile},
		}, G1Pass
	}
	if destFiles > 0 {
		return Verdict{
			Guard:   "G1",
			Verdict: "BLOCK",
			Code:    "AAM-SRC-03",
			Metrics: map[string]any{"dest_files": destFiles},
		}, G1Block
	}
	return Verdict{
		Guard:   "G1",
		Verdict: "PASS",
		Metrics: map[string]any{"nothing_to_do": true},
	}, G1NothingToDo
}
