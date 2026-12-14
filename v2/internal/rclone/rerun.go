package rclone

import (
	"strconv"
	"strings"
)

// DefaultRerunCap is the most locked or unreadable paths a rerun may exclude (ARCHITECTURE section 6; names ending
// in a dot or a space do not count, P159): more than that points to
// a broken source, not to locked files.
const DefaultRerunCap = 200

// Reason codes of DecideRerun, one per condition. They are the names shown in the flow trace (SIMULATION S7b).
const (
	ReasonExitCode      = "exit_code"
	ReasonFatal         = "fatal"
	ReasonUnknownError  = "unknown_error"
	ReasonRootError     = "root_error"
	ReasonSnapshotGone  = "snapshot_gone"
	ReasonDestCompanion = "dest_companion"
	ReasonProbeReadable = "probe_readable"
	ReasonOverCap       = "over_cap"
	ReasonNoCandidates  = "no_candidates"
	ReasonAlreadyRerun  = "already_rerun"
)

// rerunConditionOrder is the order in which conditions are listed and the first failing one becomes Reason.
var rerunConditionOrder = []string{
	ReasonAlreadyRerun, ReasonExitCode, ReasonFatal, ReasonRootError, ReasonSnapshotGone,
	ReasonUnknownError, ReasonDestCompanion, ReasonNoCandidates, ReasonOverCap, ReasonProbeReadable,
}

// ProbeResult is the caller's test of one candidate at the source.
//
// Readable must be true when the program could open the path (a file: open with full sharing and read one
// byte; a folder: list it) and also when the path does not exist at the source. It must be false only when the
// open or the listing failed with a real read error (denied, sharing violation, lock, I/O). A path that does
// not exist at the source cannot be a source-read error: for instance a destination-only folder that rclone
// failed to list gives the same `failed to open directory` message (the local backend also lists the NAS).
type ProbeResult struct {
	Path     string
	Readable bool
}

// RerunInput is everything DecideRerun needs; it reads no files and asks no questions.
type RerunInput struct {
	Exit                int
	Fatal               bool // Evidence.HasFatal()
	Class               Classification
	SourceRootError     bool // Evidence.HasSourceRootError()
	SnapshotInUse       bool
	SnapshotStillExists bool // Windows still lists the snapshot ID; read only when SnapshotInUse
	Probes              []ProbeResult
	Cap                 int  // 0 or less means DefaultRerunCap
	AlreadyRerun        bool // this attempt is itself the rerun: never a third
}

// Condition is one rule of the decision with its value, for the flow trace. OK is true when the condition
// allows the rerun.
type Condition struct {
	Code  string
	OK    bool
	Value string
}

// RerunDecision is the result of DecideRerun.
type RerunDecision struct {
	Allowed bool
	// Reason is the first failing condition's code (see the Reason constants); empty when Allowed.
	Reason string
	// Conditions lists every condition with its value, always in the same order.
	Conditions []Condition
	// Exclude are the paths for the exclude list; empty unless Allowed.
	Exclude []SkipCandidate
	// Refused are candidates whose probe could open the path (or had no probe result).
	Refused []SkipCandidate
}

// Failed reports whether the condition with this code did not hold.
func (d RerunDecision) Failed(code string) bool {
	for _, c := range d.Conditions {
		if c.Code == code {
			return !c.OK
		}
	}
	return false
}

// DecideRerun implements ARCHITECTURE section 6 "[d6] When the rerun is allowed". All conditions must hold.
// Every condition is evaluated and listed, so the trace shows the whole picture, not only the first failure.
//
// Exit codes: the rule refuses 3, 7 and 10 by name. It also refuses 0 (nothing failed), 2 (usage), 8 and 9,
// which cannot carry source-read errors; a rerun is possible only after exit 1, 4, 5 or 6 (fail safe: an
// unforeseen code means no rerun).
func DecideRerun(in RerunInput) RerunDecision {
	limit := in.Cap
	if limit <= 0 {
		limit = DefaultRerunCap
	}
	probeOK := map[string]bool{}
	for _, p := range in.Probes {
		probeOK[p.Path] = p.Readable
	}
	var refused []SkipCandidate
	var readableNames []string
	for _, c := range in.Class.Candidates {
		if c.Unsupported {
			continue // P159: the name itself proves rclone cannot read it; no probe can open it either
		}
		r, have := probeOK[c.Path]
		if !have || r {
			refused = append(refused, c)
			if have {
				readableNames = append(readableNames, c.Path)
			} else {
				readableNames = append(readableNames, c.Path+" (no probe result)")
			}
		}
	}

	exitOK := rerunExitCode(in.Exit)
	unknown := len(in.Class.Unknown)
	unknownOK := unknown == 0 && !in.Class.StatsGap
	unknownVal := "unknown_lines=" + strconv.Itoa(unknown)
	if in.Class.StatsGap {
		unknownVal += "; " + in.Class.StatsGapDetail
	}

	conds := map[string]Condition{
		ReasonAlreadyRerun: {ReasonAlreadyRerun, !in.AlreadyRerun, "already_rerun=" + strconv.FormatBool(in.AlreadyRerun)},
		ReasonExitCode:     {ReasonExitCode, exitOK, "exit=" + strconv.Itoa(in.Exit)},
		ReasonFatal:        {ReasonFatal, !in.Fatal, "fatal=" + strconv.FormatBool(in.Fatal)},
		ReasonRootError:    {ReasonRootError, !in.SourceRootError, "source_root_error=" + strconv.FormatBool(in.SourceRootError)},
		ReasonSnapshotGone: {ReasonSnapshotGone, !in.SnapshotInUse || in.SnapshotStillExists,
			"snapshot_in_use=" + strconv.FormatBool(in.SnapshotInUse) + " still_exists=" + strconv.FormatBool(in.SnapshotStillExists)},
		ReasonUnknownError:  {ReasonUnknownError, unknownOK, unknownVal},
		ReasonDestCompanion: {ReasonDestCompanion, len(in.Class.DestCompanion) == 0, "dest_companion_lines=" + strconv.Itoa(len(in.Class.DestCompanion))},
		ReasonNoCandidates:  {ReasonNoCandidates, len(in.Class.Candidates) > 0, "candidates=" + strconv.Itoa(len(in.Class.Candidates))},
		ReasonOverCap:       {ReasonOverCap, in.Class.CappedCount() <= limit, "candidates=" + strconv.Itoa(in.Class.CappedCount()) + " cap=" + strconv.Itoa(limit)},
		ReasonProbeReadable: {ReasonProbeReadable, len(refused) == 0, "readable=" + strconv.Itoa(len(refused)) + listSuffix(readableNames)},
	}

	var d RerunDecision
	d.Allowed = true
	for _, code := range rerunConditionOrder {
		c := conds[code]
		d.Conditions = append(d.Conditions, c)
		if !c.OK && d.Allowed {
			d.Allowed = false
			d.Reason = code
		}
	}
	d.Refused = refused
	if d.Allowed {
		d.Exclude = append([]SkipCandidate(nil), in.Class.Candidates...)
	}
	return d
}

func listSuffix(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return " [" + strings.Join(names, "; ") + "]"
}
