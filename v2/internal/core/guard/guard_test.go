package guard_test

import (
	"math"
	"math/big"
	"math/rand"
	"strings"
	"testing"
	"time"

	"aam/internal/core/guard"
)

func TestGRD001_012_TargetGuard(t *testing.T) {
	t.Run("GRD-001 local wins over everything", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			DestIsLocal: true,
			Adopt:       &guard.AdoptDecision{ID: 7, Action: "write"},
		})
		if v.Guard != "TARGET" || v.Verdict != "BLOCK" || v.Code != "AAM-DST-07" {
			t.Fatalf("verdict = %+v", v)
		}
		if act.Kind != "" || act.DecisionID != 0 || act.CancelDecision != 0 {
			t.Fatalf("action = %+v", act)
		}
	})

	t.Run("GRD-002 decision write on populated root", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: false,
			RootEmpty:     false,
			Adopt:         &guard.AdoptDecision{ID: 11, Action: "write"},
		})
		if v.Verdict != "ADOPTED" || act.Kind != "write" || act.SetBaseline || act.DecisionID != 11 {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-003 decision write on empty root", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: false,
			RootEmpty:     true,
			Adopt:         &guard.AdoptDecision{ID: 12, Action: "write"},
		})
		if v.Verdict != "ADOPTED" || act.Kind != "write" || !act.SetBaseline || act.DecisionID != 12 {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-004 decision read matching", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "aaa-111",
			Adopt:         &guard.AdoptDecision{ID: 13, Action: "read", SeenMarkerID: "AAA-111"},
		})
		if v.Verdict != "ADOPTED" || act.Kind != "read" || act.AdoptID != "aaa-111" || act.DecisionID != 13 {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-005 decision read marker changed", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "yyy",
			AdoptedID:     "zzz",
			Adopt:         &guard.AdoptDecision{ID: 14, Action: "read", SeenMarkerID: "xxx"},
		})
		if v.Verdict != "BLOCK" || v.Code != "AAM-DST-08" || act.CancelDecision != 14 {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-006 decision write but marker now present", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "xxx",
			AdoptedID:     "xxx",
			Adopt:         &guard.AdoptDecision{ID: 15, Action: "write"},
		})
		if v.Verdict != "PASS" || act.CancelDecision != 15 {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-007b unflagged empty or missing root blocks DST-09", func(t *testing.T) {
		for _, missing := range []bool{false, true} {
			v, act := guard.TargetGuard(guard.TargetFacts{
				MarkerPresent: false,
				RootEmpty:     !missing,
				RootMissing:   missing,
				FirstRun:      false,
			})
			if v.Verdict != "BLOCK" || v.Code != "AAM-DST-09" || act.Kind != "" {
				t.Fatalf("missing=%v: got v=%+v act=%+v", missing, v, act)
			}
		}
	})

	t.Run("GRD-007 first-ever empty target with FirstRun", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: false,
			RootEmpty:     true,
			FirstRun:      true,
		})
		if v.Verdict != "ADOPTED" || act.Kind != "write" || !act.SetBaseline || !act.ClearFirstRun {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-008 T6 empty root with adoptedID", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: false,
			RootEmpty:     true,
			AdoptedID:     "abc",
			FirstRun:      true,
		})
		if v.Verdict != "BLOCK" || v.Code != "AAM-DST-09" || act.Kind != "" {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-009 T7 populated root without marker", func(t *testing.T) {
		for _, adopted := range []string{"", "abc"} {
			v, _ := guard.TargetGuard(guard.TargetFacts{
				MarkerPresent: false,
				RootEmpty:     false,
				AdoptedID:     adopted,
			})
			if v.Verdict != "BLOCK" || v.Code != "AAM-DST-10" {
				t.Fatalf("adopted=%q: got v=%+v", adopted, v)
			}
		}
	})

	t.Run("GRD-010 T8 present marker with empty adoptedID", func(t *testing.T) {
		v, act := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "xxx",
		})
		if v.Verdict != "ADOPTED" || act.Kind != "read" || act.AdoptID != "xxx" || act.SetBaseline {
			t.Fatalf("got v=%+v act=%+v", v, act)
		}
	})

	t.Run("GRD-011 T9 marker mismatch", func(t *testing.T) {
		v, _ := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "xxx",
			AdoptedID:     "yyy",
		})
		if v.Verdict != "BLOCK" || v.Code != "AAM-DST-08" {
			t.Fatalf("got v=%+v", v)
		}
	})

	t.Run("GRD-012 T10 case-insensitive id", func(t *testing.T) {
		v, _ := guard.TargetGuard(guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "ABC-DEF",
			AdoptedID:     "abc-def",
		})
		if v.Verdict != "PASS" {
			t.Fatalf("got v=%+v", v)
		}
	})
}

func TestGRD013_TargetGuardTruthTable(t *testing.T) {
	adoptChoices := []*guard.AdoptDecision{
		nil,
		{ID: 1, Action: "write"},
		{ID: 2, Action: "read", SeenMarkerID: "m1"},
		{ID: 3, Action: "read", SeenMarkerID: "other"},
	}
	for _, local := range []bool{false, true} {
		for _, present := range []bool{false, true} {
			for _, empty := range []bool{false, true} {
				for _, firstRun := range []bool{false, true} {
					for _, adopted := range []string{"", "m1", "m2"} {
						for _, adopt := range adoptChoices {
							markerID := ""
							if present {
								markerID = "M1"
							}
							f := guard.TargetFacts{
								DestIsLocal:   local,
								MarkerPresent: present,
								RootEmpty:     empty,
								FirstRun:      firstRun,
								MarkerID:      markerID,
								AdoptedID:     adopted,
								Adopt:         adopt,
							}
							v, act := guard.TargetGuard(f)
							// Independent oracle check from spec 09 s6.2.
							switch {
							case local:
								if v.Code != "AAM-DST-07" || act.CancelDecision != 0 {
									t.Fatalf("local mismatch %+v -> v=%+v act=%+v", f, v, act)
								}
							case adopt != nil && adopt.Action == "write" && !present:
								if v.Verdict != "ADOPTED" || act.Kind != "write" || act.DecisionID != adopt.ID {
									t.Fatalf("T2 mismatch %+v -> v=%+v act=%+v", f, v, act)
								}
							case adopt != nil && adopt.Action == "read" && present && strings.EqualFold(markerID, adopt.SeenMarkerID):
								if v.Verdict != "ADOPTED" || act.Kind != "read" || act.DecisionID != adopt.ID {
									t.Fatalf("T3 mismatch %+v -> v=%+v act=%+v", f, v, act)
								}
							default:
								if adopt != nil && act.CancelDecision != adopt.ID {
									t.Fatalf("T4 cancel missing %+v -> act=%+v", f, act)
								}
								if !present {
									if empty && adopted == "" && firstRun {
										if v.Verdict != "ADOPTED" || act.Kind != "write" || !act.ClearFirstRun {
											t.Fatalf("T5 mismatch %+v -> v=%+v act=%+v", f, v, act)
										}
									} else if empty {
										if v.Code != "AAM-DST-09" {
											t.Fatalf("T5b/T6 mismatch %+v -> v=%+v", f, v)
										}
									} else {
										if v.Code != "AAM-DST-10" {
											t.Fatalf("T7 mismatch %+v -> v=%+v", f, v)
										}
									}
								} else if adopted == "" {
									if v.Verdict != "ADOPTED" || act.Kind != "read" {
										t.Fatalf("T8 mismatch %+v -> v=%+v act=%+v", f, v, act)
									}
								} else if !strings.EqualFold(markerID, adopted) {
									if v.Code != "AAM-DST-08" {
										t.Fatalf("T9 mismatch %+v -> v=%+v", f, v)
									}
								} else if v.Verdict != "PASS" {
									t.Fatalf("T10 mismatch %+v -> v=%+v", f, v)
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestGRD040_046_G1(t *testing.T) {
	cases := []struct {
		name      string
		walk      guard.Walk
		destFiles int64
		verdict   string
		code      string
		outcome   guard.G1Outcome
	}{
		{"GRD-040 ParentMissing", guard.Walk{ParentMissing: true}, 0, "FAIL", "AAM-SRC-01", guard.G1Fail},
		{"GRD-041 Missing", guard.Walk{Missing: true}, 0, "FAIL", "AAM-SRC-01", guard.G1Fail},
		{"GRD-042 Unlistable", guard.Walk{Unlistable: true}, 0, "FAIL", "AAM-SRC-02", guard.G1Fail},
		{"GRD-043 file found dest 0", guard.Walk{FirstFile: "a.txt"}, 0, "PASS", "", guard.G1Pass},
		{"GRD-043 file found dest 5", guard.Walk{FirstFile: "a.txt"}, 5, "PASS", "", guard.G1Pass},
		{"GRD-044 no file dest 1", guard.Walk{}, 1, "BLOCK", "AAM-SRC-03", guard.G1Block},
		{"GRD-045 no file dest 0", guard.Walk{}, 0, "PASS", "", guard.G1NothingToDo},
		{"GRD-046 Missing + FirstFile", guard.Walk{Missing: true, FirstFile: "a.txt"}, 0, "FAIL", "AAM-SRC-01", guard.G1Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, out := guard.G1(tc.walk, tc.destFiles)
			if v.Verdict != tc.verdict || v.Code != tc.code || out != tc.outcome {
				t.Fatalf("got (%+v, %v), want (%s/%s, %v)", v, out, tc.verdict, tc.code, tc.outcome)
			}
		})
	}
}

func TestGRD060_080_G3AndAllowance(t *testing.T) {
	if got := guard.CountRealDeletes(10, 7); got != 10 {
		t.Fatalf("GRD-060: got %d, want 10", got)
	}
	if got := guard.Allowance(1000, 0, guard.Limits{PercentHundredths: 1000, FloorFiles: 20, MaxFiles: 500}); got != 100 {
		t.Fatalf("GRD-061: got %d, want 100", got)
	}
	if got := guard.Allowance(50, 0, guard.Limits{PercentHundredths: 1000, FloorFiles: 20, MaxFiles: 500}); got != 20 {
		t.Fatalf("GRD-062: got %d, want 20", got)
	}
	if got := guard.Allowance(1_000_000, 0, guard.Limits{PercentHundredths: 1000, FloorFiles: 20, MaxFiles: 500}); got != 500 {
		t.Fatalf("GRD-063: got %d, want 500", got)
	}
	if got := guard.Allowance(1000, 0, guard.Limits{PercentHundredths: 30, FloorFiles: 0, MaxFiles: 500}); got != 3 {
		t.Fatalf("GRD-064: got %d, want 3", got)
	}
	if got := guard.Allowance(999, 0, guard.Limits{PercentHundredths: 1000, FloorFiles: 0, MaxFiles: 500}); got != 99 {
		t.Fatalf("GRD-065: got %d, want 99", got)
	}
	if got := guard.Allowance(1000, 0, guard.Limits{PercentHundredths: 0, FloorFiles: 0, MaxFiles: 500}); got != 0 {
		t.Fatalf("GRD-066: got %d, want 0", got)
	}
	if got := guard.Allowance(900, 100, guard.Limits{PercentHundredths: 1000, FloorFiles: 0, MaxFiles: 500}); got != 0 {
		t.Fatalf("GRD-067: got %d, want 0", got)
	}
	if got := guard.Allowance(900, 150, guard.Limits{PercentHundredths: 1000, FloorFiles: 0, MaxFiles: 500}); got != 0 {
		t.Fatalf("GRD-068: got %d, want 0", got)
	}
	if got := guard.Allowance(math.MaxInt64/100, 10, guard.Limits{PercentHundredths: 1000, FloorFiles: 20, MaxFiles: 500}); got != 490 {
		t.Fatalf("GRD-069: got %d, want 490", got)
	}

	// GRD-070: v1 parity table using big.Rat.
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 200; i++ {
		d := rng.Int63n(100_000)
		a := rng.Int63n(5_000)
		pct := rng.Int63n(2500)
		floor := rng.Int63n(200)
		maxF := floor + rng.Int63n(5000)
		got := guard.Allowance(d, a, guard.Limits{PercentHundredths: pct, FloorFiles: floor, MaxFiles: maxF})

		base := big.NewRat(d+a, 1)
		pctRat := big.NewRat(pct, 10000)
		prod := new(big.Rat).Mul(base, pctRat)
		byPct := new(big.Int).Div(prod.Num(), prod.Denom()).Int64()
		want := max(0, min(maxF, max(floor, byPct))-a)
		if got != want {
			t.Fatalf("GRD-070 iter %d: got %d, want %d", i, got, want)
		}
	}

	// GRD-071..080
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	baseLimits := guard.Limits{PercentHundredths: 1000, FloorFiles: 0, MaxFiles: 500}

	r71 := guard.G3(guard.G3Input{Target: "cloud", Raw: 0, Moves: 4, DestFiles: 900, Already: 150, Limits: baseLimits, Now: now}, "FY26-27")
	if r71.Mode != guard.ModeSync || r71.MaxDelete != 4 {
		t.Fatalf("GRD-071: %+v", r71)
	}

	r72 := guard.G3(guard.G3Input{Target: "nas", Raw: 100, DestFiles: 1000, Limits: baseLimits, Now: now}, "FY26-27")
	if r72.Mode != guard.ModeSync {
		t.Fatalf("GRD-072: %+v", r72)
	}

	r73 := guard.G3(guard.G3Input{Target: "nas", Raw: 101, DestFiles: 1000, Limits: baseLimits, Now: now}, "FY26-27")
	if r73.Mode != guard.ModeCopyOnly || r73.Verdict.Code != "AAM-DEL-01" {
		t.Fatalf("GRD-073: %+v", r73)
	}

	r74Cloud := guard.G3(guard.G3Input{Target: "cloud", Raw: 10, Moves: 7, DestFiles: 1000, Limits: baseLimits, Now: now}, "FY26-27")
	r74NAS := guard.G3(guard.G3Input{Target: "nas", Raw: 10, Moves: 7, DestFiles: 1000, Limits: baseLimits, Now: now}, "FY26-27")
	if r74Cloud.MaxDelete != 107 || r74NAS.MaxDelete != 100 {
		t.Fatalf("GRD-074: cloud=%d nas=%d", r74Cloud.MaxDelete, r74NAS.MaxDelete)
	}

	dec := &guard.AllowDecision{ID: 9, Target: "cloud", FY: "FY26-27", State: "OPEN", ExpiresAt: now.Add(time.Hour), Cap: 360, UsedDeleted: 0}
	r75 := guard.G3(guard.G3Input{Target: "cloud", Raw: 300, Moves: 5, DestFiles: 1000, Limits: baseLimits, Decision: dec, Now: now}, "FY26-27")
	if r75.Mode != guard.ModeSync || r75.MaxDelete != 365 || r75.DecisionID != 9 {
		t.Fatalf("GRD-075: %+v", r75)
	}

	dec.UsedDeleted = 60
	r76 := guard.G3(guard.G3Input{Target: "cloud", Raw: 300, DestFiles: 1000, Limits: baseLimits, Decision: dec, Now: now}, "FY26-27")
	if r76.Mode != guard.ModeSync {
		t.Fatalf("GRD-076: %+v", r76)
	}

	dec.UsedDeleted = 61
	r77 := guard.G3(guard.G3Input{Target: "cloud", Raw: 300, DestFiles: 1000, Limits: baseLimits, Decision: dec, Now: now}, "FY26-27")
	if r77.Mode != guard.ModeCopyOnly {
		t.Fatalf("GRD-077: %+v", r77)
	}

	dec.UsedDeleted = 0
	dec.ExpiresAt = now
	r78 := guard.G3(guard.G3Input{Target: "cloud", Raw: 300, DestFiles: 1000, Limits: baseLimits, Decision: dec, Now: now}, "FY26-27")
	if r78.Mode != guard.ModeCopyOnly {
		t.Fatalf("GRD-078: %+v", r78)
	}

	for _, bad := range []guard.AllowDecision{
		{ID: 1, Target: "cloud", FY: "FY25-26", State: "OPEN", ExpiresAt: now.Add(time.Hour), Cap: 500},
		{ID: 2, Target: "nas", FY: "FY26-27", State: "OPEN", ExpiresAt: now.Add(time.Hour), Cap: 500},
		{ID: 3, Target: "cloud", FY: "FY26-27", State: "USED", ExpiresAt: now.Add(time.Hour), Cap: 500},
	} {
		d := bad
		r79 := guard.G3(guard.G3Input{Target: "cloud", Raw: 300, DestFiles: 1000, Limits: baseLimits, Decision: &d, Now: now}, "FY26-27")
		if r79.Mode != guard.ModeCopyOnly {
			t.Fatalf("GRD-079 %+v: got %+v", bad, r79)
		}
	}

	for _, k := range []string{
		"planned_deletes_raw", "planned_moves", "planned_real", "planned_uploads",
		"planned_bytes", "allowance", "already_deleted", "max_delete", "decision_cap",
	} {
		if _, ok := r75.Verdict.Metrics[k]; !ok {
			t.Fatalf("GRD-080: missing metric key %q", k)
		}
	}
}

func TestGRD120_126_DecisionsAndBackstop(t *testing.T) {
	capCases := []struct{ in, want int64 }{
		{0, 20}, {1, 21}, {99, 119}, {100, 120}, {101, 122}, {1000, 1200}, {-5, 20},
	}
	for _, tc := range capCases {
		if got := guard.Cap(tc.in); got != tc.want {
			t.Fatalf("Cap(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	created := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	exp := guard.ExpiresAt(created)
	if exp.Sub(created) != 48*time.Hour {
		t.Fatalf("GRD-121: %v", exp)
	}
	d := guard.AllowDecision{State: "OPEN", Target: "cloud", FY: "FY26-27", ExpiresAt: exp, Cap: 100, UsedDeleted: 120}
	if !guard.ValidAllow(d, "cloud", "FY26-27", exp.Add(-time.Nanosecond)) {
		t.Fatal("GRD-122: expected valid 1ns before expiry")
	}
	if guard.ValidAllow(d, "cloud", "FY26-27", exp) {
		t.Fatal("GRD-122: expected invalid at exact expiry")
	}
	if got := guard.RemainingCap(d); got != 0 {
		t.Fatalf("GRD-123: got %d, want 0", got)
	}

	v, cancel := guard.Backstop(guard.ModeSync, true, 42)
	if v == nil || v.Verdict != "BLOCK" || v.Code != "AAM-DEL-03" || cancel != 42 {
		t.Fatalf("GRD-124: got v=%+v cancel=%d", v, cancel)
	}
	v, cancel = guard.Backstop(guard.ModeSync, false, 42)
	if v == nil || v.Verdict != "PASS" || cancel != 0 {
		t.Fatalf("GRD-125: got v=%+v cancel=%d", v, cancel)
	}
	v, cancel = guard.Backstop(guard.ModeCopyOnly, true, 42)
	if v != nil || cancel != 0 {
		t.Fatalf("GRD-126: got v=%+v cancel=%d", v, cancel)
	}
}
