package guard_test

import (
	"testing"
	"time"

	"aam/internal/core/guard"
)

func i64(v int64) *int64 { return &v }

func passTarget() *guard.TargetFacts {
	return &guard.TargetFacts{
		MarkerPresent: true,
		MarkerID:      "id-1",
		AdoptedID:     "id-1",
	}
}

func TestGRD150_160_Decide(t *testing.T) {
	in := guard.Inputs{
		Target:     "cloud",
		Mode:       "fy",
		PassOrder:  0,
		FY:         "FY26-27",
		MayCreate:  true,
		MinFreeNAS: 5 << 30,
	}

	// GRD-150: empty measurement
	res := guard.Decide(guard.Measurement{}, in)
	if res.Need != "probe" || res.Phase != "guards" {
		t.Fatalf("GRD-150: %+v", res)
	}

	// GRD-151: target BLOCK stops before size
	res = guard.Decide(guard.Measurement{
		Target: &guard.TargetFacts{DestIsLocal: true},
	}, in)
	if res.Outcome != "block" || res.Code != "AAM-DST-07" || res.Reason != "target" || len(res.Verdicts) != 1 {
		t.Fatalf("GRD-151: %+v", res)
	}

	// GRD-152: ADOPTED requests adopt once
	mAdopt := guard.Measurement{
		Target: &guard.TargetFacts{MarkerPresent: true, MarkerID: "id-1"},
	}
	res = guard.Decide(mAdopt, in)
	if res.Need != "adopt" || res.Phase != "guards" {
		t.Fatalf("GRD-152 step 1: %+v", res)
	}
	mAdopt.AdoptDone = true
	res = guard.Decide(mAdopt, in)
	if res.Need != "size" {
		t.Fatalf("GRD-152 step 2: %+v", res)
	}

	// GRD-153 & GRD-158 & GRD-159: full happy path sequence (cloud vs nas)
	for _, tgt := range []string{"cloud", "nas"} {
		tin := in
		tin.Target = tgt
		m := guard.Measurement{}
		if r := guard.Decide(m, tin); r.Need != "probe" || r.Phase != "guards" {
			t.Fatalf("%s probe: %+v", tgt, r)
		}
		m.Target = passTarget()
		if r := guard.Decide(m, tin); r.Need != "size" || r.Phase != "guards" {
			t.Fatalf("%s size: %+v", tgt, r)
		}
		m.DestFiles = i64(100)
		if r := guard.Decide(m, tin); r.Need != "walk" || r.Phase != "guards" {
			t.Fatalf("%s walk: %+v", tgt, r)
		}
		m.Walk = &guard.Walk{FirstFile: "doc.pdf"}
		if r := guard.Decide(m, tin); r.Need != "dryrun" || r.Phase != "plan" {
			t.Fatalf("%s dryrun: %+v", tgt, r)
		}
		m.Plan = &guard.G3Input{
			Target:    tgt,
			Raw:       1,
			Bytes:     1000,
			DestFiles: 100,
			Limits:    guard.Limits{PercentHundredths: 1000, FloorFiles: 10, MaxFiles: 500},
			Now:       time.Now(),
		}
		if tgt == "nas" {
			if r := guard.Decide(m, tin); r.Need != "free_space" || r.Phase != "plan" {
				t.Fatalf("nas free_space: %+v", r)
			}
			m.FreeBytes = i64(1000 + tin.MinFreeNAS)
		}
		r := guard.Decide(m, tin)
		if r.Outcome != "proceed" || r.Mode != guard.ModeSync || len(r.Verdicts) != 3 ||
			r.Verdicts[0].Guard != "TARGET" || r.Verdicts[1].Guard != "G1" || r.Verdicts[2].Guard != "G3" {
			t.Fatalf("%s proceed: %+v", tgt, r)
		}
	}

	// GRD-154: folder creation allowed for order 0 and 2 in fy mode
	for _, ord := range []int{0, 2} {
		tin := in
		tin.PassOrder = ord
		m := guard.Measurement{
			Target:    passTarget(),
			DestFiles: i64(0),
			Walk:      &guard.Walk{Missing: true},
		}
		if r := guard.Decide(m, tin); r.Need != "create_folder" {
			t.Fatalf("GRD-154 order %d: %+v", ord, r)
		}
		m.FolderCreated = true
		m.Walk = nil
		if r := guard.Decide(m, tin); r.Need != "walk" {
			t.Fatalf("GRD-154 after create order %d: %+v", ord, r)
		}
		// GRD-156: created folder then empty -> nothing_to_do (dest 0) vs block (dest 4)
		m.Walk = &guard.Walk{}
		if r := guard.Decide(m, tin); r.Outcome != "nothing_to_do" || r.Reason != "nothing_to_do" {
			t.Fatalf("GRD-156 dest 0: %+v", r)
		}
		m.DestFiles = i64(4)
		if r := guard.Decide(m, tin); r.Outcome != "block" || r.Code != "AAM-SRC-03" || r.Reason != "g1" {
			t.Fatalf("GRD-156 dest 4: %+v", r)
		}
	}

	// GRD-155: folder creation refused for order 1, whole_drive, MayCreate false, ParentMissing
	refusedCases := []struct {
		name string
		tin  guard.Inputs
		walk guard.Walk
	}{
		{"order 1", guard.Inputs{Target: "cloud", Mode: "fy", PassOrder: 1, MayCreate: true}, guard.Walk{Missing: true}},
		{"whole_drive", guard.Inputs{Target: "cloud", Mode: "whole_drive", PassOrder: 0, MayCreate: true}, guard.Walk{Missing: true}},
		{"MayCreate false", guard.Inputs{Target: "cloud", Mode: "fy", PassOrder: 0, MayCreate: false}, guard.Walk{Missing: true}},
		{"ParentMissing", guard.Inputs{Target: "cloud", Mode: "fy", PassOrder: 0, MayCreate: true}, guard.Walk{Missing: true, ParentMissing: true}},
	}
	for _, tc := range refusedCases {
		m := guard.Measurement{
			Target:    passTarget(),
			DestFiles: i64(0),
			Walk:      &tc.walk,
		}
		r := guard.Decide(m, tc.tin)
		if r.Outcome != "fail" || r.Code != "AAM-SRC-01" {
			t.Fatalf("GRD-155 %s: %+v", tc.name, r)
		}
	}

	// GRD-157: NAS free space boundary
	nasIn := in
	nasIn.Target = "nas"
	mFree := guard.Measurement{
		Target:    passTarget(),
		DestFiles: i64(10),
		Walk:      &guard.Walk{FirstFile: "a.txt"},
		Plan: &guard.G3Input{
			Target:    "nas",
			Bytes:     1000,
			DestFiles: 10,
			Limits:    guard.Limits{PercentHundredths: 1000, FloorFiles: 10, MaxFiles: 500},
		},
		FreeBytes: i64(1000 + nasIn.MinFreeNAS - 1),
	}
	if r := guard.Decide(mFree, nasIn); r.Outcome != "fail" || r.Code != "AAM-DST-11" {
		t.Fatalf("GRD-157 1 byte short: %+v", r)
	}
	mFree.FreeBytes = i64(1000 + nasIn.MinFreeNAS)
	if r := guard.Decide(mFree, nasIn); r.Outcome != "proceed" {
		t.Fatalf("GRD-157 exact boundary: %+v", r)
	}

	// GRD-160: T4 cancel returned with block
	r160 := guard.Decide(guard.Measurement{
		Target: &guard.TargetFacts{
			MarkerPresent: true,
			MarkerID:      "other",
			AdoptedID:     "mine",
			Adopt:         &guard.AdoptDecision{ID: 77, Action: "read", SeenMarkerID: "old"},
		},
	}, in)
	if r160.Outcome != "block" || r160.Adopt.CancelDecision != 77 {
		t.Fatalf("GRD-160: %+v", r160)
	}
}
