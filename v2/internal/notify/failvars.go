package notify

// The names and numbers of a fault text (title, What Happened, steps). Mail (Raise) and the dashboard use the same
// functions, so the two cannot show different words.

import (
	"encoding/json"
	"strconv"
	"strings"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/status"
	"aam/internal/store"
)

// FillVars adds the variables that vars does not have yet and that the settings and the run rows know: source,
// dest, nas_host, last_good, needed. It also writes stored ISO dates (deadline, when, last_good) as "30 Apr 2027".
// target is "nas", "cloud" or "". cfg may be nil. A value that nobody knows stays unset.
func FillVars(vars map[string]string, code string, cfg *config.Config, target, fyName string, runs []store.Run) {
	set := func(k, v string) {
		if vars[k] == "" && v != "" {
			vars[k] = v
		}
	}
	if cfg != nil {
		set("source", cfg.Source.Path)
		if cfg.NAS != nil {
			if host, _, ok := strings.Cut(strings.TrimPrefix(cfg.NAS.Path, `\\`), `\`); ok && strings.HasPrefix(cfg.NAS.Path, `\\`) {
				set("nas_host", host)
			}
		}
		switch {
		case target == "nas" && cfg.NAS != nil:
			set("dest", cfg.NAS.Path)
		case target == "cloud" && cfg.Cloud.Bucket != "":
			set("dest", strings.TrimSuffix("gs://"+cfg.Cloud.Bucket+"/"+cfg.Cloud.Prefix, "/"))
		}
	}
	if cfg != nil {
		// Numbers and switches that a fault text names (the text must follow the setting, not a fixed number).
		if cfg.Rclone.NoOutputMinutes > 0 {
			set("minutes", strconv.Itoa(cfg.Rclone.NoOutputMinutes))
		}
		if cfg.NAS != nil && cfg.NAS.VersionsRetentionDays > 0 {
			set("retention_days", strconv.Itoa(cfg.NAS.VersionsRetentionDays))
		}
		set("smtp_host", cfg.Notifications.SMTPHost)
		if !cfg.Jobs.WeeklyReport {
			vars["weekly_report"] = "off"
		}
	}
	if code == faults.CodeDST11 {
		set("needed", faults.FormatBytes(guard.MinFreeNASBytes))
	}
	if good := lastGood(runs, target, fyName); good != nil {
		set("last_good", faults.FormatDateTime(*good.StartedAt))
	}
	for _, k := range []string{"deadline", "when", "last_good"} {
		if d, err := fy.ParseDate(vars[k]); err == nil {
			vars[k] = faults.FormatDate(d.Start())
		} else if t, err := buildinfo.ParseTS(vars[k]); err == nil {
			vars[k] = faults.FormatDateTime(t)
		}
	}
}

// lastGood is the newest good backup of target. A backup of the same folder wins over a newer one of another folder.
func lastGood(runs []store.Run, target, fyName string) *store.Run {
	var same, any *store.Run
	for i := range runs {
		r := &runs[i]
		if r.Job != "backup" || r.StartedAt == nil || (target != "" && r.Target != target) ||
			!status.IsGood(r.Job, status.Status(r.Status)) {
			continue
		}
		if any == nil || r.StartedAt.After(*any.StartedAt) {
			any = r
		}
		if r.FY == fyName && (same == nil || r.StartedAt.After(*same.StartedAt)) {
			same = r
		}
	}
	if same != nil {
		return same
	}
	return any
}

// RunVars is the variables that one finished run row recorded for code: destination, folder, counts, the deleted
// and skipped files and the free space. The caller adds the rest with FillVars.
func RunVars(run store.Run, code string, cfg *config.Config) map[string]string {
	vars := map[string]string{"fy": FactsYearText(run.FY, WholeDriveRow(run, cfg))}
	if run.Target != "" {
		vars["target"] = faults.TargetPhrase(run.Target)
	}
	runCountVars(vars, run, code, cfg)
	facts := parseRunFacts(run.DetailJSON)
	if d := facts.Deletions; d != nil {
		vars["count"] = faults.FormatCount(int64(d.Files))
		vars["top_folders"] = folderLine(facts)
		if d.Limit != nil {
			vars["allowance"] = faults.FormatCount(*d.Limit)
		}
	}
	var d struct {
		Free        *int64   `json:"free_bytes"`
		LockedCount int64    `json:"locked_count"`
		LockedPaths []string `json:"locked_paths"`
	}
	_ = json.Unmarshal([]byte(run.DetailJSON), &d) // a field of another shape is skipped
	if d.Free != nil {
		vars["free"] = faults.FormatBytes(*d.Free)
	}
	if code == faults.CodeLCK01 && d.LockedCount > 0 {
		vars["count"] = faults.FormatCount(d.LockedCount)
	}
	if len(d.LockedPaths) > 0 {
		vars["paths"] = ListLine(d.LockedPaths, listRuneBudget)
	}
	return vars
}
