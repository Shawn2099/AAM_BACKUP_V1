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
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/runner"
	"aam/internal/notify"
	"aam/internal/store"
)

// Button is one form button of a prompt (17 s6.7.3): the hidden inputs kind, target, fy, from_run_id,
// run_now go with it.
type Button struct {
	Text      string
	Kind      string // adopt_target | retire_folder | extend_final | close_off_faults
	Target    string
	FY        string
	FromRunID int64
	RunNow    bool // always false: run_now belonged to allow_deletes, which is gone (P43)
}

// Prompt is one open decision prompt (17 s6.7.3). Code is the table row ("P1", "P1b", ...).
type Prompt struct {
	Code    string
	Target  string
	FY      string
	Heading string   // fault title
	Lines   []string // the numbers and notes
	// SupportLines are facts only the Admin and support read (the marker of a destination): the dashboard puts
	// them in a "For Support" fold-out that a User does not get (B-13).
	SupportLines []string
	Steps        []string // faults.Render steps
	Buttons      []Button
	Fault        string // the fault code that What and Risk come from
	What         string // What Happened
	Risk         string // Is Your Data At Risk?
	// Note: the prompt is a warning or information, not a problem the person must act on. The dashboard then
	// says "Note" (amber); an ACTION incident says "Needs Your Action" like every other problem (P287 (8)).
	Note bool
}

// PromptInput is the snapshot the prompts are built from.
type PromptInput struct {
	Now       time.Time
	Settings  map[string]string
	Incidents []store.Incident
	Runs      []store.Run
	Decisions []store.Decision // OPEN decisions
	// SourcePaths is config source.path per target, for the folder names in P4 and P6. A target
	// missing from the map leaves the folder name out of those lines.
	SourcePaths map[string]string
	// OffTargets are the configured destinations whose schedule is "off", with the time the scheduler first saw
	// them off (zero when not recorded yet). Their open faults get the P8 prompt (P183).
	OffTargets map[string]time.Time
	Config     *config.Config // may be nil; the fault texts then say less
}

// BuildPrompts builds the open decision prompts: for each open incident in the order given, the prompts
// of its class (P1..P4b, P6, P6b, P7); then P5 for every held previous FY in the settings; then P8 for every
// switched-off destination with open faults.
func BuildPrompts(in PromptInput) []Prompt {
	prev := fy.Of(in.Now).Prev()
	var out []Prompt
	for _, inc := range in.Incidents {
		for _, p := range incidentPrompts(in, inc, prev) {
			out = append(out, withFacts(p, inc.FaultCode, incidentVars(in, inc)))
		}
	}
	out = append(out, heldPrompts(in, prev)...)
	return append(out, offPrompts(in)...)
}

// offPrompts is P8 (P183): a destination that is switched off still has open faults. They were mailed one last
// time at switch-off and stay open until someone approves closing them (close_off_faults). Cloud first, then NAS.
func offPrompts(in PromptInput) []Prompt {
	var out []Prompt
	for _, target := range []string{"cloud", "nas"} {
		since, off := in.OffTargets[target]
		if !off {
			continue
		}
		var lines []string
		for _, inc := range in.Incidents {
			if inc.Target != target {
				continue
			}
			line := inc.FaultCode + " " + faultTitle(inc.FaultCode)
			if inc.FY != "" {
				line += ", " + inc.FY
			}
			lines = append(lines, line+" (since "+inc.OpenedAt.In(buildinfo.IST()).Format("2 Jan 2006")+")")
		}
		if len(lines) == 0 {
			continue
		}
		p := Prompt{
			Code: "P8", Target: target,
			Heading: capFirst(destName(target)) + " is turned off. Close its open problems?",
			Lines:   append([]string{OffSinceText(since) + ". These problems are still open:"}, lines...),
			Steps:   []string{"If you turned it off on purpose, press Close These Problems. Until then they stay open."},
			Buttons: []Button{{Text: "Close These Problems", Kind: runner.KindCloseOffFaults, Target: target}},
		}
		var codes []string
		for _, inc := range in.Incidents {
			if inc.Target == target {
				codes = append(codes, faultTitle(inc.FaultCode))
			}
		}
		vars := map[string]string{"target": faults.TargetPhrase(target), "faults": strings.Join(codes, ", ")}
		if !since.IsZero() {
			vars["when"] = faults.FormatDate(since)
		}
		out = append(out, withFacts(p, faults.CodeDST14, vars))
	}
	return out
}

// withFacts gives a prompt the What Happened and Is Data At Risk texts of its fault.
func withFacts(p Prompt, code string, vars map[string]string) Prompt {
	if _, ok := faults.Lookup(code); ok {
		r := faults.RenderFor(code, vars, faults.SurfaceWeb)
		p.Fault, p.What, p.Risk = code, capFirst(r.What), capFirst(r.Risk)
	}
	return p
}

// OffSinceText is "Off since <date>" of a switched-off destination (P183), or "Off" when the time the scheduler
// first saw it off is not recorded yet.
func OffSinceText(since time.Time) string {
	if since.IsZero() {
		return "Off"
	}
	return "Off since " + since.In(buildinfo.IST()).Format("2 Jan 2006")
}

// incidentPrompts maps one open incident to its prompt rows of 17 s6.7.3.
func incidentPrompts(in PromptInput, inc store.Incident, prev fy.FY) []Prompt {
	guardName := ""
	if inc.Guard != nil {
		guardName = *inc.Guard
	}
	switch {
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
		return lockedPrompts(in, inc)
	}
	return nil
}

// adoptPrompts is P2 (the target can be adopted) or P2b (an adopt_target decision is already OPEN). The
// target is the server-wide one, so the decision takes no FY. The block row is of any year: in year-folder mode
// the pass that met the block has its year, and the runner reads the newest row of the destination (any FY).
func adoptPrompts(in PromptInput, inc store.Incident) []Prompt {
	row := newestRun(in.Runs, func(r store.Run) bool {
		return r.Job == "backup" && r.Target == inc.Target && r.Status == "BLOCKED" &&
			r.FaultCode != nil && *r.FaultCode == inc.FaultCode
	})
	if row == nil {
		return nil
	}
	p := Prompt{Target: inc.Target, Heading: faultTitle(inc.FaultCode)}
	if hasOpenDecision(in, runner.KindAdoptTarget, inc.Target, "") {
		p.Code = "P2b"
		p.Lines = []string{"AAM Backup uses this destination in the next backup."}
		return []Prompt{p}
	}
	p.Code = "P2"
	p.Steps = renderSteps(inc.FaultCode, in, inc.Target, "", nil)
	if marker := seenMarker(row.DetailJSON); marker != "" {
		p.SupportLines = []string{"AAM Backup found this marker on the destination: " + marker}
	}
	if inc.FaultCode == faults.CodeDST10 {
		// A destination with files and no marker: support approves it on the command line, never a button (P283).
		return []Prompt{p}
	}
	p.Buttons = []Button{{
		Text: "Use This Destination", Kind: runner.KindAdoptTarget, Target: inc.Target, FromRunID: row.ID,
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
		p.Steps = []string{"Make sure that the drive is connected. The next backup clears this problem."}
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
	extra := map[string]string{"retire_button": "yes"}
	if row.DestFiles != nil {
		p.Lines = append(p.Lines, fmt.Sprintf("Files in the backup: %d", *row.DestFiles))
		extra["count"] = fmt.Sprint(*row.DestFiles)
	}
	if src := in.SourcePaths[inc.Target]; src != "" {
		p.Lines = append(p.Lines, "Source folder: "+folderOf(in, inc.Target, inc.FY))
	}
	p.Steps = renderSteps(inc.FaultCode, in, inc.Target, inc.FY, extra)
	p.Buttons = []Button{{
		Text: "Stop Backing Up This Folder (Keep The Backup)", Kind: runner.KindRetireFolder,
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
		p.Lines = []string{fmt.Sprintf("Files in %s changed after %s.", folderOf(in, inc.Target, inc.FY), when)}
		p.Steps = renderSteps(inc.FaultCode, in, inc.Target, inc.FY, map[string]string{"retired_at": when})
		p.Buttons = []Button{{
			Text: "Try For 7 More Days", Kind: runner.KindExtendFinal, Target: inc.Target, FY: inc.FY,
		}}
		return []Prompt{p}
	case olderFY(inc.FY, prev):
		p.Code = "P6b"
		p.Lines = []string{"This year is older than last year. AAM Backup cannot back it up again by itself. Contact support."}
		return []Prompt{p}
	}
	return nil
}

// lockedPrompts is P7: files that a program kept open on 3 or more nights (AAM-LCK-01). The person must close
// the program, so it is a note only when the incident is not of kind ACTION.
func lockedPrompts(in PromptInput, inc store.Incident) []Prompt {
	p := Prompt{
		Code: "P7", Target: inc.Target, FY: inc.FY, Heading: faultTitle(inc.FaultCode), Note: inc.Kind != "ACTION",
		Steps: []string{"Close the program that has this file open (for example Tally or Excel) before you leave the office. AAM Backup copies the file in the next backup."},
	}
	v := incidentVars(in, inc)
	if v["paths"] != "" {
		days := v["days"]
		if days == "" {
			days = "several"
		}
		p.Lines = []string{fmt.Sprintf("Not backed up for %s nights: %s", days, v["paths"])}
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
			Heading: "The final backup of " + name + " did not succeed",
		}
		if dl := in.Settings[store.KeyFinalDeadline(target, name)]; dl != "" {
			p.Lines = append(p.Lines, "Deadline for the final backup: "+humanDate(dl))
		}
		if last := newestRun(in.Runs, func(r store.Run) bool {
			return r.Job == "backup" && r.Target == target && r.FY == name
		}); last != nil {
			p.Lines = append(p.Lines, "Last backup: "+failureText(*last, parseDetail(last.DetailJSON)))
		}
		p.Buttons = []Button{
			{Text: "Try For 7 More Days", Kind: runner.KindExtendFinal, Target: target, FY: name},
			{Text: "Stop Backing Up This Folder (Keep The Backup)", Kind: runner.KindRetireFolder, Target: target, FY: name},
		}
		vars := map[string]string{"target": faults.TargetPhrase(target), "fy": name,
			"deadline": in.Settings[store.KeyFinalDeadline(target, name)]}
		notify.FillVars(vars, faults.CodeFY01, in.Config, target, name, in.Runs)
		out = append(out, withFacts(p, faults.CodeFY01, vars))
	}
	return out
}

// humanDate shows a stored date (YYYY-MM-DD) as "30 Apr 2027". A value that does not parse stays as it is.
func humanDate(raw string) string {
	d, err := fy.ParseDate(raw)
	if err != nil {
		return raw
	}
	return d.Start().Format("2 Jan 2006")
}

// DoneMessage is the one-line confirmation for a known done value on /status (17 s6.7.3). The values
// "saved" and "nochange" belong to the settings page (17 s6.11), and unknown values give "".
func DoneMessage(done string) string {
	switch done {
	case "adopt_target":
		return "Saved. AAM Backup uses this destination in the next backup."
	case "retire_folder":
		return "Saved. AAM Backup no longer backs up this folder. The backup is kept."
	case "extend_final":
		return "Saved. AAM Backup backs up this year for 7 more days."
	case runner.KindCloseOffFaults:
		return "Saved. The open problems of the turned-off destination are closed."
	case "run_now":
		return "AAM Backup put the backup in the queue. It starts in about 1 minute, or after the backup that runs now ends. Backup History shows the result."
	case "verify_now":
		return "AAM Backup put the weekly check in the queue. It starts in about 1 minute, or after the backup that runs now ends."
	}
	return ""
}

// DoneMessageFor is DoneMessage with the destination and the FY folder that the button named (W3 item 4).
// The redirect carries them as target= and fy=. A value that is empty gives the message without it.
func DoneMessageFor(done, target, fyName string) string {
	where := ""
	if target != "" {
		where = destName(target)
	}
	switch done {
	case "adopt_target":
		if where != "" {
			return "Saved. AAM Backup uses " + where + " as the backup destination from the next backup."
		}
	case "retire_folder":
		if where != "" && fyName != "" {
			return "Saved. AAM Backup no longer backs up " + fyName + " on " + where + ". The backup is kept."
		}
	case "extend_final":
		if where != "" && fyName != "" {
			return "Saved. AAM Backup backs up " + fyName + " on " + where + " for 7 more days."
		}
	case runner.KindCloseOffFaults:
		if where != "" {
			return "Saved. The open problems of " + where + " are closed."
		}
	case "run_now":
		if where != "" {
			return "AAM Backup put the backup to " + where + " in the queue. It starts in about 1 minute, or after the backup that runs now ends. Backup History shows the result."
		}
	case "verify_now":
		if where != "" {
			return "AAM Backup put the weekly check of " + where + " in the queue. It starts in about 1 minute, or after the backup that runs now ends."
		}
	}
	return DoneMessage(done)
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
			return runner.SeenMarkerID(v.Metrics)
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
	return faults.RenderFor(code, vars, faults.SurfaceWeb).Steps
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
