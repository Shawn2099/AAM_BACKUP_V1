// Package guard implements pure (L0) backup safety rules: G1, the target guard and adopt, the audit
// one-way rule, and Decide.
package guard

// Verdict is one element of runs.detail_json.verdicts (03 s3.6).
type Verdict struct {
	Guard   string         `json:"guard"`
	Verdict string         `json:"verdict"`
	Code    string         `json:"code,omitempty"`
	Metrics map[string]any `json:"metrics,omitempty"`
}

// Walk describes the outcome of source.FirstRegularFile as mapped by the runner.
type Walk struct {
	Missing       bool
	ParentMissing bool
	Unlistable    bool
	FirstFile     string
	// SkippedDirs is the number of sub-folders the walk could not list. With no file found the source was not
	// measured: FAILED AAM-SRC-02, never "empty" (review R1-7). A file found with skipped folders passes (P70).
	SkippedDirs int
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
	if w.SkippedDirs > 0 {
		return Verdict{
			Guard:   "G1",
			Verdict: "FAIL",
			Code:    "AAM-SRC-02",
			Metrics: map[string]any{"skipped_dirs": w.SkippedDirs},
		}, G1Fail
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
