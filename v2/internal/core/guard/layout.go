package guard

// CodeLayoutChanged is AAM-DST-15 (faults.CodeDST15; L0 packages do not import each other, a runner test keeps
// them equal): the destination holds the other source layout (#19, P260).
const CodeLayoutChanged = "AAM-DST-15"

// LayoutGuard is the source-layout rule of a destination (#19, P260). stored is the layout the destination was
// written in (settings source_mode:<target>, "" = not known yet); mode is source.mode now. A destination that
// holds one layout (year folders or the whole folder) refuses backups in the other: a sync would mirror the other
// layout away. The layout changes only by pointing the destination at a new, empty folder or prefix, which stores
// the new layout when it is adopted. An unknown stored layout never blocks: the first good run stores it.
func LayoutGuard(stored, mode string) (Verdict, bool) {
	v := Verdict{Guard: "LAYOUT", Verdict: "PASS", Metrics: map[string]any{"stored": stored, "mode": mode}}
	if stored == "" || stored == mode {
		return v, true
	}
	v.Verdict, v.Code = "BLOCK", CodeLayoutChanged
	return v, false
}
