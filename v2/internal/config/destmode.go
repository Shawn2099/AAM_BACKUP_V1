package config

import "aam/internal/core/schedule"

// DestMode is the mode of a backup destination ("cloud" or "nas") under c: scheduled, manual or off, from its
// schedule setting (P165, schedule.DestModeOf). ok is false for a nil config, a NAS that is not configured, or
// an unknown target.
func (c *Config) DestMode(target string) (mode schedule.DestMode, ok bool) {
	if c == nil {
		return "", false
	}
	switch target {
	case "cloud":
		return schedule.DestModeOf(c.Cloud.Schedule), true
	case "nas":
		if c.NAS == nil {
			return "", false
		}
		return schedule.DestModeOf(c.NAS.Schedule), true
	}
	return "", false
}

// DestRuns reports whether the destination is configured and not off: its backups and checks may run (P165).
func (c *Config) DestRuns(target string) bool {
	m, ok := c.DestMode(target)
	return ok && m.Runs()
}

// DestScheduled reports whether the destination is configured and runs on its schedule (not manual, not off).
func (c *Config) DestScheduled(target string) bool {
	m, ok := c.DestMode(target)
	return ok && m.Scheduled()
}
