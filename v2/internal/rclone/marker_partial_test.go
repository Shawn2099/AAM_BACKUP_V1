package rclone_test

import (
	"testing"

	"aam/internal/core/guard"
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

// Pins current behaviour: a root holding only an empty `_versions` folder and no marker counts as populated, so
// the target guard blocks it with AAM-DST-10 (T7). Real installs never pre-create _versions before the marker.
func TestRootWithOnlyVersionsFolderIsPopulatedNoMarker(t *testing.T) {
	rl, err := rclone.ParseLsjsonRoot([]byte(`[{"Name":"_versions","IsDir":true}]`))
	if err != nil || rl.MarkerPresent || rl.Others != 1 {
		t.Fatalf("got (%+v, %v), want no marker and 1 other", rl, err)
	}
	v, _ := guard.TargetGuard(guard.TargetFacts{MarkerPresent: rl.MarkerPresent, RootEmpty: rl.Others == 0})
	if v.Verdict != "BLOCK" || v.Code != "AAM-DST-10" {
		t.Fatalf("got %+v, want BLOCK AAM-DST-10", v)
	}
}
