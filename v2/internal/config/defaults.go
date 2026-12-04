package config

// Default returns a Config populated with all s8 defaults; required keys are empty and NAS is nil.
func Default() Config {
	return Config{
		Source: Source{Mode: "fy"}, // P213: year folders unless the config says whole_drive
		FY: FYConfig{
			OverlapActivateOn: MMDD{Month: 1, Day: 1}, // P181: the next year is active from 1 January
			OldYearDeadline:   MMDD{Month: 4, Day: 30},
		},
		Cloud: Cloud{
			// P193: due at 23:00 like the NAS; the scheduler queues the NAS first and the one heavy worker
			// starts the cloud straight after it. The run limit counts from the scheduled time (core/sched),
			// so 7 hours ends at 06:00 (P57, CFG-3).
			Schedule: "daily 23:00",
			MaxHours: 7,
		},
		Guards: Guards{
			MaxDeleteFiles:      500,
			MaxDeletePercent:    1000, // 10%
			MinDeleteFloorFiles: 20,
		},
		Rclone: Rclone{
			NoOutputMinutes: 45,
		},
		Jobs: Jobs{
			WeeklyAudit:   "", // ignored: the weekly full check runs inside the backup on check nights (P118, P120)
			AuditMaxHours: 8,
			WeeklyReport:  true,
			MonthlyReport: true,
		},
		Notifications: Notifications{
			SMTPHost:        "smtp.gmail.com",
			SMTPPort:        587,
			TimeLimitNights: DefaultTimeLimitNights,
		},
		Dashboard: Dashboard{
			Listen: "0.0.0.0:8443",
		},
		NightWindow: WindowConfig{Start: DefaultWindowStart, End: DefaultWindowEnd},
		// Network.Proxy: empty, no proxy.
	}
}

// Defaults of the 2.1 keys. Save writes each of them only when its value differs from these, so a 2.1
// build saves a 2.0.3 config.toml byte for byte and 2.0.3 can load it again after a rollback.
const (
	DefaultWindowStart     = "23:00"
	DefaultWindowEnd       = "06:00"
	DefaultTimeLimitNights = 3
)

// DefaultNAS returns the [nas] table defaults (P193), for callers that build a NAS section (setup answers).
func DefaultNAS() NAS { return defaultNAS() }

func defaultNAS() NAS {
	return NAS{
		Schedule:              "daily 23:00", // P193: first in the night window
		MaxHours:              3,             // P120: the NAS cannot use the whole night; the cloud gets the rest
		VersionsRetentionDays: 90,
	}
}
