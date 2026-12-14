//go:build sim

package scenario

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
	"aam/internal/watchdog"
)

// productTimers builds the lint's timers from the product's own tables: the light jobs of sched.Jobs() (with
// the default settings) and the watchdog's morning hour; the lane gives its schedules and window end.
func productTimers(s *Scenario) func(from, to time.Time) []Timer {
	cfg := config.Default()
	spec := func(from, to time.Time) []Timer {
		var out []Timer
		for _, j := range sched.Jobs() {
			if j.Worker != "light" || !j.Enabled(&cfg) {
				continue
			}
			sp, err := schedule.Parse(j.Spec(&cfg))
			if err != nil {
				continue
			}
			for at := schedule.Next(sp, from.Add(-time.Second)); !at.IsZero() && at.Before(to); at = schedule.Next(sp, at) {
				if !at.Before(from) {
					out = append(out, Timer{At: at, What: j.Job + " " + j.Spec(&cfg)})
				}
			}
		}
		return out
	}
	return s.ProgramTimers(map[string]string{"watchdog morning check": fmt.Sprintf("%02d:00", watchdog.MorningHour)}, spec)
}

// lintLane starts on Monday 30 November 2026, so day 2 is the 1st (monthly report at 08:00).
const lintLane = `
[lane]
name = "t"
seed = 1
start = "2026-11-30"
days = 3
time = "lapse"
[program]
mode = "whole"
schedules = [{ target = "nas", at = "23:00" }]
window = { start = "23:00", end = "06:00" }
[data]
size = "demo"
[staff]
count = 2
actions_per_hour = 3
`

func TestTimerLint(t *testing.T) {
	cases := []struct {
		name   string
		events string
		want   []string
	}{
		{"internet up at 08:00 on the 1st (monthly report)", `[[events]]
day = 1
at = "22:00"
actor = "server"
event = "internet_down"
params = { hours = 10.0 }`, []string{"server internet_down ends", "monthly_report"}},
		{"update restart one minute into the window", `[[events]]
day = 1
at = "23:01"
actor = "server"
event = "update_restart"`, []string{"server update_restart starts", "schedule 23:00"}},
		{"the same, marked deliberate", `[[events]]
day = 1
at = "23:01"
actor = "server"
event = "update_restart"
deliberate = true`, nil},
		{"server on two minutes before the 06:00 stop", `[[events]]
day = 2
at = "05:58"
actor = "server"
event = "on"`, []string{"server on starts", "night window end"}},
		{"internet down at 06:58 (watchdog 07:00)", `[[events]]
day = 2
at = "06:58"
actor = "server"
event = "internet_down"
params = { hours = 1.0 }`, []string{"watchdog morning check"}},
		{"clear of every timer", `[[events]]
day = 1
at = "12:00"
actor = "clock"
event = "jump"`, nil},
	}
	for _, c := range cases {
		s, err := Parse([]byte(lintLane + c.events + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var got []string
		for _, x := range s.TimerClashes(productTimers(s)) {
			got = append(got, x.String())
		}
		if len(c.want) == 0 {
			if len(got) != 0 {
				t.Errorf("%s: clashes %v", c.name, got)
			}
			continue
		}
		j := strings.Join(got, "\n")
		for _, w := range c.want {
			if !strings.Contains(j, w) {
				t.Errorf("%s: %q not in %v", c.name, w, got)
			}
		}
	}
}

// TestL20TimerLint runs the lint over the two-year lane: no event boundary within two minutes of a program
// timer, except events marked deliberate in tools/harness/l20_calendar.py.
func TestL20TimerLint(t *testing.T) {
	for _, name := range L20Files {
		s, err := Load(filepath.Join("..", "scenarios", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range s.TimerClashes(productTimers(s)) {
			t.Errorf("%s: %s (%s)", name, c, s.Events[c.Event].At)
		}
	}
}
