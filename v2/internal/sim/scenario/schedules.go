//go:build sim

package scenario

import (
	"sort"
	"strings"
	"time"
)

// SchedulesAt returns the daily start times ("HH:MM") of the program's destinations at lab time t: the
// lane's [program] schedules, changed by every operator set_schedule action due at or before t ("daily
// HH:MM" sets the time, "manual" and "off" remove the destination's daily start). The time-lapse runs at
// real speed around these points (a schedule the operator changed is followed).
func (s *Scenario) SchedulesAt(t time.Time) []string {
	cur := map[string]string{}
	for _, x := range s.Program.Schedules {
		cur[x.Target] = x.At
	}
	type change struct {
		at            time.Time
		target, value string
	}
	var cs []change
	for _, a := range s.Operator.Actions {
		if a.Action != "set_schedule" {
			continue
		}
		at := s.DayDate(a.Day).Add(9*time.Hour + 45*time.Minute)
		if a.At != "" {
			if m, err := ParseHHMM(a.At); err == nil {
				at = s.DayDate(a.Day).Add(time.Duration(m) * time.Minute)
			}
		}
		tg, _ := a.Params["target"].(string)
		v, _ := a.Params["schedule"].(string)
		if tg == "" {
			tg = "nas"
		}
		cs = append(cs, change{at, tg, v})
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].at.Before(cs[j].at) })
	for _, c := range cs {
		if c.at.After(t) {
			break
		}
		f := strings.Fields(c.value)
		switch {
		case len(f) == 2 && f[0] == "daily":
			cur[c.target] = f[1]
		default:
			delete(cur, c.target) // manual, off, or a weekly/monthly schedule (no daily point)
		}
	}
	var out []string
	for _, v := range cur {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
