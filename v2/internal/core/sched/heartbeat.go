package sched

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/paths"
)

// MaintenanceFlagMaxAge is the maximum age (forward or backward) for a fresh maintenance.flag (03 s9).
const MaintenanceFlagMaxAge = 2 * time.Hour

type heartbeatPayload struct {
	At      string `json:"at"`
	PID     int    `json:"pid"`
	Version string `json:"version"`
	BootID  string `json:"boot_id"`
}

// WriteHeartbeat atomically writes Root\run\heartbeat.
func WriteHeartbeat(p paths.Paths, now time.Time, pid int, bootID string) error {
	hbPath := p.Heartbeat()
	if err := os.MkdirAll(filepath.Dir(hbPath), 0o750); err != nil {
		return err
	}
	b, err := json.Marshal(heartbeatPayload{
		At:      buildinfo.TS(now),
		PID:     pid,
		Version: buildinfo.Version,
		BootID:  bootID,
	})
	if err != nil {
		return err
	}
	b = append(b, '\n')

	tmp := filepath.Join(filepath.Dir(hbPath), "heartbeat.tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, hbPath)
}

// Heartbeat is a heartbeat file as read back by ReadHeartbeat.
type Heartbeat struct {
	At      time.Time
	PID     int
	Version string
	BootID  string
}

// ReadHeartbeat reads the run folder's heartbeat file, the file WriteHeartbeat writes. A missing file returns an error
// for which os.IsNotExist (or errors.Is(err, fs.ErrNotExist)) is true; an unparsable file returns another error.
// It is the one reader of the format: doctor uses it.
func ReadHeartbeat(p paths.Paths) (Heartbeat, error) {
	raw, err := os.ReadFile(p.Heartbeat())
	if err != nil {
		return Heartbeat{}, err
	}
	var hb heartbeatPayload
	if err := json.Unmarshal(raw, &hb); err != nil {
		return Heartbeat{}, fmt.Errorf("heartbeat file is not valid: %w", err)
	}
	at, err := buildinfo.ParseTS(hb.At)
	if err != nil {
		return Heartbeat{}, fmt.Errorf("heartbeat time %q is not valid: %w", hb.At, err)
	}
	return Heartbeat{At: at, PID: hb.PID, Version: hb.Version, BootID: hb.BootID}, nil
}

// MaintenanceFlagInfo holds the parsed maintenance.flag fields.
type MaintenanceFlagInfo struct {
	Fresh     bool
	Purpose   string
	CreatedAt time.Time
}

type maintenanceFlagJSON struct {
	Purpose   string `json:"purpose"`
	CreatedAt string `json:"created_at"`
}

// ReadMaintenanceFlag inspects Root\run\maintenance.flag and checks freshness against now.
func ReadMaintenanceFlag(p paths.Paths, now time.Time) (MaintenanceFlagInfo, error) {
	flagPath := p.MaintenanceFlag()
	fi, err := os.Lstat(flagPath)
	if err != nil {
		if os.IsNotExist(err) {
			return MaintenanceFlagInfo{}, nil
		}
		return MaintenanceFlagInfo{}, err
	}
	raw, err := os.ReadFile(flagPath)
	if err != nil {
		return MaintenanceFlagInfo{}, err
	}
	var parsed maintenanceFlagJSON
	_ = json.Unmarshal(raw, &parsed)

	ts := fi.ModTime()
	if parsed.CreatedAt != "" {
		if t, perr := time.Parse(time.RFC3339, parsed.CreatedAt); perr == nil {
			ts = t
		}
	}
	age := now.Sub(ts)
	fresh := age < MaintenanceFlagMaxAge && age > -MaintenanceFlagMaxAge
	return MaintenanceFlagInfo{
		Fresh:     fresh,
		Purpose:   parsed.Purpose,
		CreatedAt: ts,
	}, nil
}
