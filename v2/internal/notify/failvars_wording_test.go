package notify

import (
	"testing"

	"aam/internal/config"
	"aam/internal/core/faults"
)

// Audit 2026-12-14: a number in a fault text comes from the real setting, passed by the caller.
func TestFillVarsPassesSettingValues(t *testing.T) {
	cfg := config.Default()
	cfg.Rclone.NoOutputMinutes = 37
	cfg.NAS = &config.NAS{VersionsRetentionDays: 120}
	cfg.Notifications.SMTPHost = "mail.example.test"
	cfg.Jobs.WeeklyReport = false
	vars := map[string]string{}
	FillVars(vars, faults.CodeTOOL02, &cfg, "nas", "", nil)
	for k, want := range map[string]string{"minutes": "37", "retention_days": "120", "smtp_host": "mail.example.test", "weekly_report": "off"} {
		if vars[k] != want {
			t.Errorf("vars[%q] = %q, want %q", k, vars[k], want)
		}
	}
}
