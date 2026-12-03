package config

import (
	"strings"
	"testing"
)

func validTestConfig() *Config {
	c := Default()
	c.SchemaVersion = 1
	c.FirmName = "Acme CA"
	c.Source = Source{Mode: "fy", Path: `D:\Clients`}
	c.Cloud.Bucket = "acme-backups"
	c.Notifications.SMTPUsername = "aam@example.com"
	c.Notifications.Sender = "aam@example.com"
	c.Notifications.Alerts = []string{"alerts@example.com"}
	return &c
}

func TestCFG025_029_032_040_042_M1Validation(t *testing.T) {
	// Valid defaults -> 0 errors, 0 overlap warnings
	c := validTestConfig()
	probs := Validate(c, Env{})
	if len(probs) != 0 {
		t.Fatalf("expected 0 problems for valid defaults, got %+v", probs)
	}

	// Schedule overlap warning (cloud 23:00/7 vs nas 21:00/3)
	c2 := validTestConfig()
	n := defaultNAS()
	n.Path = `\\nas\backup`
	n.Schedule = "daily 21:00"
	c2.NAS = &n
	probs2 := Validate(c2, Env{})
	foundOverlap := false
	for _, p := range probs2 {
		if p.Severity == SevWarning && p.Code == "schedule_overlap" {
			foundOverlap = true
		}
	}
	if !foundOverlap {
		t.Fatalf("expected schedule_overlap warning, got %+v", probs2)
	}

	// Sender != smtp_username (CFG-031)
	c3 := validTestConfig()
	c3.Notifications.Sender = "other@example.com"
	probs3 := Validate(c3, Env{})
	if len(probs3) == 0 || !strings.Contains(probs3[0].Msg, "sender must equal smtp_username") {
		t.Fatalf("expected sender mismatch error, got %+v", probs3)
	}

	// Both alerts and reports empty (CFG-032)
	c4 := validTestConfig()
	c4.Notifications.Alerts = nil
	c4.Notifications.Reports = nil
	probs4 := Validate(c4, Env{})
	if len(probs4) == 0 || probs4[0].Key != "notifications.alerts" {
		t.Fatalf("expected alerts/reports empty error, got %+v", probs4)
	}

	// healthcheck_url rejects http:// (CFG-040)
	c5 := validTestConfig()
	c5.Notifications.HealthcheckURL = "http://hc-ping.com/abc"
	probs5 := Validate(c5, Env{})
	if len(probs5) == 0 || probs5[0].Key != "notifications.healthcheck_url" {
		t.Fatalf("expected healthcheck_url error, got %+v", probs5)
	}
}
