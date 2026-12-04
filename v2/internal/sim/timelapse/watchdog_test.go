//go:build sim

package timelapse

import (
	"strings"
	"testing"
	"time"
)

// TestPassCadence: the harness's watchdog pass rule (H3). The 07:00 pass runs only once a heartbeat newer than
// both 07:00 and the last skip exists (else the watchdog reads a heartbeat left stale by the skip and raises a
// false AAM-SYS-03); none runs while the server is off; a pass after the schedule point keeps the previous pass
// after the due time, so a single missed night is not read as "server off" (P226 c).
func TestPassCadence(t *testing.T) {
	night := lab(23, 0)
	morning := lab(7, 0).AddDate(0, 0, 1)
	wanted := []Point{{At: night, What: "schedule 23:00"}, {At: morning, What: "morning check 07:00"}}
	every := 10 * time.Minute
	cases := []struct {
		name string
		f    PassFacts
		run  bool
		wait bool
		why  string
	}{
		{"07:00 with a fresh heartbeat: pass", PassFacts{LabNow: morning.Add(40 * time.Second), LastPass: night.Add(time.Minute),
			Arrived: morning.Add(-65 * time.Second), Heartbeat: morning.Add(30 * time.Second)}, true, false, "after morning"},
		{"07:00 right after a skip, heartbeat older than the skip: wait", PassFacts{LabNow: morning.Add(5 * time.Second), LastPass: night.Add(time.Minute),
			Arrived: morning.Add(-65 * time.Second), Heartbeat: night.Add(20 * time.Minute)}, false, true, "after morning"},
		{"07:00 heartbeat after the skip but before 07:00: wait", PassFacts{LabNow: morning.Add(5 * time.Second), LastPass: night.Add(time.Minute),
			Arrived: morning.Add(-65 * time.Second), Heartbeat: morning.Add(-10 * time.Second)}, false, true, "after morning"},
		{"07:00 while the server is off: no pass", PassFacts{LabNow: morning.Add(time.Minute), LastPass: night.Add(-2 * time.Hour),
			Arrived: morning.Add(-65 * time.Second), Heartbeat: morning.Add(30 * time.Second), ServerOff: true}, false, false, "server off"},
		{"after the schedule point once the tick saw it", PassFacts{LabNow: night.Add(40 * time.Second), LastPass: night.Add(-8 * time.Hour),
			Arrived: night.Add(-65 * time.Second), Heartbeat: night.Add(25 * time.Second)}, true, false, "after schedule"},
		{"already passed after 07:00: nothing", PassFacts{LabNow: morning.Add(3 * time.Minute), LastPass: morning.Add(time.Minute),
			Arrived: morning.Add(-65 * time.Second), Heartbeat: morning.Add(2 * time.Minute)}, false, false, "nothing"},
		{"cadence at real speed: every 10 minutes after the last pass", PassFacts{LabNow: night.Add(12 * time.Minute), LastPass: night.Add(time.Minute),
			Arrived: night.Add(-65 * time.Second), Heartbeat: night.Add(11*time.Minute + 30*time.Second), Every: every}, true, false, "every"},
		{"cadence restarts after a skip: no pass right after it", PassFacts{LabNow: lab(4, 59).AddDate(0, 0, 1), LastPass: night.Add(30 * time.Minute),
			Arrived: lab(4, 58).AddDate(0, 0, 1), Heartbeat: labs(4, 58, 30).AddDate(0, 0, 1), Every: every}, false, false, "nothing"},
		{"frozen program (hang): no heartbeat for Settle at real speed, pass anyway", PassFacts{LabNow: night.Add(33 * time.Minute), LastPass: night.Add(20 * time.Minute),
			Arrived: night.Add(-65 * time.Second), Heartbeat: night.Add(10 * time.Minute), Every: every}, true, false, "the program is not ticking"},
		{"no pass yet in the chunk: the newest wanted time is served", PassFacts{LabNow: morning.Add(2 * time.Minute), Arrived: morning.Add(-time.Minute),
			Heartbeat: morning.Add(time.Minute)}, true, false, "after morning"},
	}
	for _, c := range cases {
		c.f.Wanted = wanted
		d := NextPass(c.f)
		if d.Run != c.run || d.Wait != c.wait || !strings.Contains(d.Why, c.why) {
			t.Errorf("%s: got %+v", c.name, d)
		}
	}
}
