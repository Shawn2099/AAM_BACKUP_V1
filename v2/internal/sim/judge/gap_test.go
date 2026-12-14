//go:build sim

package judge

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestGapCounter(t *testing.T) {
	type night struct {
		in      NightInput
		wantErr string // substring, "" for none
		wantN   int
	}
	steps := func(ns ...night) []night { return ns }
	miss := func(day int) NightInput { return NightInput{Day: day} }
	match := func(day int) NightInput { return NightInput{Day: day, FullMatch: true} }
	for _, c := range []struct {
		name string
		ns   []night
	}{
		{"two gaps then a match are fine", steps(
			night{miss(1), "", 1}, night{miss(2), "", 2}, night{match(3), "", 0})},
		{"a third gap in a row fails", steps(
			night{miss(1), "", 1}, night{miss(2), "", 2}, night{miss(3), "3 judged runs", 3})},
		{"it stays failing until a match, then recovers to 0", steps(
			night{miss(1), "", 1}, night{miss(2), "", 2}, night{miss(3), "gap", 3}, night{miss(4), "gap", 4}, night{match(5), "", 0}, night{miss(6), "", 1})},
		{"a down destination is not counted, however long", steps(
			night{NightInput{Day: 1, DestDown: true}, "", 0}, night{NightInput{Day: 2, DestDown: true}, "", 0},
			night{NightInput{Day: 3, DestDown: true}, "", 0}, night{NightInput{Day: 4, DestDown: true}, "", 0},
			night{match(5), "", 0})},
		{"after the destination returns the allowance starts afresh and a match heals", steps(
			night{NightInput{Day: 1, DestDown: true}, "", 0}, night{NightInput{Day: 2, DestDown: true}, "", 0},
			night{NightInput{Day: 3, DestDown: true}, "", 0}, night{miss(4), "", 1}, night{match(5), "", 0})},
		{"a down destination does not hide gaps before it", steps(
			night{miss(1), "", 1}, night{miss(2), "", 2}, night{NightInput{Day: 3, DestDown: true}, "", 2}, night{miss(4), "gap", 3})},
		{"the check night must heal a destination that is up", steps(
			night{miss(1), "", 1}, night{NightInput{Day: 2, CheckNight: true}, "weekly check", 2})},
		{"the check night with a match is fine", steps(
			night{miss(1), "", 1}, night{NightInput{Day: 2, CheckNight: true, FullMatch: true}, "", 0})},
		{"a check night with the destination down is not blamed", steps(
			night{NightInput{Day: 1, CheckNight: true, DestDown: true}, "", 0})},
	} {
		t.Run(c.name, func(t *testing.T) {
			var g Gap
			for i, n := range c.ns {
				got := g.Observe(n.in)
				if (n.wantErr == "") != (got == "") || !strings.Contains(got, n.wantErr) {
					t.Fatalf("night %d: problem %q, want %q", i+1, got, n.wantErr)
				}
				if g.Nights != n.wantN {
					t.Fatalf("night %d: counter %d, want %d", i+1, g.Nights, n.wantN)
				}
			}
		})
	}
}

func TestGapFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "gap.json")
	g, err := LoadGap(p)
	if err != nil || g.Nights != 0 {
		t.Fatalf("%v %+v", err, g)
	}
	g.Observe(NightInput{Day: 3})
	g.Observe(NightInput{Day: 4})
	if err := g.Save(p); err != nil {
		t.Fatal(err)
	}
	h, err := LoadGap(p)
	if err != nil || h.Nights != 2 {
		t.Fatalf("%v %+v", err, h)
	}
	if h.Observe(NightInput{Day: 5}) == "" {
		t.Fatal("the counter did not survive the file")
	}
}

func TestGapSameNightTwice(t *testing.T) {
	var g Gap
	g.Observe(NightInput{Day: 1})
	g.Observe(NightInput{Day: 2})
	p := g.Observe(NightInput{Day: 3})
	if p == "" || g.Nights != 3 {
		t.Fatalf("%q %d", p, g.Nights)
	}
	if again := g.Observe(NightInput{Day: 3}); again != p || g.Nights != 3 {
		t.Fatalf("judging night 3 again: %q, counter %d", again, g.Nights)
	}
}
