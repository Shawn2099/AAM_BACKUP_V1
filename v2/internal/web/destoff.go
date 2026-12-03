package web

import (
	"encoding/json"
	"time"

	"aam/internal/config"
	"aam/internal/core/schedule"
	"aam/internal/store"
)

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
