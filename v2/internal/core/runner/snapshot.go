package runner

import (
	"context"
	"errors"

	"aam/internal/core/snap"
)

// Snapshotter is the run's view of the snapshot manager (core/snap): the leftover cleanup (P67, P151) and one
// snapshot per run (ARCHITECTURE s5). SnapManager adapts *snap.Manager; tests may give a stand-in.
type Snapshotter interface {
	CleanLeftovers(ctx context.Context) (snap.CleanReport, error)
	Acquire(ctx context.Context, sourcePath string, runID int64) (RunSnapshot, error)
}

// RunSnapshot is one run's lease.
type RunSnapshot interface {
	// ReadPath is the path to read the source from: inside the snapshot, or the drive itself when FromDrive.
	// It is never cleaned: a volume root keeps its trailing backslash.
	ReadPath() string
	FromDrive() bool
	// ID is the snapshot ID ("" when FromDrive).
	ID() string
	// Serial is the source volume serial XXXX-XXXX ("" when it was not read).
	Serial() string
	// Facts are the trace and detail facts of the acquire (device path, attempts, the reason for no snapshot).
	Facts() map[string]any
	// Exists reports whether Windows still lists the snapshot. An error is never reported as false.
	Exists(ctx context.Context) (bool, error)
	// Release deletes the snapshot; safe to call more than once and with a cancelled context.
	Release(ctx context.Context) error
}

// SnapManager adapts a *snap.Manager to Snapshotter.
func SnapManager(m *snap.Manager) Snapshotter { return snapManager{m} }

type snapManager struct{ m *snap.Manager }

func (s snapManager) CleanLeftovers(ctx context.Context) (snap.CleanReport, error) {
	return s.m.CleanLeftovers(ctx)
}

func (s snapManager) Acquire(ctx context.Context, src string, runID int64) (RunSnapshot, error) {
	l, err := s.m.AcquireForRun(ctx, src, runID)
	if err != nil {
		return nil, err
	}
	return snapLease{l}, nil
}

type snapLease struct{ l *snap.Lease }

func (s snapLease) ReadPath() string { return s.l.ReadPath }
func (s snapLease) FromDrive() bool  { return s.l.FromDrive }
func (s snapLease) ID() string       { return s.l.Snapshot.ID }
func (s snapLease) Serial() string   { return s.l.Serial }
func (s snapLease) Exists(ctx context.Context) (bool, error) {
	return s.l.Exists(ctx)
}
func (s snapLease) Release(ctx context.Context) error { return s.l.Release(ctx) }

func (s snapLease) Facts() map[string]any {
	l := s.l
	f := map[string]any{
		"read_path":  l.ReadPath,
		"from_drive": l.FromDrive,
		"volume":     l.Volume.GUIDPath,
	}
	if !l.FromDrive {
		f["id"] = l.Snapshot.ID
		f["device"] = l.Snapshot.DevicePath
	}
	if l.CannotSnapshot != "" {
		f["cannot_snapshot"] = string(l.CannotSnapshot)
	}
	if l.CreateErr != nil {
		f["create_error"] = l.CreateErr.Error()
	}
	if len(l.Attempts) > 0 {
		var a []string
		for _, e := range l.Attempts {
			a = append(a, e.Error())
		}
		f["failed_attempts"] = a
	}
	if c := cleanFacts(l.Cleanup); len(c) > 0 {
		f["cleanup"] = c
	}
	return f
}

// cleanFacts is the trace data of a leftover cleanup (step S3).
func cleanFacts(rep snap.CleanReport) map[string]any {
	f := map[string]any{}
	if len(rep.Deleted) > 0 {
		f["deleted"] = rep.Deleted
	}
	if len(rep.Failed) > 0 {
		var fl []map[string]string
		for _, x := range rep.Failed {
			fl = append(fl, map[string]string{"id": x.ShadowID, "err": x.Err.Error()})
		}
		f["failed"] = fl
	}
	if len(rep.Abandoned) > 0 {
		f["abandoned_intents"] = len(rep.Abandoned)
	}
	if len(rep.Suspects) > 0 {
		var ids []string
		for _, s := range rep.Suspects {
			ids = append(ids, s.ID)
		}
		f["unrecorded_suspects_not_deleted"] = ids
	}
	if rep.SuspectErr != nil {
		f["suspect_list_error"] = rep.SuspectErr.Error()
	}
	if rep.Pending > 0 {
		f["pending_intents"] = rep.Pending
	}
	return f
}

// fromDriveSnapshot is the lease of a run without a snapshot manager, or of a source whose volume could not be
// found: it reads the drive itself.
type fromDriveSnapshot struct {
	path   string
	reason string
}

func (d fromDriveSnapshot) ReadPath() string { return d.path }
func (d fromDriveSnapshot) FromDrive() bool  { return true }
func (d fromDriveSnapshot) ID() string       { return "" }
func (d fromDriveSnapshot) Serial() string   { return "" }
func (d fromDriveSnapshot) Facts() map[string]any {
	return map[string]any{"read_path": d.path, "from_drive": true, "reason": d.reason}
}
func (d fromDriveSnapshot) Exists(context.Context) (bool, error) { return false, snap.ErrNoSnapshot }
func (d fromDriveSnapshot) Release(context.Context) error        { return nil }

// lostSnapshot is the lease of a run whose snapshot was lost mid-run (P175): from then on the run reads the drive
// itself, and every later row says it was backed up without a snapshot. The lost snapshot is released when the
// loss is found (lost.Release), so Release here does nothing.
type lostSnapshot struct {
	lost  RunSnapshot
	drive string
}

func (s lostSnapshot) ReadPath() string { return s.drive }
func (s lostSnapshot) FromDrive() bool  { return true }
func (s lostSnapshot) ID() string       { return "" }
func (s lostSnapshot) Serial() string   { return s.lost.Serial() }
func (s lostSnapshot) Facts() map[string]any {
	f := map[string]any{}
	for k, v := range s.lost.Facts() {
		f[k] = v
	}
	f["lost_id"] = s.lost.ID()
	delete(f, "id")
	f["read_path"], f["from_drive"], f["reason"] = s.drive, true, "snapshot_lost"
	return f
}
func (s lostSnapshot) Exists(context.Context) (bool, error) { return false, snap.ErrNoSnapshot }
func (s lostSnapshot) Release(context.Context) error        { return nil }

// drivePath is where the source is read from the drive once the snapshot of s is lost: the lease's resolved
// source (snap.Lease.DrivePath), or the configured source for a lease that does not know it.
func drivePath(s RunSnapshot, configured string) string {
	if l, ok := s.(snapLease); ok && l.l != nil {
		if p := l.l.DrivePath(); p != "" {
			return p
		}
	}
	return configured
}

// snapshotReason is the short trace reason of a from-drive lease.
func snapshotReason(s RunSnapshot) string {
	if !s.FromDrive() {
		return ""
	}
	f := s.Facts()
	switch {
	case f["reason"] != nil:
		return f["reason"].(string)
	case f["cannot_snapshot"] != nil:
		return "cannot_snapshot_" + f["cannot_snapshot"].(string)
	case f["create_error"] != nil:
		return "create_failed"
	}
	return "from_drive"
}

// isLedgerErr reports a snapshot ledger failure: no snapshot is made without a ledger row, and the run fails.
func isLedgerErr(err error) bool { return errors.Is(err, snap.ErrLedger) }

// StartupSnapshotCleanup deletes this install's recorded leftover snapshots at service start (P151): only IDs
// in the ledger are deleted; a snapshot with no record is reported as a suspect and never deleted. It is
// non-fatal: the result is logged and traced (S3 with occ "startup"), and every run cleans up again first.
func (r *Runner) StartupSnapshotCleanup(ctx context.Context) {
	if r.d.Snapshots == nil {
		return
	}
	tr := &tracer{w: r.d.Trace, occ: "startup"}
	s3 := tr.start("S3", 0, "", map[string]any{"when": "service_start"})
	rep, err := r.d.Snapshots.CleanLeftovers(ctx)
	data := cleanFacts(rep)
	switch {
	case err != nil:
		data["err"] = err.Error()
		r.d.Log.Warn("startup snapshot cleanup failed", "err", err.Error())
		s3.end("fail", "ledger", data)
	case len(rep.Failed) > 0:
		r.d.Log.Warn("startup snapshot cleanup left snapshots", "failed", len(rep.Failed))
		s3.end("fail", "delete_failed", data)
	default:
		if len(rep.Deleted)+len(rep.Suspects)+len(rep.Abandoned) > 0 {
			r.d.Log.Info("startup snapshot cleanup", "deleted", rep.Deleted, "suspects_not_deleted", len(rep.Suspects))
		}
		s3.end("ok", "", data)
	}
}
