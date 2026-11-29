package web

// Open decision prompts (17 s6.7.3), shared by /status and /decisions. Pure: the caller loads the
// snapshot (open incidents, newest backup rows, OPEN decisions, settings) and passes the clock in.
// Nothing here reads the database, the config, the filesystem or time.Now.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/store"
)

// Button is one form button of a prompt (17 s6.7.3): the hidden inputs kind, target, fy, from_run_id,
// run_now go with it.
type Button struct {
	Text      string
	Kind      string // allow_deletes | adopt_target | retire_folder | extend_final
	Target    string
	FY        string
	FromRunID int64
	RunNow    bool
}

// Prompt is one open decision prompt (17 s6.7.3). Code is the table row ("P1", "P1b", ...).
type Prompt struct {
	Code    string
	Target  string
	FY      string
	Heading string   // fault title
	Lines   []string // the numbers and notes
	Steps   []string // faults.Render steps
	Buttons []Button
}

// PromptInput is the snapshot the prompts are built from.
type PromptInput struct {
	Now          time.Time
	Settings     map[string]string
	Incidents    []store.Incident
	Runs         []store.Run
	Decisions    []store.Decision // OPEN decisions
	DeletedUnder map[int64]int64  // files_deleted per allow_deletes decision ID
	// SourcePaths is config source.path per target, for the folder names in P4 and P6. A target
	// missing from the map leaves the folder name out of those lines.
	SourcePaths map[string]string
}

// BuildPrompts builds the open decision prompts: for each open incident in the order given, the prompts
// of its class (P1..P4b, P6, P6b, P7); then P5 for every held previous FY in the settings.
func BuildPrompts(in PromptInput) []Prompt {
	prev := fy.Of(in.Now).Prev()
	var out []Prompt
	for _, inc := range in.Incidents {
		out = append(out, incidentPrompts(in, inc, prev)...)
	}
	return append(out, heldPrompts(in, prev)...)
}

// incidentPrompts maps one open incident to its prompt rows of 17 s6.7.3.
func incidentPrompts(in PromptInput, inc store.Incident, prev fy.FY) []Prompt {
	guardName := ""
	if inc.Guard != nil {
		guardName = *inc.Guard
	}
	switch {
	case inc.Class == "copy_only":
		return copyOnlyPrompts(in, inc)
	case inc.Class == "blocked" && guardName == "TARGET":
		switch inc.FaultCode {
		case faults.CodeDST08, faults.CodeDST09, faults.CodeDST10:
			return adoptPrompts(in, inc)
		case faults.CodeDST07:
			return []Prompt{{
				Code: "P3", Target: inc.Target, FY: inc.FY, Heading: faultTitle(inc.FaultCode),
				Steps: renderSteps(inc.FaultCode, in, inc.Target, inc.FY, nil),
			}}
		}
	case inc.Class == "blocked" && guardName == "G1":
		return retirePrompts(in, inc, prev)
	case inc.Class == "retired_changed":
		return changedPrompts(in, inc, prev)
	case inc.Class == "locked":
		return lockedPrompts(inc)
	}
	return nil
}

// copyOnlyPrompts is P1 (cleanup waiting for an allowance) or P1b (an allowance is open).
func copyOnlyPrompts(in PromptInput, inc store.Incident) []Prompt {
	row := newestRun(in.Runs, func(r store.Run) bool {
		return r.Job == "backup" && r.Target == inc.Target && r.FY == inc.FY && r.Status == "COPY_ONLY"
	})
	if row == nil || row.PlannedDeletes == nil {
		return nil
	}
	p := Prompt{
		Target: inc.Target, FY: inc.FY, Heading: faultTitle(inc.FaultCode),
		Steps: renderSteps(inc.FaultCode, in, inc.Target, inc.FY, nil),
	}
	if d := openAllowance(in, inc.Target, inc.FY); d != nil {
		p.Code = "P1b"
		p.Lines = []string{allowanceLine(in, *d)}
		return []Prompt{p}
	}
	planned := *row.PlannedDeletes
	p.Code = "P1"
	p.Lines = append([]string{
		fmt.Sprintf("%d files would be deleted from the backup (limit: %d)", planned, guard.Cap(planned)),
	}, topFolderLines(row.DetailJSON)...)
	p.Lines = append(p.Lines, fmt.Sprintf("Valid for %d hours", int(guard.DecisionTTL/time.Hour)))
	p.Buttons = []Button{
		{Text: "Allow cleanup", Kind: runner.KindAllowDeletes, Target: inc.Target, FY: inc.FY, FromRunID: row.ID},
		{Text: "Allow cleanup and run now", Kind: runner.KindAllowDeletes, Target: inc.Target, FY: inc.FY,
			FromRunID: row.ID, RunNow: true},
	}
	return []Prompt{p}
}

// adoptPrompts is P2 (the target can be adopted) or P2b (an adopt_target decision is already OPEN). The
// target is the server-wide one, so FY is always "".
func adoptPrompts(in PromptInput, inc store.Incident) []Prompt {
	row := newestRun(in.Runs, func(r store.Run) bool {
		return r.Job == "backup" && r.Target == inc.Target && r.FY == "" && r.Status == "BLOCKED" &&
			r.FaultCode != nil && *r.FaultCode == inc.FaultCode
	})
	if row == nil {
		return nil
	}
	p := Prompt{Target: inc.Target, Heading: faultTitle(inc.FaultCode)}
	if hasOpenDecision(in, runner.KindAdoptTarget, inc.Target, "") {
		p.Code = "P2b"
		p.Lines = []string{"Will be used as the backup target at the next backup."}
		return []Prompt{p}
	}
	p.Code = "P2"
	p.Steps = renderSteps(inc.FaultCode, in, inc.Target, "", nil)
	if marker := seenMarker(row.DetailJSON); marker != "" {
		p.Lines = []string{"Marker found on the target: " + marker}
	}
	p.Buttons = []Button{{
		Text: "Use this as the backup target", Kind: runner.KindAdoptTarget, Target: inc.Target, FromRunID: row.ID,
	}}
	return []Prompt{p}
}

// retirePrompts is P4 (G1 on the previous FY: retire button) or P4b (current or next FY, or the whole
// drive: steps only). An older FY has no prompt.
func retirePrompts(in PromptInput, inc store.Incident, prev fy.FY) []Prompt {
	cur := fy.Of(in.Now)
	p := Prompt{Target: inc.Target, FY: inc.FY, Heading: faultTitle(inc.FaultCode)}
	switch inc.FY {
	case prev.Name():
	case "", cur.Name(), cur.Next().Name():
		p.Code = "P4b"
		p.Steps = []string{"Check that the drive is connected; the next backup clears this."}
		return []Prompt{p}
	default:
		return nil
	}

	row := newestRun(in.Runs, func(r store.Run) bool {
		return r.Job == "backup" && r.Target == inc.Target && r.FY == inc.FY && r.Status == "BLOCKED" &&
			r.FaultCode != nil && *r.FaultCode == inc.FaultCode
	})
	if row == nil {
		return nil
	}
	p.Code = "P4"
	extra := map[string]string{}
	if row.DestFiles != nil {
		p.Lines = append(p.Lines, fmt.Sprintf("Files in the backup: %d", *row.DestFiles))
		extra["count"] = fmt.Sprint(*row.DestFiles)
	}
	if src := in.SourcePaths[inc.Target]; src != "" {
		p.Lines = append(p.Lines, "Source folder: "+folderOf(in, inc.Target, inc.FY))
	}
	p.Steps = renderSteps(inc.FaultCode, in, inc.Target, inc.FY, extra)
	p.Buttons = []Button{{
		Text: "Retire this folder (keep the backup)", Kind: runner.KindRetireFolder,
		Target: inc.Target, FY: inc.FY, FromRunID: row.ID,
	}}
	return []Prompt{p}
}

// changedPrompts is P6 (a retired previous FY changed: extend button) or P6b (an older FY: support only).
func changedPrompts(in PromptInput, inc store.Incident, prev fy.FY) []Prompt {
	p := Prompt{Target: inc.Target, FY: inc.FY, Heading: faultTitle(inc.FaultCode)}
	switch {
	case inc.FY == prev.Name():
		when := humanTime(in.Settings[store.KeyFYRetiredAt(inc.Target, inc.FY)])
		p.Code = "P6"
		p.Lines = []string{fmt.Sprintf("Files in %s changed after %s", folderOf(in, inc.Target, inc.FY), when)}
		p.Steps = renderSteps(inc.FaultCode, in, inc.Target, inc.FY, map[string]string{"retired_at": when})
		p.Buttons = []Button{{
			Text: "Back up this FY for 7 more days", Kind: runner.KindExtendFinal, Target: inc.Target, FY: inc.FY,
		}}
		return []Prompt{p}
	case olderFY(inc.FY, prev):
		p.Code = "P6b"
		p.Lines = []string{"This year is older than last year; it cannot be backed up again automatically. Contact support."}
		return []Prompt{p}
	}
	return nil
}

// lockedPrompts is P7: an open file that a program keeps open (info only).
func lockedPrompts(inc store.Incident) []Prompt {
	p := Prompt{
		Code: "P7", Target: inc.Target, FY: inc.FY, Heading: faultTitle(inc.FaultCode),
		Steps: []string{"Close the program that keeps it open before the backup time"},
	}
	var d struct {
		Path string `json:"path"`
		Days int64  `json:"days"`
	}
	if json.Unmarshal([]byte(inc.DetailJSON), &d) == nil && d.Path != "" {
		p.Lines = []string{fmt.Sprintf("%s has not been backed up for %d days", d.Path, d.Days)}
	}
	return []Prompt{p}
}

// heldPrompts is P5: a previous FY in fy_state held (settings order, so the output is stable).
func heldPrompts(in PromptInput, prev fy.FY) []Prompt {
	var keys []string
	for k := range in.Settings {
		if strings.HasPrefix(k, "fy_state:") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var out []Prompt
	for _, k := range keys {
		if in.Settings[k] != string(fy.StateHeld) {
			continue
		}
		target, name, ok := strings.Cut(strings.TrimPrefix(k, "fy_state:"), ":")
		if !ok || name != prev.Name() {
			continue
		}
		p := Prompt{
			Code: "P5", Target: target, FY: name,
			Heading: "Final backup of " + name + " never succeeded",
		}
		if dl := in.Settings[store.KeyFinalDeadline(target, name)]; dl != "" {
			p.Lines = append(p.Lines, "Final backup deadline: "+dl)
		}
		if last := newestRun(in.Runs, func(r store.Run) bool {
			return r.Job == "backup" && r.Target == target && r.FY == name
		}); last != nil {
			p.Lines = append(p.Lines, "Last backup: "+failureText(*last, parseDetail(last.DetailJSON)))
		}
		p.Buttons = []Button{
			{Text: "Try 7 more days", Kind: runner.KindExtendFinal, Target: target, FY: name},
			{Text: "Accept and retire", Kind: runner.KindRetireFolder, Target: target, FY: name},
		}
		out = append(out, p)
	}
	return out
}

// DoneMessage is the one-line confirmation for a known done value on /status (17 s6.7.3). The values
// "saved" and "nochange" belong to the settings page (17 s6.11), and unknown values give "".
func DoneMessage(done string) string {
	switch done {
	case "allow_deletes":
		return "Saved: cleanup allowed for 48 hours."
	case "allowed_run_now":
		return "Saved: cleanup allowed; a backup was started."
	case "allowed_queued":
		return "Saved: cleanup allowed. A backup is already waiting or running; the next backup uses the permission."
	case "adopt_target":
		return "Saved: this is now the backup target. The next backup uses it."
	case "retire_folder":
		return "Saved: the folder is retired; its backup is kept."
	case "extend_final":
		return "Saved: this year is backed up for 7 more days."
	case "run_now":
		return "Run started."
	}
	return ""
}

// openAllowance is the OPEN, unexpired allow_deletes decision of (target, fy), or nil.
func openAllowance(in PromptInput, target, fyName string) *store.Decision {
	for i := range in.Decisions {
		d := &in.Decisions[i]
		if d.Kind == runner.KindAllowDeletes && d.State == "OPEN" && d.Target == target && d.FY == fyName &&
			d.ExpiresAt != nil && in.Now.Before(*d.ExpiresAt) {
			return d
		}
	}
	return nil
}

// hasOpenDecision reports whether an OPEN decision of kind exists for (target, fy).
func hasOpenDecision(in PromptInput, kind, target, fyName string) bool {
	for _, d := range in.Decisions {
		if d.Kind == kind && d.State == "OPEN" && d.Target == target && d.FY == fyName {
			return true
		}
	}
	return false
}

// allowanceLine is P1b's line: who allowed the cleanup, until when, the cap and what is left of it.
func allowanceLine(in PromptInput, d store.Decision) string {
	capN := decisionCap(d)
	left := max(0, capN-in.DeletedUnder[d.ID])
	until := ""
	if d.ExpiresAt != nil {
		until = d.ExpiresAt.In(buildinfo.IST()).Format("2 Jan 2006 15:04")
	}
	return fmt.Sprintf("Cleanup allowed by %s until %s, up to %d files (%d left)", d.CreatedBy, until, capN, left)
}

// decisionCap reads the cap of an allow_deletes decision. Decisions written before cap existed fall back
// to the cap of planned_real.
func decisionCap(d store.Decision) int64 {
	var p struct {
		Cap         *int64 `json:"cap"`
		PlannedReal *int64 `json:"planned_real"`
	}
	if err := json.Unmarshal([]byte(d.ParamsJSON), &p); err != nil {
		return 0
	}
	switch {
	case p.Cap != nil:
		return *p.Cap
	case p.PlannedReal != nil:
		return guard.Cap(*p.PlannedReal)
	}
	return 0
}

// newestRun is the matching row with the highest ID, or nil.
func newestRun(runs []store.Run, match func(store.Run) bool) *store.Run {
	var best *store.Run
	for i := range runs {
		if match(runs[i]) && (best == nil || runs[i].ID > best.ID) {
			best = &runs[i]
		}
	}
	return best
}

// topFolderLines reads detail.plan.top_folders of a COPY_ONLY row: "<path>: <n> files".
func topFolderLines(detailJSON string) []string {
	var d struct {
		Plan struct {
			TopFolders []struct {
				Path    string `json:"path"`
				Deletes int64  `json:"deletes"`
			} `json:"top_folders"`
		} `json:"plan"`
	}
	if json.Unmarshal([]byte(detailJSON), &d) != nil {
		return nil
	}
	out := make([]string, 0, len(d.Plan.TopFolders))
	for _, f := range d.Plan.TopFolders {
		out = append(out, fmt.Sprintf("%s: %d files", f.Path, f.Deletes))
	}
	return out
}

// seenMarker reads the marker id a DST-08 target block reported, or "".
func seenMarker(detailJSON string) string {
	var d struct {
		Verdicts []struct {
			Guard   string         `json:"guard"`
			Code    string         `json:"code"`
			Metrics map[string]any `json:"metrics"`
		} `json:"verdicts"`
	}
	if json.Unmarshal([]byte(detailJSON), &d) != nil {
		return ""
	}
	for _, v := range d.Verdicts {
		if v.Guard == "TARGET" && v.Code == faults.CodeDST08 {
			id, _ := v.Metrics["marker_id"].(string)
			return id
		}
	}
	return ""
}

// renderSteps is the faults.Render steps of code with the prompt's names and the extra variables.
func renderSteps(code string, in PromptInput, target, fyName string, extra map[string]string) []string {
	vars := map[string]string{"target": target, "source": in.SourcePaths[target], "fy": fyName}
	for k, v := range extra {
		vars[k] = v
	}
	return faults.Render(code, vars).Steps
}

// folderOf is the source folder of a FY: "<source.path>\<fy>", or the FY name alone when the path is unknown.
func folderOf(in PromptInput, target, fyName string) string {
	if src := in.SourcePaths[target]; src != "" {
		return src + `\` + fyName
	}
	return fyName
}

// olderFY reports whether the FY named name starts before cur. An unparsable name is not older.
func olderFY(name string, cur fy.FY) bool {
	f, err := fy.Parse(name)
	return err == nil && f.StartYear < cur.StartYear
}

// humanTime renders a stored RFC 3339 time as "2 Jan 2006 15:04" in IST. Anything else comes back as stored.
func humanTime(raw string) string {
	t, err := buildinfo.ParseTS(raw)
	if err != nil {
		return raw
	}
	return t.Format("2 Jan 2006 15:04")
}
