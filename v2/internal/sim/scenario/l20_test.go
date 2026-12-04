//go:build sim

package scenario

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"aam/internal/core/faults"
)

// TestL20Calendar checks the two-year lane's file beyond Validate: every expected mail label and status code
// is a real fault code (a typo would give hundreds of false DAY DIFF rows), every event on the real NAS is one
// the harness plays there, no event is "not available", and stage 1 (days 1-14) carries the mix the owner
// asked for.
func TestL20Calendar(t *testing.T) {
	s, err := Load(filepath.Join("..", "scenarios", "L20_two_year_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for _, f := range faults.All() {
		codes[f.Code] = true
	}
	codeRe := regexp.MustCompile(`AAM-[A-Z]+-[0-9]{2}`)
	for i, x := range s.Expectations {
		if x.Day < 2 || x.Day > s.Lane.Days+1 {
			t.Errorf("expectations[%d]: day %d outside 2..%d", i, x.Day, s.Lane.Days+1)
		}
		for _, m := range x.Mails {
			l := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(m, "~"), "-"), "RESOLVED:")
			switch {
			case l == "?", l == "report:weekly", l == "report:monthly":
			case codeRe.MatchString(l) && codes[l]:
			default:
				t.Errorf("expectations[%d]: mail label %q is not a fault code or report", i, m)
			}
		}
		for tg, st := range x.Statuses {
			if codeRe.MatchString(st) && !codes[st] {
				t.Errorf("expectations[%d].%s: %q is not a fault code", i, tg, st)
			}
		}
	}
	if na := s.NotImplemented(); len(na) > 0 && !(len(na) == 1 && strings.HasPrefix(na[0], "expectations")) {
		t.Errorf("events not available: %v", na)
	}
	stage1 := map[string]bool{}
	for _, e := range s.Events {
		if e.Actor == "nas" && e.Event != "unreachable" && e.Event != "damage" {
			t.Errorf("day %d: nas %s is not played on the real share", e.Day, e.Event)
		}
		if e.Day >= 1 && e.Day <= 14 {
			stage1[e.Actor+" "+e.Event] = true
		}
	}
	for _, want := range []string{"server power_cut", "mail down", "nas unreachable", "office deny_file", "office mass_delete", "clock jump", "nettime wrong", "server internet_down", "cloud object_changed"} {
		if !stage1[want] {
			t.Errorf("stage 1 (days 1-14) has no %s", want)
		}
	}
}
