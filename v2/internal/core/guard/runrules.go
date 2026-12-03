package guard

// Run-level rules of the backup pipeline (ARCHITECTURE s4 [d6], s7, s11). They decide; the runner gathers the
// facts and applies the result.

// Source volume serial verdicts (P119, P147).
const (
	SerialFirst   = "first"   // nothing recorded yet: record the serial seen now
	SerialSame    = "same"    // the recorded serial
	SerialChanged = "changed" // another volume (or a replaced disk): report, never block
	SerialUnknown = "unknown" // the serial could not be read now: report, never block
)

// SourceSerial compares the serial seen at run time with the recorded one. It never blocks (P147): a changed
// serial is reported by one critical mail and a dashboard notice, and the run goes on. What still blocks a wrong
// disk is the empty-source and missing-year rules.
func SourceSerial(recorded string, haveRecorded bool, current string) string {
	switch {
	case current == "":
		return SerialUnknown
	case !haveRecorded || recorded == "":
		return SerialFirst
	case recorded == current:
		return SerialSame
	}
	return SerialChanged
}

// PurgeAllowed reports whether old versions may be purged after a run (ARCHITECTURE s7, s11): only on a
// confirmed clock ("OK"). A clock that is wrong or could not be checked purges nothing, because a date jumped
// forward would purge every old version. reason is "" when allowed, else "clock_<kind>" or "clock_not_checked".
func PurgeAllowed(clockKind string) (bool, string) {
	switch clockKind {
	case "OK":
		return true, ""
	case "":
		return false, "clock_not_checked"
	}
	return false, "clock_" + clockKind
}
