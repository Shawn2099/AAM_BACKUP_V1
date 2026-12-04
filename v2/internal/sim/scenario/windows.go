//go:build sim

package scenario

// Real-speed windows (L20 speed work, owner approval 2026-12-04 (a)). The time-lapse runs at real speed around
// a scenario event only when the program must act in that window: a scheduled run, a restart, a clock step the
// scheduler tick has to see, an operator pressing a button. An event the program only meets at its next own
// action (the next night's run, the next mail it sends) is applied by the harness at its exact lab time and the
// lab clock goes straight on: it gets no window (timelapse.Point.Inert).
//
// The list below names the events that need NO window. Everything else keeps its window: an unlisted event, a
// new event, every operator action and every clock and internet-time event. When unsure, keep the window.
// Events armed on a trace step (after_step) never had a window: they fire while the run is working.

// noWindow maps "actor event" to why the program does not act at the event's own time.
var noWindow = map[string]string{
	// NAS: the state of the share or its files; the next run's probe, guard or check finds it.
	"nas unreachable":         "the next run's probe finds the NAS off (NAS-01)",
	"nas damage":              "same-size damage is found by the next full-check night",
	"nas password_change":     "the next run's logon fails",
	"nas disk_fill":           "the next run's free-space guard sees it",
	"nas versions_unwritable": "the next run's write to _versions fails",
	"nas share_missing":       "the next run's probe finds no share",
	// Bucket stand-in: found by the next run or full check.
	"cloud unreachable":     "the next run's probe fails",
	"cloud reachable":       "the next run's probe succeeds (the end of a state, like an ends item)",
	"cloud read_only":       "the next run's write fails",
	"cloud object_changed":  "found by the next full-check night",
	"cloud object_deleted":  "found by the next run or full check",
	"cloud marker_removed":  "the next run's marker check",
	"cloud marker_replaced": "the next run's marker check",
	// Mail server: the program sends mail from a run, a morning check or a tick releasing held mail; all of
	// those are at times of their own, never at the outage's start.
	"mail down":          "the next send fails and is held (SAFE-5)",
	"mail up":            "the next send or release goes through (the end of a state)",
	"mail login_refused": "the next send fails",
	"mail rcpt_refused":  "the next send fails for that recipient",
	"mail bad_cert":      "the next send fails",
	"mail slow":          "the next send is slow",
	"mail drop_mid":      "the next send is cut",
	// Server room: environment states that the next run meets. The service itself stopping (off) is done and
	// waited for by the harness; the program is not there to act until "on", which keeps its window.
	"server off":                  "the harness stops the service and waits; nothing runs until on",
	"server internet_down":        "the next run, send or clock check finds no internet",
	"server internet_up":          "the next run, send or clock check finds it back (the end of a state)",
	"server antivirus":            "the next run finds rclone.exe missing",
	"server rclone_restore":       "the next run finds rclone.exe back",
	"server vss_disabled":         "the next run's snapshot fails",
	"server shadow_storage_small": "the next run's snapshot meets it",
	"server source_full":          "the next run meets it",
}

// NeedsWindow reports whether the program must see the event at real speed, with the reason when it need not.
// Office events are played by the office actor and are never time-lapse points.
func NeedsWindow(actor, event string) (bool, string) {
	if why, ok := noWindow[actor+" "+event]; ok {
		return false, why
	}
	return true, ""
}
