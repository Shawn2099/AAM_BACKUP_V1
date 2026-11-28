package watchdog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// State mirrors Root\run\watchdog_state.json (03 s10.6).
type State struct {
	Starts           []time.Time          `json:"starts"`
	Kills            []time.Time          `json:"kills"`
	FallbackSent     map[string]time.Time `json:"fallback_sent"`
	LastRun          time.Time            `json:"last_run"`
	StopPendingSince time.Time            `json:"stop_pending_since,omitempty"`
	HeartbeatMissing int                  `json:"heartbeat_missing,omitempty"`
}

// LoadState reads Root\run\watchdog_state.json. Missing file returns empty state and nil error.
func LoadState(path string) (State, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return State{FallbackSent: map[string]time.Time{}}, nil
		}
		return State{FallbackSent: map[string]time.Time{}}, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{FallbackSent: map[string]time.Time{}}, err
	}
	if st.FallbackSent == nil {
		st.FallbackSent = map[string]time.Time{}
	}
	return st, nil
}

// SaveState trims Starts (1 h) and Kills (24 h) relative to now and atomically writes path.
func SaveState(path string, st State, now time.Time) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if st.FallbackSent == nil {
		st.FallbackSent = map[string]time.Time{}
	}
	st.Starts = trimSince(st.Starts, now.Add(-time.Hour))
	st.Kills = trimSince(st.Kills, now.Add(-24*time.Hour))

	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func trimSince(in []time.Time, cutoff time.Time) []time.Time {
	out := make([]time.Time, 0, len(in))
	for _, t := range in {
		if !t.Before(cutoff) {
			out = append(out, t)
		}
	}
	return out
}
