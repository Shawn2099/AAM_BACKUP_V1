package guard

// Measurement holds the facts gathered so far by the runner for Decide.
type Measurement struct {
	Target        *TargetFacts // nil = not yet measured
	AdoptDone     bool         // runner finished the adopt I/O requested earlier
	DestFiles     *int64
	FolderNeeded  *bool
	FolderCreated bool
	Walk          *Walk
	FreeBytes     *int64 // NAS only
}

// Inputs holds static pass context for Decide.
type Inputs struct {
	Target     string // "cloud" | "nas"
	Mode       string // source.mode: "fy" | "whole_drive"
	PassOrder  int    // 0, 1, 2
	FY         string
	MayCreate  bool  // clock allows FY actions and source.path exists
	MinFreeNAS int64 // MinFreeNASBytes constant passed by runner: free space the NAS must keep
	// BackedUp: the year was backed up to this destination before (a destination folder name was fixed at its
	// first backup, P117; fy.Remembered.BackedUp). Its missing folder is never created again (P78).
	BackedUp bool
	// SeveralFolders: more than one source folder matches the year (fy.PassPlan.Several). The year stops until
	// only one is left (P192).
	SeveralFolders bool
	// StoredLayout is the source layout the destination was written in (settings source_mode:<target>, #19);
	// "" = not known yet. The runner reads it; a read error never reaches Decide (the pass fails closed).
	StoredLayout string
}

// Fault codes of the year-folder rules (faults.CodeFY05 and CodeFY06; L0 packages do not import each other, a
// runner test keeps them equal).
const (
	// MinFreeNASBytes is the free space the NAS must have before a transfer (5 GiB, P207).
	MinFreeNASBytes int64 = 5 << 30

	// CodeYearFolderGone: a backed-up year folder is missing or renamed to something that no longer matches
	// (P78, P115, P191).
	CodeYearFolderGone = "AAM-FY-05"
	// CodeYearFolderSeveral: two or more folders match one year (P192).
	CodeYearFolderSeveral = "AAM-FY-06"
)

// Result is the next action or terminal guard outcome returned by Decide.
type Result struct {
	Need     string // "" | "probe" | "adopt" | "size" | "walk" | "create_folder" | "free_space"
	Phase    string // "guards"
	Outcome  string // "" | "fail" | "block" | "nothing_to_do" | "proceed"
	Code     string // fault code for fail/block
	Reason   string // status_reason: "g1" | "target" | "fault" | "nothing_to_do" | ""
	Adopt    AdoptAction
	Verdicts []Verdict
}

// Decide evaluates all guards in the canonical order from measured facts (09 s6.7).
func Decide(m Measurement, in Inputs) Result {
	var verdicts []Verdict

	// 1. Target probe.
	if m.Target == nil {
		return Result{
			Need:     "probe",
			Phase:    "guards",
			Verdicts: verdicts,
		}
	}

	// 2. Target guard + adopt.
	tv, act := TargetGuard(*m.Target)
	verdicts = append(verdicts, tv)
	if tv.Verdict == "BLOCK" {
		return Result{
			Phase:    "guards",
			Outcome:  "block",
			Code:     tv.Code,
			Reason:   "target",
			Adopt:    act,
			Verdicts: verdicts,
		}
	}
	// 2b. Source layout (#19, P260), before any adopt I/O. Only a new, empty place adopted by this run takes the
	// current layout (the adopt replaces the stored one, act.SetBaseline); adopting a place that holds files (an
	// approved DST-08 or DST-10) never converts it. The verdict is recorded only when it blocks, so the verdict
	// list of every other pass is as before.
	if !(tv.Verdict == "ADOPTED" && act.SetBaseline) {
		if lv, ok := LayoutGuard(in.StoredLayout, in.Mode); !ok {
			return Result{
				Phase:    "guards",
				Outcome:  "block",
				Code:     lv.Code,
				Reason:   "target",
				Verdicts: append(verdicts, lv),
			}
		}
	}

	if tv.Verdict == "ADOPTED" && !m.AdoptDone {
		return Result{
			Need:     "adopt",
			Phase:    "guards",
			Adopt:    act,
			Verdicts: verdicts,
		}
	}

	// 3. Destination file count.
	if m.DestFiles == nil {
		return Result{
			Need:     "size",
			Phase:    "guards",
			Verdicts: verdicts,
		}
	}

	// 4. Source walk.
	if m.Walk == nil {
		return Result{
			Need:     "walk",
			Phase:    "guards",
			Verdicts: verdicts,
		}
	}

	// 5a. P192: two or more folders match the year. The program cannot tell which is right: the year stops with
	// one mail and resumes once only one is left. Any pass order, both destinations.
	if in.Mode == "fy" && in.SeveralFolders && !m.Walk.ParentMissing {
		verdicts = append(verdicts, Verdict{Guard: "FY", Verdict: "FAIL", Code: CodeYearFolderSeveral})
		return Result{
			Phase:    "guards",
			Outcome:  "fail",
			Code:     CodeYearFolderSeveral,
			Reason:   "fault",
			Verdicts: verdicts,
		}
	}

	// 5b. P78, P115, P191: a year folder backed up before is missing (renamed to something that no longer
	// matches, moved or deleted). The year stops with a critical mail; the folder is never created again, and the
	// next run resumes once a matching folder is back. Any pass order. A missing source root stays AAM-SRC-01.
	if m.Walk.Missing && !m.Walk.ParentMissing && in.Mode == "fy" && in.BackedUp {
		verdicts = append(verdicts, Verdict{Guard: "FY", Verdict: "FAIL", Code: CodeYearFolderGone})
		return Result{
			Phase:    "guards",
			Outcome:  "fail",
			Code:     CodeYearFolderGone,
			Reason:   "fault",
			Verdicts: verdicts,
		}
	}

	// 5. FY folder creation (order 0 or 2, fy mode, MayCreate, not ParentMissing). Only a year never backed up
	// to this destination: the empty next-year folder deleted by staff is simply made again (P116).
	if m.Walk.Missing && !m.Walk.ParentMissing && in.Mode == "fy" &&
		(in.PassOrder == 0 || in.PassOrder == 2) && in.MayCreate && !m.FolderCreated {
		return Result{
			Need:     "create_folder",
			Phase:    "guards",
			Verdicts: verdicts,
		}
	}

	// 6. G1 source check.
	g1v, g1o := G1(*m.Walk, *m.DestFiles)
	verdicts = append(verdicts, g1v)
	switch g1o {
	case G1Fail:
		return Result{
			Phase:    "guards",
			Outcome:  "fail",
			Code:     g1v.Code,
			Reason:   "fault",
			Verdicts: verdicts,
		}
	case G1Block:
		return Result{
			Phase:    "guards",
			Outcome:  "block",
			Code:     g1v.Code,
			Reason:   "g1",
			Verdicts: verdicts,
		}
	case G1NothingToDo:
		return Result{
			Phase:    "guards",
			Outcome:  "nothing_to_do",
			Reason:   "nothing_to_do",
			Verdicts: verdicts,
		}
	}

	// 7. NAS free space check. Without a dry run the bytes to copy are unknown, so the NAS must
	// keep at least MinFreeNAS free before the transfer starts (P43: the dry run is gone).
	if in.Target == "nas" {
		if m.FreeBytes == nil {
			return Result{
				Need:     "free_space",
				Phase:    "guards",
				Verdicts: verdicts,
			}
		}
		if *m.FreeBytes < in.MinFreeNAS {
			return Result{
				Phase:    "guards",
				Outcome:  "fail",
				Code:     "AAM-DST-11",
				Reason:   "fault",
				Verdicts: verdicts,
			}
		}
	}

	// 8. Proceed: the transfer is always rclone sync; deletions are applied in the same run (P43).
	return Result{
		Phase:    "guards",
		Outcome:  "proceed",
		Verdicts: verdicts,
	}
}
