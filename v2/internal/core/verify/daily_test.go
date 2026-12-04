package verify_test

import (
	"testing"
	"time"

	"aam/internal/core/verify"
)

func TestVER001_020_DecideDaily(t *testing.T) {
	start := time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC)

	t.Run("VER-001 spawn error", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{SpawnErr: true})
		if v.Pass || v.Reason != "could_not_check" || v.Fault != "AAM-CHK-02" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-002 killed", func(t *testing.T) {
		for _, k := range []string{"wall", "stall", "deadline"} {
			v := verify.DecideDaily(verify.DailyInput{Killed: k})
			if v.Pass || v.Reason != "could_not_check" {
				t.Fatalf("%s: %+v", k, v)
			}
		}
	})

	t.Run("VER-003 exit 0 clean", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 0, DiffParsed: true,
			Entries: []verify.Entry{{Sym: '=', Path: "a.txt"}},
		})
		if !v.Pass {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-004 exit 0 no diff file", func(t *testing.T) {
		// Review R1-5: an unreadable diff file proves nothing; it is never a pass (was: Pass).
		v := verify.DecideDaily(verify.DailyInput{Exit: 0, DiffParsed: false})
		if v.Pass || v.Reason != "could_not_check" || v.Fault != "AAM-CHK-02" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-005 exit 0 contradictory", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 0, DiffParsed: true,
			Entries: []verify.Entry{{Sym: '+', Path: "a.txt"}},
		})
		if v.Pass || v.Reason != "could_not_check" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-006 exit 2", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{Exit: 2, DiffParsed: true})
		if v.Pass || v.Reason != "could_not_check" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-007 exit 1 unparsable", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{Exit: 1, DiffParsed: false})
		if v.Pass || v.Reason != "could_not_check" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-008 exit 1 no entries", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{Exit: 1, DiffParsed: true})
		if v.Pass || v.Reason != "could_not_check" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-009 AF-12 boundary", func(t *testing.T) {
		vExact := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries:     []verify.Entry{{Sym: '*', Path: "a.txt"}},
			SourceTimes: map[string]verify.TimeInfo{"a.txt": {T: start, Known: true}},
		})
		if !vExact.Pass || vExact.ExcusedAF12 != 1 {
			t.Fatalf("exact boundary: %+v", vExact)
		}

		vBefore := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries:     []verify.Entry{{Sym: '*', Path: "a.txt"}},
			SourceTimes: map[string]verify.TimeInfo{"a.txt": {T: start.Add(-time.Second), Known: true}},
		})
		if vBefore.Pass || vBefore.Reason != "differences" || vBefore.Fault != "AAM-CHK-01" {
			t.Fatalf("1s before: %+v", vBefore)
		}
	})

	t.Run("VER-010 locked excused", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries: []verify.Entry{{Sym: '+', Path: "a.xlsx"}},
			Locked:  map[string]bool{verify.NormPath("A.XLSX"): true},
		})
		if !v.Pass || v.ExcusedLocked != 1 {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-011 locked counted once", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries:     []verify.Entry{{Sym: '*', Path: "a.xlsx"}},
			Locked:      map[string]bool{"a.xlsx": true},
			SourceTimes: map[string]verify.TimeInfo{"a.xlsx": {T: start.Add(time.Minute), Known: true}},
		})
		if !v.Pass || v.ExcusedLocked != 1 || v.ExcusedAF12 != 0 {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-012 unknown time fails", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries:     []verify.Entry{{Sym: '+', Path: "a.txt"}},
			SourceTimes: map[string]verify.TimeInfo{"a.txt": {Known: false}},
		})
		if v.Pass || v.Reason != "differences" || v.Fault != "AAM-CHK-01" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-013 bang not locked", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true,
			Entries: []verify.Entry{{Sym: '!', Path: "a.txt"}},
		})
		if v.Pass || v.Reason != "could_not_check" || v.Fault != "AAM-CHK-02" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-014 bang locked", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true,
			Entries: []verify.Entry{{Sym: '!', Path: "a.txt"}},
			Locked:  map[string]bool{"a.txt": true},
		})
		if !v.Pass || v.ExcusedLocked != 1 {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-015 minus entry", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true,
			Entries: []verify.Entry{{Sym: '-', Path: "a.txt"}},
		})
		if v.Pass || v.Reason != "could_not_check" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-016 difference beats error", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries: []verify.Entry{{Sym: '*', Path: "a.txt"}, {Sym: '!', Path: "b.txt"}},
		})
		if v.Pass || v.Reason != "differences" || v.Fault != "AAM-CHK-01" {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-017 counts", func(t *testing.T) {
		v := verify.DecideDaily(verify.DailyInput{
			Exit: 1, DiffParsed: true, SyncStartedAt: start,
			Entries: []verify.Entry{
				{Sym: '+', Path: "af1.txt"},
				{Sym: '+', Path: "af2.txt"},
				{Sym: '*', Path: "af3.txt"},
				{Sym: '+', Path: "lk.txt"},
				{Sym: '*', Path: "fail.txt"},
			},
			Locked: map[string]bool{"lk.txt": true},
			SourceTimes: map[string]verify.TimeInfo{
				"af1.txt":  {T: start, Known: true},
				"af2.txt":  {T: start.Add(time.Second), Known: true},
				"af3.txt":  {T: start.Add(2 * time.Second), Known: true},
				"fail.txt": {T: start.Add(-time.Second), Known: true},
			},
		})
		if v.Pass || v.DiffTotal != 5 || v.ExcusedAF12 != 3 || v.ExcusedLocked != 1 || v.Failing != 1 {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("VER-018 path normalisation", func(t *testing.T) {
		if verify.NormPath(`\Clients\A.txt`) != verify.NormPath(`./clients/a.txt`) {
			t.Fatal("NormPath mismatch")
		}
	})
}
