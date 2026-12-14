package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// jobs.weekly_audit is ignored (P118, P120): an old config.toml with the key, even with a value that is not a
// schedule, still loads; a set value is one warning, never an error; a change of it moves no schedule floor.
func TestWeeklyAuditKeyIgnored(t *testing.T) {
	if Default().Jobs.WeeklyAudit != "" {
		t.Fatalf("default jobs.weekly_audit = %q, want empty", Default().Jobs.WeeklyAudit)
	}

	for _, v := range []string{"weekly sun 06:00", "not a schedule"} {
		c := validTestConfig()
		c.Jobs.WeeklyAudit = v
		probs := Validate(c, Env{})
		if len(probs) != 1 || probs[0].Severity != SevWarning || probs[0].Key != "jobs.weekly_audit" || probs[0].Code != "ignored" {
			t.Fatalf("Validate with jobs.weekly_audit=%q = %+v, want one 'ignored' warning", v, probs)
		}
		if !strings.Contains(probs[0].Msg, "ignored") {
			t.Fatalf("warning text %q does not say the key is ignored", probs[0].Msg)
		}
	}

	body := `schema_version = 1
firm_name = "Acme CA"

[source]
mode = "fy"
path = 'D:\Clients'

[cloud]
bucket = "acme-backups"

[jobs]
weekly_audit = "weekly sun 06:00"

[notifications]
smtp_username = "aam@example.com"
sender = "aam@example.com"
alerts = ["alerts@example.com"]
`
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, warns, err := LoadAndValidate(p, Env{})
	if err != nil {
		t.Fatalf("LoadAndValidate with jobs.weekly_audit: %v", err)
	}
	if cfg.Jobs.WeeklyAudit != "weekly sun 06:00" || len(warns) != 1 || warns[0].Code != "ignored" {
		t.Fatalf("loaded weekly_audit=%q warns=%+v", cfg.Jobs.WeeklyAudit, warns)
	}

	if got := ScheduleJobs([]Change{{Key: "jobs.weekly_audit", Old: "", New: "weekly sun 06:00"}}); len(got) != 0 {
		t.Fatalf("ScheduleJobs(jobs.weekly_audit) = %+v, want none", got)
	}
	if got := ScheduleJobs([]Change{{Key: nasPresenceKey}}); len(got) != 1 || got[0] != (JobTarget{Job: "backup", Target: "nas"}) {
		t.Fatalf("ScheduleJobs(nas presence) = %+v, want backup/nas only", got)
	}
}
