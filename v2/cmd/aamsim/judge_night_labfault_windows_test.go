//go:build sim && windows

package main

import (
	"testing"
	"time"

	"aam/internal/sim/journal"
	"aam/internal/sim/labdb"
	"aam/internal/sim/naswarm"
)

func TestLabColdLogin(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 21, 30, 0, 0, time.UTC)
	rec := func(actor, text string, at time.Duration) journal.Rec {
		return journal.Rec{Op: journal.OpNote, Actor: actor, Note: text, T: t0.Add(at)}
	}
	// The actor writes the note after its warm-up; the product's row starts at the wake packet, before it.
	lab := rec("nas", labColdLoginNote+" at power-on (warm-up ok in 15s)", 80*time.Second)
	row := func(fy, status, fault string, start, end time.Duration) labdb.RowTiming {
		return labdb.RowTiming{FY: fy, Job: "backup", Target: "nas", Status: status, Fault: fault, Started: t0.Add(start), Ended: t0.Add(end), OK: true}
	}
	refused := row("FY26-27", "FAILED", "AAM-NAS-03", 20*time.Second, 70*time.Second)
	good := row("FY27-28", "SUCCESS", "", 90*time.Second, 5*time.Minute)
	cases := []struct {
		name   string
		target string
		rows   []labdb.RowTiming
		recs   []journal.Rec
		want   bool
	}{
		{"cold address and refused login", "nas", []labdb.RowTiming{refused}, []journal.Rec{lab}, true},
		{"refused, the other pass good", "nas", []labdb.RowTiming{refused, good}, []journal.Rec{lab}, true},
		{"refused login but the address was ready", "nas", []labdb.RowTiming{refused}, nil, false},
		{"run did not fail on the login", "nas", []labdb.RowTiming{row("FY26-27", "FAILED", "AAM-NAS-01", 20*time.Second, 70*time.Second)}, []journal.Rec{lab}, false},
		{"run succeeded", "nas", []labdb.RowTiming{good}, []journal.Rec{lab}, false},
		{"a real failure beside the refused login", "nas", []labdb.RowTiming{refused, row("FY27-28", "FAILED", "AAM-NAS-01", 90*time.Second, 2*time.Minute)}, []journal.Rec{lab}, false},
		{"a refusal long after the note (a rerun, not the cold address)", "nas", []labdb.RowTiming{refused, row("FY26-27", "FAILED", "AAM-NAS-03", naswarm.DefaultLimit+10*time.Minute, naswarm.DefaultLimit+11*time.Minute)}, []journal.Rec{lab}, false},
		{"a refusal before the cold period", "nas", []labdb.RowTiming{row("FY26-27", "FAILED", "AAM-NAS-03", -2*time.Hour, -2*time.Hour+time.Minute)}, []journal.Rec{lab}, false},
		{"cloud is never the stand-in's", "cloud", []labdb.RowTiming{refused}, []journal.Rec{lab}, false},
		{"note of another actor", "nas", []labdb.RowTiming{refused}, []journal.Rec{rec("server", lab.Note, 80*time.Second)}, false},
	}
	for _, c := range cases {
		if got := labColdLogin(c.target, c.rows, c.recs); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLabStreak(t *testing.T) {
	var s labStreak
	if !s.decide(3) {
		t.Fatal("first lab night must be taken as lab")
	}
	if !s.decide(3) {
		t.Fatal("the same night asked again must give the same answer")
	}
	if s.decide(4) {
		t.Fatal("a second lab night in a row must be a difference")
	}
	if s.decide(5) {
		t.Fatal("a third in a row must stay a difference")
	}
	if !s.decide(7) {
		t.Fatal("a lab night after a gap is lab again")
	}
}
