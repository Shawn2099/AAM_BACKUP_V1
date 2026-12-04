//go:build sim

package scenario

import (
	"strings"
	"testing"
)

func TestSchedulesAtFollowsOperator(t *testing.T) {
	s := &Scenario{Lane: Lane{Start: "2026-12-04"}, Program: Program{Schedules: []Schedule{{Target: "nas", At: "23:00"}, {Target: "cloud", At: "23:00"}}},
		Operator: Operator{Actions: []OperatorAction{
			{Day: 10, At: "10:00", Action: "set_schedule", Params: map[string]any{"target": "nas", "schedule": "manual"}},
			{Day: 20, At: "10:00", Action: "set_schedule", Params: map[string]any{"target": "nas", "schedule": "daily 23:30"}},
		}}}
	at := func(day int, h int) string {
		return strings.Join(s.SchedulesAt(s.DayDate(day).Add(timeH(h))), ",")
	}
	if got := at(5, 12); got != "23:00,23:00" {
		t.Fatal(got)
	}
	if got := at(10, 12); got != "23:00" {
		t.Fatal(got)
	}
	if got := at(21, 0); got != "23:00,23:30" {
		t.Fatal(got)
	}
}
