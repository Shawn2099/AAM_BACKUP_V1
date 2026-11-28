package guard

// Measurement holds the facts gathered so far by the runner for Decide.
type Measurement struct {
	Target        *TargetFacts // nil = not yet measured
	AdoptDone     bool         // runner finished the adopt I/O requested earlier
	DestFiles     *int64
	FolderNeeded  *bool
	FolderCreated bool
	Walk          *Walk
	Plan          *G3Input
	FreeBytes     *int64 // NAS only
}

// Inputs holds static pass context for Decide.
type Inputs struct {
	Target     string // "cloud" | "nas"
	Mode       string // source.mode: "fy" | "whole_drive"
	PassOrder  int    // 0, 1, 2
	FY         string
	MayCreate  bool  // clock allows FY actions and source.path exists
	MinFreeNAS int64 // MinFreeNASBytes constant passed by runner
}

// Result is the next action or terminal guard outcome returned by Decide.
type Result struct {
	Need       string // "" | "probe" | "adopt" | "size" | "walk" | "create_folder" | "dryrun" | "free_space"
	Phase      string // "guards" | "plan"
	Outcome    string // "" | "fail" | "block" | "nothing_to_do" | "proceed"
	Code       string // fault code for fail/block
	Reason     string // status_reason: "g1" | "target" | "fault" | "nothing_to_do" | "g3" | ""
	Adopt      AdoptAction
	Mode       Mode
	MaxDelete  int64
	DecisionID int64
	Verdicts   []Verdict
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

	// 5. FY folder creation (order 0 or 2, fy mode, MayCreate, not ParentMissing).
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

	// 7. Dry-run plan.
	if m.Plan == nil {
		return Result{
			Need:     "dryrun",
			Phase:    "plan",
			Verdicts: verdicts,
		}
	}

	// 8. G3 mass-delete guard.
	g3 := G3(*m.Plan, in.FY)
	verdicts = append(verdicts, g3.Verdict)

	// 9. NAS free space check.
	if in.Target == "nas" {
		if m.FreeBytes == nil {
			return Result{
				Need:       "free_space",
				Phase:      "plan",
				Mode:       g3.Mode,
				MaxDelete:  g3.MaxDelete,
				DecisionID: g3.DecisionID,
				Verdicts:   verdicts,
			}
		}
		if *m.FreeBytes < m.Plan.Bytes+in.MinFreeNAS {
			return Result{
				Phase:      "plan",
				Outcome:    "fail",
				Code:       "AAM-DST-11",
				Reason:     "fault",
				Mode:       g3.Mode,
				MaxDelete:  g3.MaxDelete,
				DecisionID: g3.DecisionID,
				Verdicts:   verdicts,
			}
		}
	}

	// 10. Proceed.
	return Result{
		Phase:      "plan",
		Outcome:    "proceed",
		Mode:       g3.Mode,
		MaxDelete:  g3.MaxDelete,
		DecisionID: g3.DecisionID,
		Verdicts:   verdicts,
	}
}
