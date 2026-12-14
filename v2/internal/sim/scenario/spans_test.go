//go:build sim

package scenario

import (
	"testing"
	"time"
)

func TestSpans(t *testing.T) {
	s, err := Parse([]byte(lintLane + `
[[events]]
day = 1
at = "16:00"
actor = "server"
event = "off"
params = { hours = 20.0 }

[[events]]
day = 2
at = "05:58"
actor = "server"
event = "on"
deliberate = true

[[events]]
day = 1
at = "22:50"
actor = "nettime"
event = "wrong"
params = { by = '+1d', hours = 0.75 }

[[events]]
day = 2
at = "12:00"
actor = "clock"
event = "jump"

[[events]]
day = 2
at = "13:00"
actor = "clock"
event = "fix"
`))
	if err != nil {
		t.Fatal(err)
	}
	d := func(n, h, m int) time.Time {
		return s.DayDate(n).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	off := s.ServerOffSpans()
	if len(off) != 1 || !off[0].From.Equal(d(1, 16, 0)) || !off[0].To.Equal(d(2, 5, 58)) {
		t.Fatalf("server off spans %+v (cut at the server on)", off)
	}
	cl := s.ClockSpans()
	if len(cl) != 2 {
		t.Fatalf("clock spans %+v", cl)
	}
	for _, sp := range cl {
		switch sp.What {
		case "nettime wrong":
			if !sp.From.Equal(d(1, 22, 50)) || !sp.To.Equal(d(1, 23, 35)) {
				t.Errorf("nettime span %+v", sp)
			}
		case "clock jump":
			if !sp.From.Equal(d(2, 12, 0)) || !sp.To.Equal(d(2, 13, 0)) {
				t.Errorf("clock span %+v", sp)
			}
		default:
			t.Errorf("span %+v", sp)
		}
	}
}
