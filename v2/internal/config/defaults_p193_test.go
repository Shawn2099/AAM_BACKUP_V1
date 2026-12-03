package config

import "testing"

// P193, P120: the default night is NAS 23:00 (3 h) then cloud 23:00 (7 h), queued behind the NAS; the run
// limits count from the scheduled time, so neither reaches past 06:00 (P57). Equal schedules are by design
// and give no overlap warning.
func TestDefaultScheduleP193(t *testing.T) {
	c := Default()
	n := defaultNAS()
	if c.Cloud.Schedule != "daily 23:00" || n.Schedule != "daily 23:00" {
		t.Fatalf("schedules cloud %q nas %q, want daily 23:00 both", c.Cloud.Schedule, n.Schedule)
	}
	if c.Cloud.MaxHours != 7 || n.MaxHours != 3 {
		t.Fatalf("budgets cloud %d nas %d, want 7 and 3", c.Cloud.MaxHours, n.MaxHours)
	}
	if 23+c.Cloud.MaxHours > 24+6 || 23+n.MaxHours > 24+6 {
		t.Fatal("a default budget runs past 06:00")
	}
	c2 := validTestConfig()
	c2.Cloud.Schedule = c.Cloud.Schedule
	n.Path = `\\nas\backup`
	c2.NAS = &n
	for _, p := range Validate(c2, Env{}) {
		if p.Code == "schedule_overlap" {
			t.Fatalf("unexpected overlap warning for the default schedule: %+v", p)
		}
	}
}
