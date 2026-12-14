package fy

// RememberedOrLegacy is the destination folder name of year f on a destination: remembered, the name fixed at
// the year's first backup there (P117), or "" when the year was never backed up there. A destination where a
// copy of the year already started (copiedBefore) but no name was remembered was written before P117 by a
// build that always used the canonical FYyy-yy, so that is the year's destination folder.
func RememberedOrLegacy(remembered string, f FY, copiedBefore bool) string {
	if remembered == "" && copiedBefore {
		return f.Name()
	}
	return remembered
}

// PassFolder is the source folder of a year's pass and the destination folder it is copied to.
type PassFolder struct {
	// Source is the folder's name under the source root, as found there (FY-3: the program renames
	// nothing). For a missing year it is the name the pass looks for: the remembered name of a
	// backed-up year (P78, never created), else the name a new folder would get (PlanFolder, P182).
	Source string
	// Dest is the folder's name under the destination root: the remembered name, else Source.
	Dest string
}

// PassPlan is the folder plan of one year's pass on one destination.
type PassPlan struct {
	Folder PassFolder
	// Missing: no source folder matches the year (renamed to something that does not match, deleted,
	// or not made yet). Folder then names the folder that is looked for.
	Missing bool
	// BackedUp: the year was backed up before, to this destination or to the other one. A missing
	// folder then stops the year with a critical mail and is never created again, by either
	// destination's pass (P78, P115, P191); otherwise it may be created (P116, P182).
	BackedUp bool
	// Several lists the source folders when more than one matches the year (sorted). The year stops
	// on both destinations with one mail naming them, and resumes once only one is left (P192).
	Several []string
	// Remember is the destination name to fix once this pass starts copying (P117): the folder's own
	// name at the year's first backup to this destination; "" when a name is already fixed.
	Remember string
}

// PlanPass decides the folder of year f's pass from the names of the source root's direct subfolders as
// the pass reads them, the destination name remembered for the year on this destination, and whether the
// year was backed up to any destination (backedUpAnywhere: one source folder, so a year copied to the NAS
// only is as much "backed up" for the cloud's pass) (P17, P78,
// P85, P113, P115, P116, P117, P178, P182, P192, FY-3). It is the one rule for every reader of a year
// folder: backup passes and the audit.
//
//   - Only names that match year f (MatchFolder: capitals, spaces and the other small variations) count.
//     Every other entry (an archive folder, another year, a look-alike) is never touched.
//   - One match: it is the year's folder. It is copied to the remembered destination folder (P117: a
//     later change of capitals or spacing at the source still writes to the same folder), or, at the
//     year's first backup, to a folder of its own name (FY-3), which is then remembered.
//   - Several matches: the year stops (P192); Folder is the first in sorted order, for the record only.
//   - No match: a backed-up year looks for its remembered name (the pass then stops, P78); a never
//     backed-up year looks for the name a new folder would get (PlanFolder).
//
// The result does not depend on listing order.
func PlanPass(dirs []string, f FY, remembered string, backedUpAnywhere bool) PassPlan {
	res := ResolveFolders(dirs, []FY{f})[f]
	plan := PassPlan{BackedUp: remembered != "" || backedUpAnywhere}
	switch {
	case res.None():
		plan.Missing = true
		name := remembered
		if name == "" {
			name = PlanFolder(dirs, f).Name
		}
		plan.Folder = PassFolder{Source: name, Dest: name}
		return plan
	case res.Several():
		plan.Several = append([]string(nil), res.Names...)
	}
	src := res.Names[0]
	plan.Folder = PassFolder{Source: src, Dest: DestName(remembered, src)}
	if remembered == "" {
		plan.Remember = src
	}
	return plan
}
