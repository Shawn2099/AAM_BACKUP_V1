package guard_test

import (
	"strings"
	"testing"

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
		// R1-7: no file found but sub-folders could not be listed: the source was not measured.
		{"R1-7 no file, skipped dirs, dest 0", guard.Walk{SkippedDirs: 1}, 0, "FAIL", "AAM-SRC-02", guard.G1Fail},
		{"R1-7 no file, skipped dirs, dest 5", guard.Walk{SkippedDirs: 2}, 5, "FAIL", "AAM-SRC-02", guard.G1Fail},
		{"R1-7 file found, skipped dirs (P70)", guard.Walk{FirstFile: "a.txt", SkippedDirs: 1}, 5, "PASS", "", guard.G1Pass},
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
