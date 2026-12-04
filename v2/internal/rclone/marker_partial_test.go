package rclone_test

import (
	"testing"

	"aam/internal/rclone"
)

// R1-14: a marker write cut off by a power cut leaves `.AAM_TARGET_MOUNTED.<8 hex>.partial` in the root. It is
// not content, so the root still reads as empty without a marker (the next run writes the marker again), not as
// "not empty, no marker" (AAM-DST-10). Anything else still counts.
func TestParseLsjsonRootIgnoresMarkerPartial(t *testing.T) {
	cases := []struct {
		json   string
		marker bool
		others int
	}{
		{`[{"Name":".AAM_TARGET_MOUNTED.0a1b2c3d.partial","IsDir":false}]`, false, 0},
		{`[{"Name":".AAM_TARGET_MOUNTED.0a1b2c3d.partial","IsDir":false},{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`, true, 0},
		{`[{"Name":".AAM_TARGET_MOUNTED.0a1b2c3d.partial","IsDir":true}]`, false, 1},
		{`[{"Name":"ledger.0a1b2c3d.partial","IsDir":false}]`, false, 1},
		{`[{"Name":".AAM_TARGET_MOUNTED.xyz.partial","IsDir":false}]`, false, 1},
	}
	for _, c := range cases {
		rl, err := rclone.ParseLsjsonRoot([]byte(c.json))
		if err != nil || rl.MarkerPresent != c.marker || rl.Others != c.others {
			t.Errorf("%s: got (%+v, %v), want marker=%v others=%d", c.json, rl, err, c.marker, c.others)
		}
	}
}
