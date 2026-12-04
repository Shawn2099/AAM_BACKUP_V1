// Package snap manages the source snapshot of a run (ARCHITECTURE s5, P54, P67, P69): it removes this
// install's leftover snapshots, makes one snapshot of the source volume (one retry), keeps the ledger in
// store around every step, and gives the run the path to read. It reports facts; what a missing snapshot
// means for the run is decided by the caller.
//
// Ledger rule (P67): a snapshot is deleted only if its ID is in the ledger. The intent row is written
// before Windows is asked, and the ID is written as soon as it is known, so the only snapshot that can be
// left without a recorded ID is one Windows finished after our process died or gave up waiting (between
// the create call and the ID write). Such a snapshot can only be recognised by its volume and time; since
// another program (or a user, or "Previous Versions") may have made a snapshot of the same volume in the
// same minutes, it is reported as a suspect and never deleted.
package snap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/store"
	"aam/internal/winsys"
)

// Defaults.
const (
	DefaultRetryWait      = 10 * time.Second
	DefaultStaleIntent    = 10 * time.Minute // longer than winsys.DefaultSnapCreateLimit
	DefaultReleaseTimeout = 3 * time.Minute
)

var (
	// ErrSourceVolume: the volume of the source could not be found (missing or unreadable path).
	ErrSourceVolume = errors.New("snap: volume of the source not found")
	// ErrLedger: the ledger could not be read or written; no snapshot is made without a ledger row.
	ErrLedger = errors.New("snap: snapshot ledger failed")
	// ErrWrongVolume: Windows reported the new snapshot on another volume than asked.
	ErrWrongVolume = errors.New("snap: snapshot is of another volume")
	// ErrNoSnapshot: the lease runs from the drive; there is no snapshot to check.
	ErrNoSnapshot = errors.New("snap: lease has no snapshot (running from the drive)")
)

// Ledger is the part of store.DB the manager uses.
type Ledger interface {
	BeginSnapshot(ctx context.Context, volume string, runID *int64, at time.Time) (string, error)
	MarkSnapshotActive(ctx context.Context, token, shadowID, devicePath string, createdAt time.Time) error
	MarkSnapshotDeleted(ctx context.Context, shadowID string, at time.Time, note string) error
	AbandonSnapshotIntent(ctx context.Context, token string, at time.Time, note string) error
	OpenSnapshots(ctx context.Context) ([]store.SnapshotRow, error)
	SnapshotRows(ctx context.Context) ([]store.SnapshotRow, error)
}

var _ Ledger = (*store.DB)(nil)

// Manager makes and removes the run's snapshot.
type Manager struct {
	VSS    winsys.Snapshots
	Ledger Ledger
	// Now is the clock (required).
	Now func() time.Time
	// Sleep waits between the two create attempts; nil waits on a timer, ending early if ctx ends.
	Sleep func(ctx context.Context, d time.Duration) error
	Log   *slog.Logger

	RetryWait      time.Duration // 0 = DefaultRetryWait
	StaleIntent    time.Duration // 0 = DefaultStaleIntent
	ReleaseTimeout time.Duration // 0 = DefaultReleaseTimeout
}

func (m *Manager) log() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}
	return applog.Discard()
}

func (m *Manager) sleep(ctx context.Context, d time.Duration) error {
	if m.Sleep != nil {
		return m.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// CleanFailure is a leftover that could not be removed now; its row stays open and is tried again.
type CleanFailure struct {
	ShadowID string
	Err      error
}

// CleanReport says what CleanLeftovers did (flow trace step S3).
type CleanReport struct {
	Deleted    []string              // recorded IDs deleted (or found already gone) and marked deleted
	Failed     []CleanFailure        // recorded IDs still there; rows left open
	Abandoned  []string              // tokens of intents closed without an ID; nothing deleted for them
	Suspects   []winsys.SnapshotInfo // snapshots on an abandoned intent's volume and time window: reported only
	SuspectErr error                 // listing for suspects failed (the intents were still closed)
	Pending    int                   // intents younger than StaleIntent, left alone
}

// CleanLeftovers deletes every recorded snapshot not yet deleted (only recorded IDs, P67), closes stale
// intents that never got an ID, and reports what it did. The error is only for a ledger that cannot be
// read; a snapshot that cannot be deleted is in the report and stays open for the next attempt.
func (m *Manager) CleanLeftovers(ctx context.Context) (CleanReport, error) {
	var rep CleanReport
	rows, err := m.Ledger.OpenSnapshots(ctx)
	if err != nil {
		return rep, fmt.Errorf("%w: read: %v", ErrLedger, err)
	}
	stale := orDefault(m.StaleIntent, DefaultStaleIntent)
	recorded := map[string]bool{}
	for _, r := range rows {
		if r.ShadowID != "" {
			recorded[r.ShadowID] = true
		}
	}
	var listed []winsys.SnapshotInfo
	listedDone := false
	for _, r := range rows {
		if r.ShadowID != "" {
			if err := m.deleteRecorded(ctx, r.ShadowID, r.DevicePath, "leftover"); err != nil {
				rep.Failed = append(rep.Failed, CleanFailure{ShadowID: r.ShadowID, Err: err})
				continue
			}
			rep.Deleted = append(rep.Deleted, r.ShadowID)
			continue
		}
		now := m.Now()
		if now.Sub(r.IntentAt) < stale {
			rep.Pending++
			continue
		}
		if !listedDone {
			listed, rep.SuspectErr = m.VSS.ListSnapshots(ctx)
			listedDone = true
		}
		from, to := r.IntentAt.Add(-time.Minute), r.IntentAt.Add(stale)
		for _, s := range listed {
			if recorded[s.ID] || !winsys.SameVolume(s.Volume, r.Volume) || s.CreatedAt.Before(from) || s.CreatedAt.After(to) {
				continue
			}
			rep.Suspects = append(rep.Suspects, s)
			m.log().Warn("snapshot made around a lost create; not deleted (ID was never recorded)",
				"shadow_id", s.ID, "volume", s.Volume, "created", s.CreatedAt, "intent_at", r.IntentAt)
		}
		if err := m.Ledger.AbandonSnapshotIntent(ctx, r.Token, now, "no snapshot ID recorded; nothing deleted"); err != nil {
			return rep, fmt.Errorf("%w: close intent: %v", ErrLedger, err)
		}
		rep.Abandoned = append(rep.Abandoned, r.Token)
	}
	if len(rep.Deleted)+len(rep.Failed)+len(rep.Abandoned) > 0 {
		m.log().Info("snapshot leftovers", "deleted", rep.Deleted, "failed", len(rep.Failed), "abandoned", len(rep.Abandoned), "suspects", len(rep.Suspects))
	}
	return rep, nil
}

// Unledgered lists the snapshots Windows reports whose ID is in no ledger row (open or closed). After a
// database auto-restore (R3-6) rows written since the last backup are gone, so a snapshot this program made
// in that window looks the same as another program's. They are reported only, never deleted (P67): the
// ledger is the only list of snapshots the program may delete.
func (m *Manager) Unledgered(ctx context.Context) ([]winsys.SnapshotInfo, error) {
	rows, err := m.Ledger.SnapshotRows(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read: %v", ErrLedger, err)
	}
	known := map[string]bool{}
	for _, r := range rows {
		if r.ShadowID != "" {
			known[strings.ToLower(r.ShadowID)] = true
		}
	}
	listed, err := m.VSS.ListSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	var out []winsys.SnapshotInfo
	for _, s := range listed {
		if !known[strings.ToLower(s.ID)] {
			out = append(out, s)
		}
	}
	return out, nil
}

// deleteRecorded removes the snapshot's name (derived from the recorded ID, and only while it points at
// the recorded device path), deletes the recorded snapshot and marks its row deleted. Each step is
// idempotent and the row is marked last, so a crash or failure anywhere only repeats the steps next time
// and a row is never closed while its name or snapshot may remain.
func (m *Manager) deleteRecorded(ctx context.Context, id, devicePath, note string) error {
	if err := m.VSS.UnaliasSnapshot(id, devicePath); err != nil {
		return err
	}
	if err := m.VSS.DeleteSnapshot(ctx, id); err != nil {
		return err
	}
	if err := m.Ledger.MarkSnapshotDeleted(context.WithoutCancel(ctx), id, m.Now(), note); err != nil {
		return fmt.Errorf("%w: mark deleted: %v", ErrLedger, err)
	}
	return nil
}

// Lease is the run's view of its snapshot.
type Lease struct {
	m *Manager

	Source   string            // source path as asked
	ReadPath string            // path to read: inside the snapshot through its name (\\?\AAMSNAP_<GUID>\..., see winsys.AliasSnapshot), or the resolved source when FromDrive. Never filepath.Clean it: a volume root keeps its trailing backslash
	Volume   winsys.VolumeInfo // the source's volume
	Serial   string            // volume serial XXXX-XXXX ("" if the volume was not read)
	Snapshot winsys.Snapshot   // zero when FromDrive

	// FromDrive: no snapshot; the run reads the drive itself (P54). Then exactly one of CannotSnapshot
	// (nothing was tried) or CreateErr (the last failed attempt) is set.
	FromDrive      bool
	CannotSnapshot winsys.CannotSnapshotReason
	CreateErr      error
	Attempts       []error     // each failed create, in order
	Cleanup        CleanReport // what the cleanup before the create did

	mu       sync.Mutex
	released bool
}

// Acquire cleans up leftovers, finds the source volume and makes a snapshot (one retry after RetryWait).
// Errors are only for what the caller cannot run with: an unreadable ledger (no snapshot is made without
// a row) or a source whose volume cannot be found. Every other failure gives a FromDrive lease.
func (m *Manager) Acquire(ctx context.Context, sourcePath string) (*Lease, error) {
	return m.acquire(ctx, sourcePath, nil)
}

// AcquireForRun is Acquire with the run row id recorded in the ledger.
func (m *Manager) AcquireForRun(ctx context.Context, sourcePath string, runID int64) (*Lease, error) {
	return m.acquire(ctx, sourcePath, &runID)
}

func (m *Manager) acquire(ctx context.Context, src string, runID *int64) (*Lease, error) {
	l := &Lease{m: m, Source: src}
	rep, err := m.CleanLeftovers(ctx)
	l.Cleanup = rep
	if err != nil {
		return nil, err
	}
	vi, err := m.VSS.VolumeOf(src)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSourceVolume, err)
	}
	l.Volume = vi
	if vi.GUIDPath != "" {
		l.Serial = vi.SerialText()
	}
	if vi.CannotSnapshot != "" {
		l.fromDrive()
		l.CannotSnapshot = vi.CannotSnapshot
		m.log().Info("snapshot not possible; running from the drive", "source", src, "reason", string(vi.CannotSnapshot))
		return l, nil
	}

	for attempt := 1; attempt <= 2; attempt++ {
		snap, err := m.createOnce(ctx, vi, runID)
		if err == nil {
			path, perr := m.readPath(snap, vi)
			if perr == nil {
				l.Snapshot, l.ReadPath = snap, path
				m.log().Info("snapshot made", "shadow_id", snap.ID, "device", snap.DevicePath, "read_path", path, "attempt", attempt)
				return l, nil
			}
			_ = m.deleteRecorded(ctx, snap.ID, snap.DevicePath, "unusable: "+perr.Error())
			err = perr
		}
		if errors.Is(err, ErrLedger) {
			return nil, err
		}
		l.Attempts = append(l.Attempts, err)
		m.log().Warn("snapshot attempt failed", "source", src, "attempt", attempt, "err", err)
		if attempt == 2 || !retryable(err) || ctx.Err() != nil {
			break
		}
		if serr := m.sleep(ctx, orDefault(m.RetryWait, DefaultRetryWait)); serr != nil {
			break
		}
	}
	l.fromDrive()
	l.CreateErr = l.Attempts[len(l.Attempts)-1]
	return l, nil
}

// readPath checks the source is on the snapshot's volume, then names the snapshot and returns the source
// read through that name. rclone 1.76.0 cannot list the root of \\?\GLOBALROOT\Device\...\ but lists
// \\?\AAMSNAP_<GUID>\ (experiment 2026-12-03, case 6c), so a whole-drive source and a folder source are
// read the same way. The ID is already in the ledger, so cleanup can always remove the name.
func (m *Manager) readPath(snap winsys.Snapshot, vi winsys.VolumeInfo) (string, error) {
	if _, err := winsys.SnapshotPath(snap, vi.Mount, vi.RealPath); err != nil {
		return "", err
	}
	root, err := m.VSS.AliasSnapshot(snap)
	if err != nil {
		return "", err
	}
	return winsys.SnapshotPathUnder(snap, root, vi.Mount, vi.RealPath)
}

// fromDrive reads the drive itself: the resolved real path (junctions and links followed, B4), the same
// tree a snapshot lease would read, or the source as given when it was never resolved.
func (l *Lease) fromDrive() {
	l.FromDrive = true
	l.ReadPath = l.DrivePath()
}

// DrivePath is the path to read the source from the drive itself: the resolved source (a junction followed,
// B4), or the source as asked when it was not resolved. A run whose snapshot is lost mid-run reads it (P175).
func (l *Lease) DrivePath() string {
	if l.Volume.RealPath != "" {
		return l.Volume.RealPath
	}
	return l.Source
}

// retryable: try once more unless the outcome of the failed call is unknown (a timeout, unreadable output
// or a cancelled context: Windows may still have made a snapshot, and a retry could leave a second one).
func retryable(err error) bool {
	switch {
	case errors.Is(err, winsys.ErrSnapTimeout), errors.Is(err, winsys.ErrSnapOutput),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return false
	}
	return true
}

// outcomeUnknown: Windows may have made (or may still make) a snapshot we never saw.
func outcomeUnknown(err error) bool { return !retryable(err) }

// createOnce is one attempt with the ledger written around it.
func (m *Manager) createOnce(ctx context.Context, vi winsys.VolumeInfo, runID *int64) (winsys.Snapshot, error) {
	token, err := m.Ledger.BeginSnapshot(ctx, vi.GUIDPath, runID, m.Now())
	if err != nil {
		return winsys.Snapshot{}, fmt.Errorf("%w: record intent: %v", ErrLedger, err)
	}
	snap, cerr := m.VSS.CreateSnapshot(ctx, vi.GUIDPath)
	wctx := context.WithoutCancel(ctx)
	if snap.ID != "" {
		// The program's clock, as for intent_at and deleted_at, not Windows' InstallDate (L00d: the lab clock
		// and the real clock differ, and the ledger's times must stay on one clock).
		if err := m.Ledger.MarkSnapshotActive(wctx, token, snap.ID, snap.DevicePath, m.Now()); err != nil {
			// The ID cannot be recorded: remove the snapshot now so nothing unrecorded survives.
			derr := m.VSS.DeleteSnapshot(wctx, snap.ID)
			return winsys.Snapshot{}, fmt.Errorf("%w: record ID %s: %v (deleted again: %v)", ErrLedger, snap.ID, err, derr == nil)
		}
	}
	if cerr != nil {
		if snap.ID != "" {
			_ = m.deleteRecorded(wctx, snap.ID, snap.DevicePath, "unusable: "+cerr.Error())
		} else if !outcomeUnknown(cerr) {
			// Windows made nothing: close the intent now. After a timeout the row stays 'creating' and is
			// closed as abandoned (with suspects reported) once it is stale.
			if err := m.Ledger.AbandonSnapshotIntent(wctx, token, m.Now(), "create failed: "+cerr.Error()); err != nil {
				return winsys.Snapshot{}, fmt.Errorf("%w: close intent: %v (create: %v)", ErrLedger, err, cerr)
			}
		}
		return winsys.Snapshot{}, cerr
	}
	if snap.Volume != "" && !winsys.SameVolume(snap.Volume, vi.GUIDPath) {
		_ = m.deleteRecorded(wctx, snap.ID, snap.DevicePath, "wrong volume "+snap.Volume)
		return winsys.Snapshot{}, fmt.Errorf("%w: asked %s, got %s", ErrWrongVolume, vi.GUIDPath, snap.Volume)
	}
	return snap, nil
}

// Exists reports whether the lease's snapshot is still listed by Windows (it can be dropped mid-run when
// its storage runs out, B5). A FromDrive lease returns ErrNoSnapshot. An error is never reported as false.
func (l *Lease) Exists(ctx context.Context) (bool, error) {
	if l.FromDrive || l.Snapshot.ID == "" {
		return false, ErrNoSnapshot
	}
	return l.m.VSS.SnapshotExists(ctx, l.Snapshot.ID)
}

// Release deletes the snapshot and marks it deleted. It is safe to call more than once (after a success
// it does nothing; after a failure it tries again), and it works with a cancelled run context: it uses a
// fresh context with its own limit. A failed release leaves the row open for CleanLeftovers.
func (l *Lease) Release(ctx context.Context) error {
	if l == nil || l.FromDrive || l.Snapshot.ID == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return nil
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), orDefault(l.m.ReleaseTimeout, DefaultReleaseTimeout))
	defer cancel()
	if err := l.m.deleteRecorded(rctx, l.Snapshot.ID, l.Snapshot.DevicePath, "released"); err != nil {
		l.m.log().Warn("snapshot release failed; left for cleanup", "shadow_id", l.Snapshot.ID, "err", err)
		return err
	}
	l.released = true
	l.m.log().Info("snapshot released", "shadow_id", l.Snapshot.ID)
	return nil
}
