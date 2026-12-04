//go:build sim && windows

package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

// F1 across a chunk boundary: the events an earlier chunk fired (or that failed) on days not yet judged go into
// state.json and come back at the resume, so the resumed day's check sees them; judged days are dropped.
func TestResumeKeepsUnjudgedEvents(t *testing.T) {
	a := &controller{fired: map[int][]string{}, notes: map[int][]string{}}
	a.fired[3] = []string{"day 3 events[1] server off"}
	a.fired[4] = []string{"day 4 events[2] clock jump", "day 4 operator[0] status"}
	a.notes[3] = []string{"day 3 events[1] server off: failed"}
	a.notes[4] = []string{"day 4 events[3] office lock_file: no file"}
	a.keepEvents(3) // day 3 judged, day 4 not

	b, err := json.Marshal(a.state)
	if err != nil {
		t.Fatal(err)
	}
	r := &controller{fired: map[int][]string{}, notes: map[int][]string{}}
	if err := json.Unmarshal(b, &r.state); err != nil {
		t.Fatal(err)
	}
	r.loadEvents()
	if !reflect.DeepEqual(r.fired, map[int][]string{4: a.fired[4]}) {
		t.Fatalf("fired after resume %v", r.fired)
	}
	if !reflect.DeepEqual(r.notes, map[int][]string{4: a.notes[4]}) {
		t.Fatalf("event errors after resume %v", r.notes)
	}
}
