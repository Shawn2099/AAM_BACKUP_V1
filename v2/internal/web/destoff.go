package web

import (
	"encoding/json"
	"time"

	"aam/internal/config"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/store"
)

// endedDestOff reports whether r ended without running because its destination was switched off (P183). Such a
// row is left out of the hero colours and the 30-night strip: it is no failure.
func endedDestOff(r store.Run) bool {
	return status.EndedDestOff(status.Status(r.Status), derefStr(r.StatusReason))
}

// offTargets maps each configured destination whose schedule is "off" to the time the scheduler first saw it
// off (store.KeyDestModeSince in settings), or the zero time when that is not recorded yet (P165, P183). The
// mode comes from the config, the date from the setting. A nil cfg has no off destinations.
func offTargets(cfg *config.Config, settings map[string]string) map[string]time.Time {
	out := map[string]time.Time{}
	if cfg == nil {
		return out
	}
	for _, t := range targetNames(cfg) {
		mode, ok := cfg.DestMode(t)
		if !ok || mode != schedule.ModeOff {
			continue
		}
		var ms store.DestModeSince
		if raw := settings[store.KeyDestModeSince(t)]; raw != "" &&
			json.Unmarshal([]byte(raw), &ms) == nil && ms.Mode == string(schedule.ModeOff) {
			out[t] = ms.Since
			continue
		}
		out[t] = time.Time{}
	}
	return out
}
