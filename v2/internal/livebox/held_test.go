//go:build livebox

package livebox

import (
	"testing"
	"time"

	"aam/internal/store"
)

func TestHeldWindows(t *testing.T) {
	inj := orrIST(2026, time.December, 30, 0, 0)
	day := func(n int) time.Time { return inj.AddDate(0, 0, n) }
	for _, tc := range []struct {
		target        string
		n, approve    int
		held, resolve bool
	}{
		{TargetCloud, -1, 1, false, false},
		{TargetCloud, 0, 1, true, false},
		{TargetCloud, 1, 1, true, false},
		{TargetCloud, 2, 1, false, true},
		{TargetNAS, 0, 1, true, false},
		{TargetNAS, 1, 1, false, true},
		{TargetNAS, 2, 1, false, false},
		{TargetNAS, 9, 0, true, false},
	} {
		w := ExpectHeld(tc.target, day(tc.n), inj, tc.approve)
		if w.Held != tc.held || w.Resolve != tc.resolve {
			t.Errorf("%s day %d approve %d: %+v", tc.target, tc.n, tc.approve, w)
		}
	}
}

func TestHeldMailCheck(t *testing.T) {
	at := orrIST(2026, time.December, 30, 2, 1)
	w := []HeldWindow{{Target: TargetCloud, Held: true, Raise: true, Incident: true}}
	n := store.Notification{IncidentKey: orrStrPtr("copy_only:cloud:FY26-27:AAM-DEL-01"), Kind: "ACTION", Outcome: "SENT", CreatedAt: at}
	oraWantVerdict(t, HeldMailCheck(at, w, []store.Notification{n}), Pass)
	oraWantVerdict(t, HeldMailCheck(at, w, nil), Fail)
	oraWantVerdict(t, HeldMailCheck(at, w, []store.Notification{n, n}), Fail)
}
