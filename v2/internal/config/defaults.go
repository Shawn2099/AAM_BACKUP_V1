package config

// Default returns a Config populated with all s8 defaults; required keys are empty and NAS is nil.
func Default() Config {
	return Config{
		FY: FYConfig{
			OverlapActivateOn: MMDD{Month: 1, Day: 1}, // P181: the next year is active from 1 January
			OldYearDeadline:   MMDD{Month: 4, Day: 30},
		},
		Cloud: Cloud{
			Schedule: "daily 18:00",
			MaxHours: 6,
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
			SMTPHost: "smtp.gmail.com",
			SMTPPort: 587,
		},
		Dashboard: Dashboard{
			Listen: "0.0.0.0:8443",
		},
	}
}

func defaultNAS() NAS {
	return NAS{
		Schedule:              "daily 01:00",
		MaxHours:              4,
		VersionsRetentionDays: 90,
	}
}
