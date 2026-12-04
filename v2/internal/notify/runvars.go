package notify

import (
	"encoding/json"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/store"
)

// runCountVars adds the {count} and {source} mail variables of the faults raised from a run row whose catalogue
// text names them (A1). The count is what the run recorded; when the row has none, count stays unset and the
// catalogue's honest fallback ("an unknown number of") is printed.
//
//   - AAM-CHK-01: the full check's remaining differences when it failed the pass (it decides last), else the
//     quick check's failing files (detail "full_check" / "verify").
//   - AAM-AUD-01: the audit's differences (detail "audit").
//   - AAM-RUN-02: the files rclone could not copy (runs.errors).
//   - AAM-SRC-03: the files at the destination (the G1 BLOCK verdict's dest_files, else runs.dest_files).
func runCountVars(vars map[string]string, run store.Run, code string, cfg *config.Config) {
	switch code {
	case faults.CodeCHK01, faults.CodeAUD01, faults.CodeRUN02, faults.CodeSRC03:
	default:
		return
	}
	if cfg != nil && cfg.Source.Path != "" {
		vars["source"] = cfg.Source.Path
	}
	if n, ok := runCount(run, code); ok {
		vars["count"] = faults.FormatCount(n)
	}
}

// runDetail is the part of runs.detail_json runCount reads. verify is verify.DailyVerdict (no JSON tags);
// full_check is the runner's fullCheckDetail; audit is core/audit's section; verdicts are guard.Verdict.
type runDetail struct {
	Verify *struct {
		Fault   string `json:"Fault"`
		Failing int64  `json:"Failing"`
	} `json:"verify"`
	FullCheck *struct {
		CheckFails bool  `json:"check_fails"`
		Remaining  int64 `json:"remaining"`
	} `json:"full_check"`
	Audit *struct {
		Differences *int64 `json:"differences"`
	} `json:"audit"`
	Verdicts []struct {
		Guard   string `json:"guard"`
		Code    string `json:"code"`
		Metrics struct {
			DestFiles *int64 `json:"dest_files"`
		} `json:"metrics"`
	} `json:"verdicts"`
}

// runCount is the count the row recorded for code; ok is false when it recorded none.
func runCount(run store.Run, code string) (int64, bool) {
	var d runDetail
	if run.DetailJSON != "" {
		_ = json.Unmarshal([]byte(run.DetailJSON), &d) // a field of another shape is skipped, the rest is read
	}
	switch code {
	case faults.CodeCHK01:
		if d.FullCheck != nil && d.FullCheck.CheckFails && d.FullCheck.Remaining > 0 {
			return d.FullCheck.Remaining, true
		}
		if d.Verify != nil && d.Verify.Fault == faults.CodeCHK01 && d.Verify.Failing > 0 {
			return d.Verify.Failing, true
		}
	case faults.CodeAUD01:
		if d.Audit != nil && d.Audit.Differences != nil && *d.Audit.Differences > 0 {
			return *d.Audit.Differences, true
		}
	case faults.CodeRUN02:
		if run.Errors != nil && *run.Errors > 0 {
			return *run.Errors, true
		}
	case faults.CodeSRC03:
		for _, v := range d.Verdicts {
			if v.Guard == "G1" && v.Code == faults.CodeSRC03 && v.Metrics.DestFiles != nil && *v.Metrics.DestFiles > 0 {
				return *v.Metrics.DestFiles, true
			}
		}
		if run.DestFiles != nil && *run.DestFiles > 0 {
			return *run.DestFiles, true
		}
	}
	return 0, false
}
