package audit

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/snap"
)

// fakeSnaps hands out one lease (or an error) and records each acquire.
type fakeSnaps struct {
	readPath string
	err      error
	calls    []int64
}

func (f *fakeSnaps) AcquireForRun(_ context.Context, src string, runID int64) (*snap.Lease, error) {
	f.calls = append(f.calls, runID)
	if f.err != nil {
		return nil, f.err
	}
	// A FromDrive lease whose read path differs from config source.path: the check must read the lease.
	return &snap.Lease{Source: src, ReadPath: f.readPath, FromDrive: true, CannotSnapshot: "test"}, nil
}

// TestAuditReadsSnapshotPath: "Verify now" reads the source from the occurrence's snapshot lease (P118), made
// once per occurrence at the first row that reaches the check, never from config source.path directly.
func TestAuditReadsSnapshotPath(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	snapRoot := filepath.Join(fx.base, "snaproot")
	fx.snaps = &fakeSnaps{readPath: snapRoot}
	r1 := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	r2 := fx.addAuditRow("cloud", baselineFY, 2, fx.deadline(6*time.Hour))
	fx.checkRule(r1, 0, cleanDiff)
	fx.checkRule(r2, 0, cleanDiff)
	fx.mustRun(r1, r2)

	fs := fx.snaps.(*fakeSnaps)
	if len(fs.calls) != 1 || fs.calls[0] != r1.ID {
		t.Fatalf("acquire calls = %v, want one for row %d", fs.calls, r1.ID)
	}
	for _, r := range []struct {
		id int64
		fy string
	}{{r1.ID, auditFY}, {r2.ID, baselineFY}} {
		calls := fx.checksFor(r.id)
		if len(calls) != 1 {
			t.Fatalf("row %d check calls = %d, want 1", r.id, len(calls))
		}
		want := snapRoot + `\` + r.fy
		if !argvHas(calls[0], want) {
			t.Fatalf("row %d check argv = %v, want source %s", r.id, calls[0].Argv, want)
		}
		argv := strings.Join(calls[0].Argv, " ")
		if strings.Contains(argv, fx.cfg.Source.Path) {
			t.Fatalf("row %d check reads source.path %s: %s", r.id, fx.cfg.Source.Path, argv)
		}
		d := jsonMap(t, fx.finalOf(r.id).Detail)
		if d["without_snapshot"] != true {
			t.Fatalf("row %d detail.without_snapshot = %v, want true", r.id, d["without_snapshot"])
		}
		if s := section(t, d, "snapshot"); s["read_path"] != snapRoot || s["cannot_snapshot"] != "test" {
			t.Fatalf("row %d detail.snapshot = %v", r.id, s)
		}
	}
}

// TestAuditSnapshotLedgerFails: no snapshot is made without a ledger row; the row fails SYS-13 and no check runs.
func TestAuditSnapshotLedgerFails(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.snaps = &fakeSnaps{err: fmt.Errorf("%w: disk I/O", snap.ErrLedger)}
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "FAILED" || final.Fault != faults.CodeSYS13 {
		t.Fatalf("final = (%s, %q), want (FAILED, %s)", final.Status, final.Fault, faults.CodeSYS13)
	}
	if n := len(fx.checksFor(row.ID)); n != 0 {
		t.Fatalf("check calls = %d, want 0", n)
	}
}

// TestAuditSourceVolumeNotFound: any other acquire failure reads the drive and says so.
func TestAuditSourceVolumeNotFound(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.snaps = &fakeSnaps{err: snap.ErrSourceVolume}
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "VERIFIED" {
		t.Fatalf("final = (%s, %q), want VERIFIED", final.Status, final.Fault)
	}
	d := jsonMap(t, final.Detail)
	if s := section(t, d, "snapshot"); s["reason"] != "source_volume_not_found" || d["without_snapshot"] != true {
		t.Fatalf("detail = %v", d)
	}
	calls := fx.checksFor(row.ID)
	if len(calls) != 1 || !argvHas(calls[0], fx.cfg.Source.Path+`\`+auditFY) {
		t.Fatalf("check calls = %+v, want one reading %s", calls, fx.cfg.Source.Path)
	}
}
