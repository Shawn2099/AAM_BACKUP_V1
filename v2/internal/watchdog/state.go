package watchdog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// StateVersion is the current layout of Root\run\watchdog_state.json.
const StateVersion = 2

// State is Root\run\watchdog_state.json: the watchdog's whole memory between passes (ARCHITECTURE s14 [d6]).
// The doctor reads last_run (RFC3339), so that key and its format must stay.
type State struct {
	Version int `json:"version"`
	// LastRun is the time of the latest pass.
	LastRun time.Time `json:"last_run,omitzero"`
	// LastStart is the latest service start attempt by the watchdog (success or not): at most one per 24 h.
	LastStart time.Time `json:"last_start,omitzero"`
	// StaleCount counts consecutive passes that found the running service's heartbeat stale.
	StaleCount int `json:"stale_count"`
	// StalePID is the service PID of those stale readings; a new PID restarts the count.
	StalePID uint32 `json:"stale_pid,omitempty"`
	// LastStaleAt is the time of the latest counted stale reading; an old one does not chain.
	LastStaleAt time.Time `json:"last_stale_at,omitzero"`
	// StaleHeartbeatAt is the heartbeat value at the first stale reading (zero: missing). A kill needs the same
	// value on the second reading: the heartbeat did not move (review finding A).
	StaleHeartbeatAt time.Time `json:"stale_heartbeat_at,omitzero"`
	// LastHeartbeatAt is the heartbeat value seen on the latest pass (zero: missing), for the future-dated
	// heartbeat rule (review finding L).
	LastHeartbeatAt time.Time `json:"last_heartbeat_at,omitzero"`
	// LastFrozenKill is the latest kill of a frozen service: at most one per FrozenKillLimit (review finding I).
	LastFrozenKill time.Time `json:"last_frozen_kill,omitzero"`
	// StoppedSince is the first pass that found the service STOPPED (review finding H).
	StoppedSince time.Time `json:"stopped_since,omitzero"`
	// StartPendingSince is the first pass that found the service in START_PENDING (review finding N).
	StartPendingSince time.Time `json:"start_pending_since,omitzero"`
	// StopPendingSince is the first pass that found the service in STOP_PENDING.
	StopPendingSince time.Time `json:"stop_pending_since,omitzero"`
	// LastMorningCheck is the IST date (2006-01-02) of the latest completed morning check.
	LastMorningCheck string `json:"last_morning_check,omitempty"`
	// Alerts holds, per alert kind, when a direct (fallback) mail was last sent: at most one per day.
	Alerts map[string]time.Time `json:"alerts,omitempty"`
	// MissedDue holds, per destination named in the open missed-backup alert, the due time it missed.
	MissedDue map[string]time.Time `json:"missed_due,omitempty"`
	// PendingMail holds, per kill alert kind, the time of a kill whose mail has not gone out yet. It is retried
	// on later passes (through notify, else directly) until sent or PendingMailMaxAge old (review finding D).
	PendingMail map[string]time.Time `json:"pending_mail,omitempty"`
	// DBTimeouts counts consecutive passes whose database open or read did not answer in time (P306), and
	// DBTimeoutSince is the first of them. A pass that uses the database resets both. Older programs ignore
	// both keys.
	DBTimeouts     int       `json:"db_timeouts,omitempty"`
	DBTimeoutSince time.Time `json:"db_timeout_since,omitzero"`
}

// NewState returns an empty state of the current version.
func NewState() State {
	return State{Version: StateVersion, Alerts: map[string]time.Time{}, MissedDue: map[string]time.Time{}, PendingMail: map[string]time.Time{}}
}

// resetStale clears the stale-heartbeat count.
func (s *State) resetStale() {
	s.StaleCount, s.StalePID, s.LastStaleAt, s.StaleHeartbeatAt = 0, 0, time.Time{}, time.Time{}
}

// clone returns a deep copy, so the pure functions never change their input.
func (s State) clone() State {
	out := s
	out.Alerts = make(map[string]time.Time, len(s.Alerts))
	for k, v := range s.Alerts {
		out.Alerts[k] = v
	}
	out.MissedDue = make(map[string]time.Time, len(s.MissedDue))
	for k, v := range s.MissedDue {
		out.MissedDue[k] = v
	}
	out.PendingMail = make(map[string]time.Time, len(s.PendingMail))
	for k, v := range s.PendingMail {
		out.PendingMail[k] = v
	}
	return out
}

// ErrStateCorrupt is returned by LoadState when the file was read but cannot be parsed. Only then may the
// watchdog replace it with a fresh one.
var ErrStateCorrupt = errors.New("watchdog: state file corrupt")

// ErrStateUnreadable is returned by LoadState when the file exists but could not be read (locked by an
// antivirus or backup agent, access denied). Its content is unknown: the watchdog must neither act on an empty
// state nor overwrite the file (review finding E).
var ErrStateUnreadable = errors.New("watchdog: state file unreadable")

// LoadState reads the state file. A missing file gives an empty state and no error (first pass). A file that
// cannot be read gives an empty state and an error wrapping ErrStateUnreadable; one that cannot be parsed, an
// empty state and an error wrapping ErrStateCorrupt.
func LoadState(path string) (State, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NewState(), nil
		}
		return NewState(), errors.Join(ErrStateUnreadable, err)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return NewState(), errors.Join(ErrStateCorrupt, err)
	}
	if st.StaleCount < 0 {
		return NewState(), errors.Join(ErrStateCorrupt, errors.New("negative stale_count"))
	}
	st.Version = StateVersion
	if st.Alerts == nil {
		st.Alerts = map[string]time.Time{}
	}
	if st.MissedDue == nil {
		st.MissedDue = map[string]time.Time{}
	}
	if st.PendingMail == nil {
		st.PendingMail = map[string]time.Time{}
	}
	return st, nil
}

// SaveState writes the state atomically: a temp file in the same folder, flushed, then renamed over path.
func SaveState(path string, st State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	st.Version = StateVersion
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
