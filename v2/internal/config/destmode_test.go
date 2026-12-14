package config

import (
	"testing"

	"aam/internal/core/schedule"
)

// P165: "manual" and "off" are valid schedule settings for both destinations, and DestMode reads them.
func TestDestModeManualAndOff(t *testing.T) {
	for _, cloud := range []string{"daily 18:00", "manual", "off"} {
		for _, nas := range []string{"daily 01:00", "manual", "off"} {
			c := validTestConfig()
			c.Cloud.Schedule = cloud
			n := defaultNAS()
			n.Path = `\\nas\backup`
			n.Schedule = nas
			c.NAS = &n
			for _, p := range Validate(c, Env{}) {
				if p.Severity == SevError {
					t.Fatalf("cloud %q nas %q: unexpected error %+v", cloud, nas, p)
				}
			}
			if m, ok := c.DestMode("cloud"); !ok || m != schedule.DestModeOf(cloud) {
				t.Fatalf("DestMode(cloud) = %q %v for %q", m, ok, cloud)
			}
			if m, ok := c.DestMode("nas"); !ok || m != schedule.DestModeOf(nas) {
				t.Fatalf("DestMode(nas) = %q %v for %q", m, ok, nas)
			}
			if got, want := c.DestRuns("nas"), nas != "off"; got != want {
				t.Fatalf("DestRuns(nas) = %v for %q", got, nas)
			}
			if got, want := c.DestScheduled("cloud"), cloud == "daily 18:00"; got != want {
				t.Fatalf("DestScheduled(cloud) = %v for %q", got, cloud)
			}
		}
	}

	c := validTestConfig()
	if _, ok := c.DestMode("nas"); ok || c.DestRuns("nas") {
		t.Fatal("a NAS that is not configured has no mode and does not run")
	}
	if _, ok := c.DestMode("other"); ok {
		t.Fatal("unknown target has no mode")
	}
	var nilCfg *Config
	if nilCfg.DestRuns("cloud") {
		t.Fatal("nil config does not run")
	}

	// Words are exact: anything else is still a schedule and still validated.
	c.Cloud.Schedule = "Off"
	bad := false
	for _, p := range Validate(c, Env{}) {
		if p.Severity == SevError && p.Key == "cloud.schedule" {
			bad = true
		}
	}
	if !bad {
		t.Fatal(`"Off" must be rejected`)
	}
}
