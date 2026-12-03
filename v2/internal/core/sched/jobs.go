package sched

import (
	"time"

	"aam/internal/config"
)

const (
	MaintenanceSchedule   = "daily 05:00"
	WeeklyReportSchedule  = "weekly mon 08:00"
	MonthlyReportSchedule = "monthly 1 08:00"
	LightJobWindow        = 12 * time.Hour
)

// JobRow describes one entry in the fixed scheduler job table (08 s6.1).
type JobRow struct {
	Job       string
	Target    string
	Worker    string // "heavy" | "light"
	Spec      func(*config.Config) string
	Enabled   func(*config.Config) bool
	Budget    func(*config.Config) time.Duration
	HasMissed bool
	// ManualOnly rows are never queued by the scheduler and never get MISSED rows: they run only when
	// pressed ("Verify now", `aam run`). The table row stays so the dashboard and the trigger gate find it.
	ManualOnly bool
}

var fixedJobs = []JobRow{
	{
		Job:       "backup",
		Target:    "cloud",
		Worker:    "heavy",
		Spec:      func(c *config.Config) string { return c.Cloud.Schedule },
		Enabled:   func(c *config.Config) bool { return c != nil },
		Budget:    func(c *config.Config) time.Duration { return time.Duration(c.Cloud.MaxHours) * time.Hour },
		HasMissed: true,
	},
	{
		Job:       "backup",
		Target:    "nas",
		Worker:    "heavy",
		Spec:      func(c *config.Config) string { return c.NAS.Schedule },
		Enabled:   func(c *config.Config) bool { return c != nil && c.NAS != nil },
		Budget:    func(c *config.Config) time.Duration { return time.Duration(c.NAS.MaxHours) * time.Hour },
		HasMissed: true,
	},
	// weekly_audit is manual only ("Verify now"). The weekly full check runs inside the backup on check nights,
	// on the backup's own snapshot (P118, P120); the old Sunday audit read the live drive, so it is no longer
	// scheduled and jobs.weekly_audit is ignored.
	{
		Job:        "weekly_audit",
		Target:     "cloud",
		Worker:     "heavy",
		Spec:       func(*config.Config) string { return "" },
		Enabled:    func(c *config.Config) bool { return c != nil },
		Budget:     func(c *config.Config) time.Duration { return time.Duration(c.Jobs.AuditMaxHours) * time.Hour },
		HasMissed:  false,
		ManualOnly: true,
	},
	{
		Job:        "weekly_audit",
		Target:     "nas",
		Worker:     "heavy",
		Spec:       func(*config.Config) string { return "" },
		Enabled:    func(c *config.Config) bool { return c != nil && c.NAS != nil },
		Budget:     func(c *config.Config) time.Duration { return time.Duration(c.Jobs.AuditMaxHours) * time.Hour },
		HasMissed:  false,
		ManualOnly: true,
	},
	{
		Job:       "maintenance",
		Target:    "",
		Worker:    "light",
		Spec:      func(*config.Config) string { return MaintenanceSchedule },
		Enabled:   func(c *config.Config) bool { return c != nil },
		Budget:    func(*config.Config) time.Duration { return LightJobWindow },
		HasMissed: false,
	},
	{
		Job:       "weekly_report",
		Target:    "",
		Worker:    "light",
		Spec:      func(*config.Config) string { return WeeklyReportSchedule },
		Enabled:   func(c *config.Config) bool { return c != nil && c.Jobs.WeeklyReport },
		Budget:    func(*config.Config) time.Duration { return LightJobWindow },
		HasMissed: false,
	},
	{
		Job:       "monthly_report",
		Target:    "",
		Worker:    "light",
		Spec:      func(*config.Config) string { return MonthlyReportSchedule },
		Enabled:   func(c *config.Config) bool { return c != nil && c.Jobs.MonthlyReport },
		Budget:    func(*config.Config) time.Duration { return LightJobWindow },
		HasMissed: false,
	},
}

// Jobs returns a copy of the fixed job table in s6.1 order.
func Jobs() []JobRow {
	out := make([]JobRow, len(fixedJobs))
	copy(out, fixedJobs)
	return out
}
