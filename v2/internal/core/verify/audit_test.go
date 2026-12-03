package verify

// Tests for DecideAudit (13 s6.5, VER-060..VER-075).
//
// This file is in package verify (not verify_test) on purpose: the COMPILE-ONLY STUB block at the
// bottom declares DecideAudit and its types in package verify, and the code writer deletes exactly
// that block when core/verify/audit.go lands. Every test here must stay frozen.

import (
	"testing"
	"time"
)

// auditStart is the started_at of the reference (last good) backup row.
var auditStart = time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC)

// auditNow is the audit clock; every "later" source time in these tests is before it.
var auditNow = auditStart.Add(48 * time.Hour)

func auditRef() *time.Time {
	t := auditStart
	return &t
}

// pendingInput is a rclone check result with exit 1, a parsed diff, and a reference start.
func pendingInput(entries []Entry, src map[string]TimeInfo) AuditInput {
	return AuditInput{
		Exit:        1,
		DiffParsed:  true,
		Entries:     entries,
		SourceTimes: src,
		RefStart:    auditRef(),
		Now:         auditNow,
		OneWay:      false,
	}
}

// TestVER060_AuditSpawnAndKilled: a spawn error or a stall, wall or deadline kill is AUDIT_INCOMPLETE
// (AAM-AUD-02) and wins over the difference rows that would otherwise follow.
func TestVER060_AuditSpawnAndKilled(t *testing.T) {
	t.Run("spawn error", func(t *testing.T) {
		v := DecideAudit(AuditInput{SpawnErr: true})
		if v.Status != "AUDIT_INCOMPLETE" || v.Fault != "AAM-AUD-02" {
			t.Fatalf("%+v", v)
		}
	})

	for _, k := range []string{"stall", "wall", "deadline"} {
		t.Run("killed "+k, func(t *testing.T) {
			// Exit 1 with one parsed difference and no reference would be AUDIT_FAILED by itself;
			// the kill row must win.
			v := DecideAudit(AuditInput{
				Exit:       1,
				Killed:     k,
				DiffParsed: true,
				Entries:    []Entry{{Sym: '+', Path: "a.txt"}},
			})
			if v.Status != "AUDIT_INCOMPLETE" || v.Fault != "AAM-AUD-02" || v.Note != "killed:"+k {
				t.Fatalf("%+v", v)
			}
		})
	}
}

// TestVER061_AuditExit0Clean: exit 0 with every entry '=' (or no parsed diff file) is VERIFIED.
func TestVER061_AuditExit0Clean(t *testing.T) {
	t.Run("all equal", func(t *testing.T) {
		v := DecideAudit(AuditInput{
			Exit:       0,
			DiffParsed: true,
			Entries:    []Entry{{Sym: '=', Path: "a.txt"}, {Sym: '=', Path: "b.txt"}},
		})
		if v.Status != "VERIFIED" || v.Fault != "" {
			t.Fatalf("%+v", v)
		}
	})

}

// TestR4_AuditNothingCompared: VERIFIED needs at least one compared file (ARCHITECTURE s12 [d6], P121). Exit 0
// with no '=' entry (an empty year at both ends, an empty list, or no list at all) is "nothing to compare",
// SUCCESS with reason nothing_to_compare as in the nightly check, never VERIFIED and never a fault.
func TestR4_AuditNothingCompared(t *testing.T) {
	cases := []struct {
		name string
		in   AuditInput
	}{
		{"empty diff", AuditInput{Exit: 0, DiffParsed: true}},
		{"empty diff, empty slice", AuditInput{Exit: 0, DiffParsed: true, Entries: []Entry{}}},
		{"no parsed diff", AuditInput{Exit: 0, DiffParsed: false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := DecideAudit(c.in)
			if v.Status == "VERIFIED" {
				t.Fatalf("nothing compared reported VERIFIED: %+v", v)
			}
			if v.Status != "SUCCESS" || v.Reason != FullNothingToCompare || v.Fault != "" {
				t.Fatalf("%+v, want SUCCESS / %s / no fault", v, FullNothingToCompare)
			}
		})
	}
	// One compared file is enough for VERIFIED.
	v := DecideAudit(AuditInput{Exit: 0, DiffParsed: true, Entries: []Entry{{Sym: '=', Path: "a.txt"}}})
	if v.Status != "VERIFIED" || v.Reason != "" {
		t.Fatalf("%+v", v)
	}
}

// TestVER062_AuditExit0Contradictory: exit 0 with a non-'=' entry is AUDIT_INCOMPLETE (contradictory).
func TestVER062_AuditExit0Contradictory(t *testing.T) {
	v := DecideAudit(AuditInput{
		Exit:       0,
		DiffParsed: true,
		Entries:    []Entry{{Sym: '*', Path: "a.txt"}},
	})
	if v.Status != "AUDIT_INCOMPLETE" || v.Fault != "AAM-AUD-02" || v.Note != "contradictory" {
		t.Fatalf("%+v", v)
	}
}

// TestVER063_AuditTransportBeatsDifferences: a transport fault on the final attempt wins over
// differences. The control case (same input, no transport fault) is AUDIT_FAILED, which shows the
// transport fault is what changes the verdict.
func TestVER063_AuditTransportBeatsDifferences(t *testing.T) {
	entries := []Entry{{Sym: '+', Path: "a.txt"}, {Sym: '*', Path: "b.txt"}}

	withFault := DecideAudit(AuditInput{
		Exit:           1,
		DiffParsed:     true,
		Entries:        entries,
		TransportFault: "AAM-NAS-07",
		RefStart:       nil,
		Now:            auditNow,
	})
	if withFault.Status != "AUDIT_INCOMPLETE" || withFault.Fault != "AAM-AUD-02" || withFault.Note != "transport" {
		t.Fatalf("with transport fault: %+v", withFault)
	}

	control := DecideAudit(AuditInput{
		Exit:       1,
		DiffParsed: true,
		Entries:    entries,
		RefStart:   nil,
		Now:        auditNow,
	})
	if control.Status != "AUDIT_FAILED" || control.Fault != "AAM-AUD-01" {
		t.Fatalf("control without transport fault: %+v", control)
	}
}

// TestVER064_AuditExit2OrUnparsable: exit other than 1, or exit 1 with an unparsed diff, is
// AUDIT_INCOMPLETE (unparsable).
func TestVER064_AuditExit2OrUnparsable(t *testing.T) {
	cases := []struct {
		name string
		in   AuditInput
	}{
		{"exit 2", AuditInput{Exit: 2, DiffParsed: true, Entries: []Entry{{Sym: '+', Path: "a.txt"}}}},
		{"exit 1 unparsed", AuditInput{Exit: 1, DiffParsed: false, Entries: []Entry{{Sym: '+', Path: "a.txt"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := DecideAudit(c.in)
			if v.Status != "AUDIT_INCOMPLETE" || v.Fault != "AAM-AUD-02" || v.Note != "unparsable" {
				t.Fatalf("%+v", v)
			}
		})
	}
}

// TestVER065_AuditExit1NoEntries: exit 1 with a parsed diff but no non-'=' entry is AUDIT_INCOMPLETE
// (contradictory).
func TestVER065_AuditExit1NoEntries(t *testing.T) {
	cases := []struct {
		name    string
		entries []Entry
	}{
		{"no entries", nil},
		{"only equal entries", []Entry{{Sym: '=', Path: "a.txt"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := DecideAudit(AuditInput{Exit: 1, DiffParsed: true, Entries: c.entries})
			if v.Status != "AUDIT_INCOMPLETE" || v.Fault != "AAM-AUD-02" || v.Note != "contradictory" {
				t.Fatalf("%+v", v)
			}
		})
	}
}

// TestVER066_AuditAllPending: one '+' file whose source time is after the reference start and not
// after Now is PENDING_BACKUP.
func TestVER066_AuditAllPending(t *testing.T) {
	v := DecideAudit(pendingInput(
		[]Entry{{Sym: '+', Path: "a.txt"}},
		map[string]TimeInfo{"a.txt": {T: auditStart.Add(time.Hour), Known: true}},
	))
	if v.Status != "PENDING_BACKUP" || v.Fault != "" || v.Pending != 1 {
		t.Fatalf("%+v", v)
	}
}

// TestVER067_AuditBoundaryEqualsRefStart: the pending rule is strict (T > RefStart). T == RefStart
// is not pending, so AUDIT_FAILED.
func TestVER067_AuditBoundaryEqualsRefStart(t *testing.T) {
	v := DecideAudit(pendingInput(
		[]Entry{{Sym: '+', Path: "a.txt"}},
		map[string]TimeInfo{"a.txt": {T: auditStart, Known: true}},
	))
	if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Pending != 0 {
		t.Fatalf("%+v", v)
	}
}

// TestVER068_AuditFutureTime: a source time after Now proves nothing and is not pending.
func TestVER068_AuditFutureTime(t *testing.T) {
	v := DecideAudit(pendingInput(
		[]Entry{{Sym: '+', Path: "a.txt"}},
		map[string]TimeInfo{"a.txt": {T: auditNow.Add(time.Second), Known: true}},
	))
	if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Pending != 0 {
		t.Fatalf("%+v", v)
	}
}

// TestVER068b_AuditBoundaryEqualsNow: the upper bound is inclusive (T <= Now), so T == Now is pending.
func TestVER068b_AuditBoundaryEqualsNow(t *testing.T) {
	v := DecideAudit(pendingInput(
		[]Entry{{Sym: '+', Path: "a.txt"}},
		map[string]TimeInfo{"a.txt": {T: auditNow, Known: true}},
	))
	if v.Status != "PENDING_BACKUP" || v.Fault != "" || v.Pending != 1 {
		t.Fatalf("%+v", v)
	}
}

// TestVER069_AuditNoReference: with no reference good backup no entry is pending.
func TestVER069_AuditNoReference(t *testing.T) {
	v := DecideAudit(AuditInput{
		Exit:        1,
		DiffParsed:  true,
		Entries:     []Entry{{Sym: '+', Path: "a.txt"}},
		SourceTimes: map[string]TimeInfo{"a.txt": {T: auditNow.Add(-time.Hour), Known: true}},
		RefStart:    nil,
		Now:         auditNow,
	})
	if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Pending != 0 {
		t.Fatalf("%+v", v)
	}
}

// TestVER070_AuditBangNeverPending: a read error ('!') is never pending, even when its source time
// is after the reference start.
func TestVER070_AuditBangNeverPending(t *testing.T) {
	v := DecideAudit(pendingInput(
		[]Entry{{Sym: '!', Path: "a.txt"}},
		map[string]TimeInfo{"a.txt": {T: auditStart.Add(time.Hour), Known: true}},
	))
	if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Pending != 0 {
		t.Fatalf("%+v", v)
	}
}

// TestVER071_AuditDeleteAncestorChanged: a '-' entry (two-way only) is pending when its nearest
// existing source ancestor folder changed after the reference start (P-2).
func TestVER071_AuditDeleteAncestorChanged(t *testing.T) {
	v := DecideAudit(pendingInput(
		[]Entry{{Sym: '-', Path: "dir/gone.txt"}},
		map[string]TimeInfo{"dir/gone.txt": {T: auditStart.Add(time.Hour), Known: true}},
	))
	if v.Status != "PENDING_BACKUP" || v.Fault != "" || v.Pending != 1 {
		t.Fatalf("%+v", v)
	}
}

// TestVER072_AuditDeleteAncestorUnknown: a '-' entry whose ancestor time is unknown is not pending.
func TestVER072_AuditDeleteAncestorUnknown(t *testing.T) {
	cases := []struct {
		name string
		src  map[string]TimeInfo
	}{
		{"known false", map[string]TimeInfo{"dir/gone.txt": {Known: false}}},
		{"missing key", map[string]TimeInfo{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := DecideAudit(pendingInput([]Entry{{Sym: '-', Path: "dir/gone.txt"}}, c.src))
			if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Pending != 0 {
				t.Fatalf("%+v", v)
			}
		})
	}
}

// TestVER073_AuditNASSameMtimeCorruption: on the NAS, a '*' file whose source changed after the
// reference start but whose destination mtime is the same (within 2 s) is corruption, not pending
// (P-4). The control (no destination times, as on cloud) is pending.
func TestVER073_AuditNASSameMtimeCorruption(t *testing.T) {
	srcT := auditStart.Add(time.Hour)
	entries := []Entry{{Sym: '*', Path: "a.txt"}}
	src := map[string]TimeInfo{"a.txt": {T: srcT, Known: true}}

	nas := pendingInput(entries, src)
	nas.DestTimes = map[string]TimeInfo{"a.txt": {T: srcT, Known: true}}
	v := DecideAudit(nas)
	if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Pending != 0 {
		t.Fatalf("nas same mtime: %+v", v)
	}

	cloud := pendingInput(entries, src)
	cloud.DestTimes = nil
	c := DecideAudit(cloud)
	if c.Status != "PENDING_BACKUP" || c.Pending != 1 {
		t.Fatalf("control without dest times: %+v", c)
	}
}

// TestVER074_AuditNASDestOlder: on the NAS, a '*' file whose destination is 3 s older than the source
// (outside the 2 s window) is pending.
func TestVER074_AuditNASDestOlder(t *testing.T) {
	srcT := auditStart.Add(time.Hour)
	in := pendingInput(
		[]Entry{{Sym: '*', Path: "a.txt"}},
		map[string]TimeInfo{"a.txt": {T: srcT, Known: true}},
	)
	in.DestTimes = map[string]TimeInfo{"a.txt": {T: srcT.Add(-3 * time.Second), Known: true}}

	v := DecideAudit(in)
	if v.Status != "PENDING_BACKUP" || v.Fault != "" || v.Pending != 1 {
		t.Fatalf("%+v", v)
	}
}

// TestVER075_AuditMixedPendingAndReal: two pending entries and one real difference give
// AUDIT_FAILED with Differences 3 and Pending 2.
func TestVER075_AuditMixedPendingAndReal(t *testing.T) {
	pendT := auditStart.Add(time.Hour)
	in := pendingInput(
		[]Entry{
			{Sym: '+', Path: "a.txt"},
			{Sym: '+', Path: "c.txt"}, // real: changed before the reference start
			{Sym: '*', Path: "b.txt"},
		},
		map[string]TimeInfo{
			"a.txt": {T: pendT, Known: true},
			"c.txt": {T: auditStart.Add(-time.Hour), Known: true},
			"b.txt": {T: pendT, Known: true},
		},
	)
	in.DestTimes = nil // cloud: no P-4 rule for b.txt

	v := DecideAudit(in)
	if v.Status != "AUDIT_FAILED" || v.Fault != "AAM-AUD-01" || v.Differences != 3 || v.Pending != 2 {
		t.Fatalf("%+v", v)
	}
}

// ---------------------------------------------------------------------------------------------
// COMPILE-ONLY STUBS (M6-C01-T). These exist only so this test file compiles and the tests fail
// red. The code writer (M6-C01-C) DELETES EXACTLY THIS BLOCK, from the marker line below to the
// END marker, when core/verify/audit.go is written. Nothing else in this file is a stub.
// ---------------------------------------------------------------------------------------------
