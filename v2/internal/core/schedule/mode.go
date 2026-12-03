package schedule

// Destination modes (P165, CFG-1). A destination's schedule setting (cloud.schedule, nas.schedule) is either a
// schedule ("daily HH:MM", ...), the word "manual" or the word "off":
//
//   - scheduled: backed up on its schedule; the weekly full check runs on its check night.
//   - manual: never queued by the scheduler and never MISSED; Run now and Verify now work, and the first Run now
//     does the full check when the last one is 7 or more days old.
//   - off: the destination is disabled: no backups, no checks, no MISSED rows or missed mails. The weekly report
//     says it is off and since when.
//
// Parse still rejects "manual" and "off": callers ask DestModeOf first and parse only a scheduled destination.

// DestMode is how a destination runs.
type DestMode string

const (
	ModeScheduled DestMode = "scheduled"
	ModeManual    DestMode = "manual"
	ModeOff       DestMode = "off"
)

// The schedule words of the manual and off modes.
const (
	WordManual = "manual"
	WordOff    = "off"
)

// DestModeOf is the mode a destination's schedule setting selects. Anything other than the two words is a
// schedule (valid or not: Parse decides that).
func DestModeOf(spec string) DestMode {
	switch spec {
	case WordManual:
		return ModeManual
	case WordOff:
		return ModeOff
	}
	return ModeScheduled
}

// Runs reports whether the destination may run at all (Run now, Verify now, scheduled backups): every mode but
// off.
func (m DestMode) Runs() bool { return m != ModeOff }

// Scheduled reports whether the scheduler queues the destination's backups and records its MISSED nights.
func (m DestMode) Scheduled() bool { return m == ModeScheduled }
