//go:build sim && windows

package main

import (
	"testing"
	"time"

	"aam/internal/sim/journal"
)

func TestLabColdLogin(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 21, 30, 0, 0, time.UTC)
	note := func(actor, text string, at time.Duration) journal.Rec {
		return journal.Rec{Op: journal.OpNote, Actor: actor, Note: text, T: t0.Add(at)}
	}
	lab := note("nas", labColdLoginNote+" at power-on (warm-up ok in 15s); a NAS login failure (Win32 86) this night is the lab's", time.Minute)
	refused := []string{"FY26-27 FAILED AAM-NAS-03 login"}
	from, to := t0, t0.Add(30*time.Minute)
	cases := []struct {
		name   string
		target string
		st     []string
		recs   []journal.Rec
		want   bool
	}{
		{"cold address and refused login", "nas", refused, []journal.Rec{lab}, true},
		{"refused login but the address was ready", "nas", refused, nil, false},
		{"cold address but the run did not fail on the login", "nas", []string{"FY26-27 FAILED AAM-NAS-01 port_closed"}, []journal.Rec{lab}, false},
		{"cold address, run succeeded", "nas", []string{"FY26-27 SUCCESS - -"}, []journal.Rec{lab}, false},
		{"cloud is never the stand-in's", "cloud", refused, []journal.Rec{lab}, false},
		{"note from another night", "nas", refused, []journal.Rec{note("nas", lab.Note, -24*time.Hour)}, false},
		{"note of another actor", "nas", refused, []journal.Rec{note("server", lab.Note, time.Minute)}, false},
	}
	for _, c := range cases {
		if got := labColdLogin(c.target, c.st, c.recs, from, to); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
