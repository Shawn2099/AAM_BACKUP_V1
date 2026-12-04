//go:build sim

package scenario

// Real-speed windows (L20 speed work, owner approval 2026-12-04 (a)). The time-lapse runs at real speed around
// a scenario event only when the program must act in that window: a scheduled run, a restart, a clock step the
// scheduler tick has to see, an operator pressing a button. An event the program only meets at its next own
// action (the next night's run, the next mail it sends) is applied by the harness at its exact lab time and the
// lab clock goes straight on: it gets no window (timelapse.Point.Inert).
//
// The list below names the events that need NO window. Everything else keeps its window: an unlisted event, a
// new event, every operator action and every clock and internet-time event. When unsure, keep the window. The
// list holds only kinds the L20 calendar plays and that were checked against it; add others only after the same
// check.
//
// What a window also gives, and why that is checked: a window lets the program tick (once a real minute) near
// the event, and a tick also starts due light jobs (maintenance 05:00, weekly report Monday 08:00, monthly
// report on the 1st 08:00, each queued until 12 hours after its due time). An event whose old window gave the
// only tick in such a span changes the day's mails. That is why "server off" keeps its window: L20 day 445 is a
// Monday with the server switched off at 10:00, and the ticks of that window sent the weekly report. None of
// the events below falls on a Monday or a 1st between 08:00 and 20:00 in L20 (TestL20Windows); maintenance
// does not change what the judge checks (the NAS _versions purge is part of the backup run).
// Events armed on a trace step (after_step) never had a window: they fire while the run is working.

// noWindow maps "actor event" to why the program does not act at the event's own time.
var noWindow = map[string]string{
	"nas unreachable":      "a state: the next run's probe finds the NAS off (NAS-01)",
	"nas damage":           "same-size damage on the NAS is found by the next full-check night",
	"cloud object_changed": "same-size damage in the bucket is found by the next full-check night",
	"mail down":            "a state: the next send fails and the mail is held (SAFE-5)",
	"mail login_refused":   "a state: the next send fails",
	// The clock verdict does not depend on when the internet went: with no internet time a jump never pauses
	// (schedule.DecideClock), so the ticks of the old window changed nothing.
	"server internet_down": "a state: the next run, send or clock check finds no internet",
}

// NeedsWindow reports whether the program must see the event at real speed, with the reason when it need not.
// Office events are played by the office actor and are never time-lapse points.
func NeedsWindow(actor, event string) (bool, string) {
	if why, ok := noWindow[actor+" "+event]; ok {
		return false, why
	}
	return true, ""
}
