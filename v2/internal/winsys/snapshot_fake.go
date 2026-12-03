package winsys

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// FakeSnapshots is a scripted, in-memory Snapshots for tests (it starts nothing). Snapshots it "creates"
// are listed until deleted; others can be added with AddForeign. Each queue is consumed one entry per call;
// an empty queue means success.
type FakeSnapshots struct {
	mu sync.Mutex

	// Volumes maps a source path to its VolumeInfo; a path not in the map gives VolumeErr or an error.
	Volumes   map[string]VolumeInfo
	VolumeErr error

	// CreateErrs scripts create results: nil = success; ErrSnapNoDevice = made but no device path (the
	// snapshot exists and its ID is returned); ErrFakeOrphan = made but the ID is lost (as when the
	// process dies right after Windows made it); anything else = failure with nothing made.
	CreateErrs []error
	ListErrs   []error
	DeleteErrs []error // a scripted delete error leaves the snapshot listed

	// Now gives CreatedAt; nil means a fixed clock.
	Now func() time.Time

	snaps map[string]SnapshotInfo
	order []string
	next  int
	// Calls records each call as "create <vol>", "list", "exists <id>", "delete <id>", "volume <path>".
	Calls []string
}

// ErrFakeOrphan scripts a create that leaves a snapshot whose ID the caller never learns.
var ErrFakeOrphan = errors.New("fake: snapshot made, caller died before learning its ID")

var _ Snapshots = (*FakeSnapshots)(nil)

func (f *FakeSnapshots) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Date(2026, 12, 3, 17, 30, 0, 0, time.UTC)
}

func (f *FakeSnapshots) init() {
	if f.snaps == nil {
		f.snaps = map[string]SnapshotInfo{}
	}
}

func pop(q *[]error) error {
	if len(*q) == 0 {
		return nil
	}
	e := (*q)[0]
	*q = (*q)[1:]
	return e
}

// VolumeOf returns the scripted volume of path.
func (f *FakeSnapshots) VolumeOf(path string) (VolumeInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "volume "+path)
	if v, ok := f.Volumes[path]; ok {
		return v, nil
	}
	if f.VolumeErr != nil {
		return VolumeInfo{}, f.VolumeErr
	}
	return VolumeInfo{}, fmt.Errorf("fake: no volume scripted for %s", path)
}

func (f *FakeSnapshots) add(volume string) SnapshotInfo {
	f.init()
	f.next++
	id := fmt.Sprintf("{00000000-0000-0000-0000-%012d}", f.next)
	s := SnapshotInfo{ID: id, Volume: volume, DevicePath: fmt.Sprintf(`\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy%d`, f.next), CreatedAt: f.now()}
	f.snaps[id] = s
	f.order = append(f.order, id)
	return s
}

// CreateSnapshot follows CreateErrs.
func (f *FakeSnapshots) CreateSnapshot(ctx context.Context, volume string) (Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "create "+volume)
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	err := pop(&f.CreateErrs)
	switch {
	case err == nil:
		s := f.add(volume)
		return Snapshot{ID: s.ID, DevicePath: s.DevicePath, Volume: volume, CreatedAt: s.CreatedAt}, nil
	case errors.Is(err, ErrSnapNoDevice):
		s := f.add(volume)
		return Snapshot{ID: s.ID}, err
	case errors.Is(err, ErrFakeOrphan):
		f.add(volume)
		return Snapshot{}, &SnapError{Kind: ErrSnapTimeout, RV: -1, Text: "fake orphan"}
	}
	return Snapshot{}, err
}

// AddForeign adds a snapshot this program did not make (another product, Previous Versions, by hand).
func (f *FakeSnapshots) AddForeign(volume string) SnapshotInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.add(volume)
}

// Drop removes a snapshot as Windows would when its storage runs out (no call is recorded).
func (f *FakeSnapshots) Drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()
	delete(f.snaps, strings.ToUpper(id))
}

// ListSnapshots lists the fake's snapshots in creation order.
func (f *FakeSnapshots) ListSnapshots(ctx context.Context) ([]SnapshotInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "list")
	return f.listLocked(ctx)
}

func (f *FakeSnapshots) listLocked(ctx context.Context) ([]SnapshotInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := pop(&f.ListErrs); err != nil {
		return nil, err
	}
	f.init()
	var out []SnapshotInfo
	for _, id := range f.order {
		if s, ok := f.snaps[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// SnapshotExists reports whether id is listed.
func (f *FakeSnapshots) SnapshotExists(ctx context.Context, id string) (bool, error) {
	nid, err := NormalizeShadowID(id)
	if err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "exists "+nid)
	list, err := f.listLocked(ctx)
	if err != nil {
		return false, err
	}
	return listed(list, nid), nil
}

// DeleteSnapshot follows DeleteErrs; a missing ID is success.
func (f *FakeSnapshots) DeleteSnapshot(ctx context.Context, id string) error {
	nid, err := NormalizeShadowID(id)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "delete "+nid)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := pop(&f.DeleteErrs); err != nil {
		return err
	}
	f.init()
	delete(f.snaps, nid)
	return nil
}

// ShadowStorage reports nothing.
func (f *FakeSnapshots) ShadowStorage(context.Context, string) ([]ShadowStorageInfo, error) {
	return nil, nil
}

// Listed returns the IDs currently listed (for test assertions).
func (f *FakeSnapshots) Listed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()
	var out []string
	for _, id := range f.order {
		if _, ok := f.snaps[id]; ok {
			out = append(out, id)
		}
	}
	return out
}
