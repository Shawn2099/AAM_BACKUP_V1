package verify_test

import (
	"testing"

	"aam/internal/core/verify"
)

// TestVER019_DailyPrecheckTable walks every row of the 13 s6.2 precheck table.
// Kind names follow the spec table ("cloud", "nas"). The runtime kinds the runner really passes
// (Target.Kind(): "gcs" for the cloud target, "smb" for the NAS target) are covered separately below.
func TestVER019_DailyPrecheckTable(t *testing.T) {
	zero := int64(0)
	some := int64(3)

	failCHK02 := &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	passNothing := &verify.DailyVerdict{Pass: true}

	cases := []struct {
		name        string
		kind        string
		copied      int
		transfers   *int64
		wantRun     bool
		wantSkipped string
		wantVerdict *verify.DailyVerdict
	}{
		{"cloud 0 nil", "cloud", 0, nil, true, "", nil},
		{"cloud 0 zero", "cloud", 0, &zero, true, "", nil},
		{"cloud 0 positive", "cloud", 0, &some, true, "", nil},
		{"cloud 5 nil", "cloud", 5, nil, true, "", nil},
		{"nas 0 nil", "nas", 0, nil, false, "nothing_copied", passNothing},
		{"nas 0 zero", "nas", 0, &zero, false, "nothing_copied", passNothing},
		{"nas 0 positive", "nas", 0, &some, false, "", failCHK02},
		{"nas 5 nil", "nas", 5, nil, true, "", nil},
		{"nas 5 zero", "nas", 5, &zero, true, "", nil},
		{"nas 5 positive", "nas", 5, &some, true, "", nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run, skipped, v := verify.DailyPrecheck(c.kind, c.copied, c.transfers)
			checkPrecheck(t, run, skipped, v, c.wantRun, c.wantSkipped, c.wantVerdict)
		})
	}
}

// TestVER019_DailyPrecheckRuntimeKinds checks the kind strings the runner actually passes.
// Target.Kind() returns "gcs" for the cloud target, so it must behave like the spec's "cloud" row.
func TestVER019_DailyPrecheckRuntimeKinds(t *testing.T) {
	zero := int64(0)
	some := int64(3)

	failCHK02 := &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: "AAM-CHK-02"}
	passNothing := &verify.DailyVerdict{Pass: true}

	t.Run("gcs 0 nil runs as cloud", func(t *testing.T) {
		run, skipped, v := verify.DailyPrecheck("gcs", 0, nil)
		checkPrecheck(t, run, skipped, v, true, "", nil)
	})
	t.Run("gcs 0 zero runs as cloud", func(t *testing.T) {
		run, skipped, v := verify.DailyPrecheck("gcs", 0, &zero)
		checkPrecheck(t, run, skipped, v, true, "", nil)
	})
	t.Run("gcs 0 positive runs as cloud", func(t *testing.T) {
		run, skipped, v := verify.DailyPrecheck("gcs", 0, &some)
		checkPrecheck(t, run, skipped, v, true, "", nil)
	})
	t.Run("smb 0 nil skips as nas", func(t *testing.T) {
		run, skipped, v := verify.DailyPrecheck("smb", 0, nil)
		checkPrecheck(t, run, skipped, v, false, "nothing_copied", passNothing)
	})
	t.Run("smb 0 positive could_not_check as nas", func(t *testing.T) {
		run, skipped, v := verify.DailyPrecheck("smb", 0, &some)
		checkPrecheck(t, run, skipped, v, false, "", failCHK02)
	})
}

func checkPrecheck(t *testing.T, run bool, skipped string, v *verify.DailyVerdict, wantRun bool, wantSkipped string, wantVerdict *verify.DailyVerdict) {
	t.Helper()
	if run != wantRun {
		t.Fatalf("run = %v, want %v", run, wantRun)
	}
	if skipped != wantSkipped {
		t.Fatalf("skipped = %q, want %q", skipped, wantSkipped)
	}
	switch {
	case wantVerdict == nil && v != nil:
		t.Fatalf("verdict = %+v, want nil", *v)
	case wantVerdict != nil && v == nil:
		t.Fatalf("verdict = nil, want %+v", *wantVerdict)
	case wantVerdict != nil && *v != *wantVerdict:
		t.Fatalf("verdict = %+v, want %+v", *v, *wantVerdict)
	}
}
