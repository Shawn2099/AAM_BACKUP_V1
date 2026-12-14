package snap

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
	"aam/internal/winsys"
)

const (
	vGUID = `\\?\Volume{11111111-2222-3333-4444-555555555555}\`
	oGUID = `\\?\Volume{99999999-2222-3333-4444-555555555555}\`
	src   = `E:\Accounts`
)

var t0 = time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)

// clock is a settable clock.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// ledger wraps the real store with failure switches.
type ledger struct {
	*store.DB
	failBegin, failActive, failRead bool
}

func (l *ledger) BeginSnapshot(ctx context.Context, v string, r *int64, at time.Time) (string, error) {
	if l.failBegin {
		return "", errors.New("disk full")
	}
	return l.DB.BeginSnapshot(ctx, v, r, at)
}

func (l *ledger) MarkSnapshotActive(ctx context.Context, tok, id, dev string, at time.Time) error {
	if l.failActive {
		return errors.New("database is locked")
	}
	return l.DB.MarkSnapshotActive(ctx, tok, id, dev, at)
}

func (l *ledger) OpenSnapshots(ctx context.Context) ([]store.SnapshotRow, error) {
	if l.failRead {
		return nil, errors.New("disk I/O error")
	}
	return l.DB.OpenSnapshots(ctx)
}

type env struct {
	fake   *winsys.FakeSnapshots
	led    *ledger
	clk    *clock
	m      *Manager
	sleeps []time.Duration
}

func newEnv(t *testing.T) *env {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	e := &env{clk: &clock{t: t0}, led: &ledger{DB: db}}
	vol := winsys.VolumeInfo{RealPath: src, Mount: `E:\`, GUIDPath: vGUID, Serial: 0x1A2B3C4D, FileSystem: "NTFS", DriveType: "fixed"}
	root := vol
	root.SourcePath, root.RealPath = `E:\`, `E:\`
	e.fake = &winsys.FakeSnapshots{Volumes: map[string]winsys.VolumeInfo{src: vol, `E:\`: root}, Now: e.clk.now}
	e.m = &Manager{VSS: e.fake, Ledger: e.led, Now: e.clk.now, Sleep: func(_ context.Context, d time.Duration) error {
		e.sleeps = append(e.sleeps, d)
		return nil
	}}
	return e
}

func (e *env) rows(t *testing.T) []store.SnapshotRow {
	t.Helper()
	rows, err := e.led.SnapshotRows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (e *env) creates() int {
	n := 0
	for _, c := range e.fake.Calls {
		if strings.HasPrefix(c, "create ") {
			n++
		}
	}
	return n
}

func states(rows []store.SnapshotRow) string {
	var s []string
	for _, r := range rows {
		s = append(s, string(r.State))
	}
	return strings.Join(s, ",")
}

func busy() error    { return &winsys.SnapError{Kind: winsys.ErrSnapBusy, RV: 9} }
func noSpace() error { return &winsys.SnapError{Kind: winsys.ErrSnapNoSpace, RV: 6} }
func unavailable() error {
	return &winsys.SnapError{Kind: winsys.ErrSnapUnavailable, RV: -1, Text: "Initialization failure"}
}

// The ledger's created_at is on the program's clock (as intent_at and deleted_at are), not Windows'
// InstallDate: in the lab (L00d) the two clocks differ by days.
func TestCreatedAtUsesProgramClock(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	windows := t0.Add(-40 * 24 * time.Hour)
	e.fake.Now = func() time.Time { return windows }
	l, err := e.m.Acquire(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if l.Snapshot.CreatedAt.Equal(t0) {
		t.Fatal("test setup: the fake VSS must report a different creation time")
	}
	r := e.rows(t)
	if len(r) != 1 || r[0].CreatedAt == nil || !r[0].CreatedAt.Equal(t0) || !r[0].IntentAt.Equal(t0) {
		t.Fatalf("rows = %+v, want intent_at and created_at %s", r, t0)
	}
	e.clk.t = t0.Add(time.Minute)
	if err := l.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t); r[0].DeletedAt == nil || !r[0].DeletedAt.Equal(t0.Add(time.Minute)) || !r[0].CreatedAt.Equal(t0) {
		t.Fatalf("after release rows = %+v", r)
	}
}

func TestAcquireReleaseHappyPath(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	l, err := e.m.AcquireForRun(ctx, src, 0)
	if err == nil {
		t.Fatal("run id 0 has no runs row; the foreign key must refuse it")
	}
	l, err = e.m.Acquire(ctx, src)
	if err != nil || l.FromDrive || l.Serial != "1A2B-3C4D" {
		t.Fatalf("Acquire = (%+v, %v)", l, err)
	}
	if want := l.Snapshot.DevicePath + `\Accounts`; l.ReadPath != want {
		t.Fatalf("ReadPath = %q, want %q", l.ReadPath, want)
	}
	if r := e.rows(t); states(r) != "active" || r[0].ShadowID != l.Snapshot.ID || r[0].Volume != vGUID {
		t.Fatalf("rows = %+v", r)
	}
	if ex, err := l.Exists(ctx); !ex || err != nil {
		t.Fatalf("Exists = (%v, %v)", ex, err)
	}
	if err := l.Release(ctx); err != nil {
		t.Fatal(err)
	}
	calls := len(e.fake.Calls)
	if err := l.Release(ctx); err != nil || len(e.fake.Calls) != calls {
		t.Fatalf("second Release = %v, calls %d -> %d", err, calls, len(e.fake.Calls))
	}
	if r := e.rows(t); r[0].State != store.SnapDeleted || r[0].Note != "released" || len(e.fake.Listed()) != 0 {
		t.Fatalf("after release rows = %+v listed %v", r, e.fake.Listed())
	}
	if ex, err := l.Exists(ctx); ex || err != nil {
		t.Fatalf("Exists after release = (%v, %v)", ex, err)
	}
}

func TestAcquireVolumeRoot(t *testing.T) {
	e := newEnv(t)
	l, err := e.m.Acquire(context.Background(), `E:\`)
	if err != nil || !strings.HasSuffix(l.ReadPath, `\`) || l.ReadPath != l.Snapshot.DevicePath+`\` {
		t.Fatalf("root lease = (%+v, %v)", l, err)
	}
}

func TestAcquireRetries(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		errs      []error
		creates   int
		fromDrive bool
		kind      error
		rows      string
	}{
		{"busy then ok", []error{busy()}, 2, false, nil, "abandoned,active"},
		{"busy twice", []error{busy(), busy()}, 2, true, winsys.ErrSnapBusy, "abandoned,abandoned"},
		{"no space twice", []error{noSpace(), noSpace()}, 2, true, winsys.ErrSnapNoSpace, "abandoned,abandoned"},
		{"unavailable twice", []error{unavailable(), unavailable()}, 2, true, winsys.ErrSnapUnavailable, "abandoned,abandoned"},
		{"other then ok", []error{&winsys.ErrSnapOther{RV: 12, Text: "provider failure"}}, 2, false, nil, "abandoned,active"},
		// Made but no device path: the ID is recorded, deleted, and the retry makes a usable one.
		{"no device then ok", []error{winsys.ErrSnapNoDevice}, 2, false, nil, "deleted,active"},
		// Unknown outcome: no retry; the intent stays 'creating' until it is stale.
		{"timeout", []error{winsys.ErrFakeOrphan}, 1, true, winsys.ErrSnapTimeout, "creating"},
		{"unreadable output", []error{&winsys.SnapError{Kind: winsys.ErrSnapOutput, RV: -1}}, 1, true, winsys.ErrSnapOutput, "creating"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.fake.CreateErrs = c.errs
			l, err := e.m.Acquire(ctx, src)
			if err != nil {
				t.Fatal(err)
			}
			if e.creates() != c.creates || l.FromDrive != c.fromDrive {
				t.Fatalf("creates %d fromDrive %v, want %d %v (attempts %v)", e.creates(), l.FromDrive, c.creates, c.fromDrive, l.Attempts)
			}
			if c.creates == 2 && (len(e.sleeps) != 1 || e.sleeps[0] != DefaultRetryWait) {
				t.Fatalf("sleeps = %v", e.sleeps)
			}
			if c.fromDrive {
				if !errors.Is(l.CreateErr, c.kind) || l.ReadPath != src || l.CannotSnapshot != "" {
					t.Fatalf("lease = %+v", l)
				}
				if _, err := l.Exists(ctx); !errors.Is(err, ErrNoSnapshot) {
					t.Fatalf("Exists on drive lease = %v", err)
				}
				if err := l.Release(ctx); err != nil {
					t.Fatalf("Release on drive lease = %v", err)
				}
			}
			if got := states(e.rows(t)); got != c.rows {
				t.Fatalf("rows = %s, want %s", got, c.rows)
			}
		})
	}
}

func TestAcquireCannotSnapshot(t *testing.T) {
	e := newEnv(t)
	e.fake.Volumes[`\\nas\share`] = winsys.VolumeInfo{SourcePath: `\\nas\share`, DriveType: "remote", CannotSnapshot: winsys.CannotSnapshotNetwork}
	l, err := e.m.Acquire(context.Background(), `\\nas\share`)
	if err != nil || !l.FromDrive || l.CannotSnapshot != winsys.CannotSnapshotNetwork || l.CreateErr != nil || l.ReadPath != `\\nas\share` || l.Serial != "" {
		t.Fatalf("lease = (%+v, %v)", l, err)
	}
	if e.creates() != 0 || len(e.rows(t)) != 0 {
		t.Fatalf("creates %d rows %d", e.creates(), len(e.rows(t)))
	}
	// A junction source that falls back reads the resolved target, as a snapshot lease would.
	e.fake.Volumes[`C:\link`] = winsys.VolumeInfo{SourcePath: `C:\link`, RealPath: src, Mount: `E:\`, GUIDPath: vGUID, FileSystem: "NTFS", DriveType: "fixed"}
	e.fake.CreateErrs = []error{busy(), busy()}
	if l, err := e.m.Acquire(context.Background(), `C:\link`); err != nil || !l.FromDrive || l.ReadPath != src || l.Source != `C:\link` {
		t.Fatalf("junction fallback lease = (%+v, %v)", l, err)
	}
	if l, err := e.m.Acquire(context.Background(), `C:\link`); err != nil || l.FromDrive || l.ReadPath != l.Snapshot.DevicePath+`\Accounts` {
		t.Fatalf("junction snapshot lease = (%+v, %v)", l, err)
	}
	if _, err := e.m.Acquire(context.Background(), `F:\missing`); !errors.Is(err, ErrSourceVolume) {
		t.Fatalf("missing source = %v", err)
	}
}

func TestLedgerFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("intent not written: nothing created", func(t *testing.T) {
		e := newEnv(t)
		e.led.failBegin = true
		if _, err := e.m.Acquire(ctx, src); !errors.Is(err, ErrLedger) || e.creates() != 0 {
			t.Fatalf("err %v creates %d", err, e.creates())
		}
	})
	t.Run("ID not written: snapshot deleted again", func(t *testing.T) {
		e := newEnv(t)
		e.led.failActive = true
		if _, err := e.m.Acquire(ctx, src); !errors.Is(err, ErrLedger) || e.creates() != 1 || len(e.fake.Listed()) != 0 {
			t.Fatalf("err %v creates %d listed %v", err, e.creates(), e.fake.Listed())
		}
	})
	t.Run("ledger unreadable", func(t *testing.T) {
		e := newEnv(t)
		e.led.failRead = true
		if _, err := e.m.Acquire(ctx, src); !errors.Is(err, ErrLedger) || e.creates() != 0 {
			t.Fatalf("err %v", err)
		}
	})
}

// TestCleanLeftovers covers the crash windows: each "crash" is simulated by not calling the next step.
func TestCleanLeftovers(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)

	foreignBefore := e.fake.AddForeign(vGUID) // e.g. Previous Versions, made earlier
	vol := e.fake.Volumes[src]
	// 1. Crash after the snapshot was recorded, before Release: an active row.
	leftover, err := e.m.createOnce(ctx, vol, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 2. Crash after Release deleted it but before the row was marked: active row, snapshot gone.
	gone, _ := e.m.createOnce(ctx, vol, nil)
	e.fake.Drop(gone.ID)
	// 3. Crash between create and recording the ID: intent row, snapshot made and listed (orphan).
	e.fake.CreateErrs = []error{winsys.ErrFakeOrphan}
	if _, err := e.m.createOnce(ctx, vol, nil); !errors.Is(err, winsys.ErrSnapTimeout) {
		t.Fatalf("orphan create = %v", err)
	}
	orphan := e.fake.Listed()[len(e.fake.Listed())-1]
	// Another product's snapshot of the same volume in the same minutes, and one of another volume.
	foreignSame := e.fake.AddForeign(vGUID)
	foreignOther := e.fake.AddForeign(oGUID)
	// 4. Crash right after the intent was written, before Windows was asked: a fresh intent.
	e.clk.t = t0.Add(2 * time.Minute)
	if _, err := e.led.BeginSnapshot(ctx, vGUID, nil, e.clk.t); err != nil {
		t.Fatal(err)
	}

	// Next start, 3 minutes later: the intents are not stale yet.
	e.clk.t = t0.Add(5 * time.Minute)
	m2 := &Manager{VSS: e.fake, Ledger: e.led, Now: e.clk.now}
	rep, err := m2.CleanLeftovers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Deleted) != 2 || rep.Pending != 2 || len(rep.Abandoned) != 0 || len(rep.Failed) != 0 {
		t.Fatalf("first clean = %+v", rep)
	}
	if rep.Deleted[0] != leftover.ID || rep.Deleted[1] != gone.ID {
		t.Fatalf("deleted = %v", rep.Deleted)
	}

	// Later: the intents are stale and closed; the orphan and the foreign snapshot of the same volume and
	// time are reported as suspects; nothing that was not recorded is deleted.
	e.clk.t = t0.Add(30 * time.Minute)
	rep, err = m2.CleanLeftovers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Abandoned) != 2 || rep.Pending != 0 || len(rep.Deleted) != 0 {
		t.Fatalf("second clean = %+v", rep)
	}
	sus := map[string]bool{}
	for _, s := range rep.Suspects {
		sus[s.ID] = true
	}
	if !sus[orphan] || !sus[foreignSame.ID] || sus[foreignOther.ID] {
		t.Fatalf("suspects = %+v", rep.Suspects)
	}
	listed := strings.Join(e.fake.Listed(), " ")
	for _, id := range []string{foreignBefore.ID, orphan, foreignSame.ID, foreignOther.ID} {
		if !strings.Contains(listed, id) {
			t.Fatalf("%s was deleted; listed %s", id, listed)
		}
	}
	if strings.Contains(listed, leftover.ID) {
		t.Fatal("recorded leftover still listed")
	}
	if open, _ := e.led.OpenSnapshots(ctx); len(open) != 0 {
		t.Fatalf("open rows = %+v", open)
	}
	for _, c := range e.fake.Calls {
		if c == "delete "+orphan || c == "delete "+foreignSame.ID || c == "delete "+foreignBefore.ID || c == "delete "+foreignOther.ID {
			t.Fatalf("unrecorded snapshot delete attempted: %s", c)
		}
	}
}

func TestCleanupDeleteFailureKeepsRow(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	l, _ := e.m.Acquire(ctx, src)
	e.fake.DeleteErrs = []error{errors.New("vss busy")}
	rep, err := e.m.CleanLeftovers(ctx)
	if err != nil || len(rep.Failed) != 1 || rep.Failed[0].ShadowID != l.Snapshot.ID {
		t.Fatalf("rep = %+v err %v", rep, err)
	}
	if open, _ := e.led.OpenSnapshots(ctx); len(open) != 1 || open[0].State != store.SnapActive {
		t.Fatalf("open = %+v", open)
	}
	if rep, _ = e.m.CleanLeftovers(ctx); len(rep.Deleted) != 1 {
		t.Fatalf("retry = %+v", rep)
	}
}

func TestReleaseCancelledAndRetried(t *testing.T) {
	e := newEnv(t)
	l, err := e.m.Acquire(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.fake.DeleteErrs = []error{errors.New("timeout")}
	if err := l.Release(ctx); err == nil {
		t.Fatal("scripted failure not reported")
	}
	if err := l.Release(ctx); err != nil {
		t.Fatalf("second Release with cancelled run context = %v", err)
	}
	if len(e.fake.Listed()) != 0 {
		t.Fatalf("listed = %v", e.fake.Listed())
	}
}

func TestExistsAfterDropAndListError(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	l, _ := e.m.Acquire(ctx, src)
	e.fake.ListErrs = []error{errors.New("rpc unavailable")}
	if ex, err := l.Exists(ctx); err == nil || ex {
		t.Fatalf("list error = (%v, %v)", ex, err)
	}
	e.fake.Drop(l.Snapshot.ID) // storage ran out mid-run (B5)
	if ex, err := l.Exists(ctx); ex || err != nil {
		t.Fatalf("dropped = (%v, %v)", ex, err)
	}
	// Release of a dropped snapshot is success (missing ID) and closes the row.
	if err := l.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if open, _ := e.led.OpenSnapshots(ctx); len(open) != 0 {
		t.Fatalf("open = %+v", open)
	}
}

func TestWrongVolumeIsDeleted(t *testing.T) {
	e := newEnv(t)
	wrong := &wrongVolume{FakeSnapshots: e.fake}
	e.m.VSS = wrong
	l, err := e.m.Acquire(context.Background(), src)
	if err != nil || !l.FromDrive || !errors.Is(l.CreateErr, ErrWrongVolume) || len(e.fake.Listed()) != 0 {
		t.Fatalf("lease %+v err %v listed %v", l, err, e.fake.Listed())
	}
	if got := states(e.rows(t)); got != "deleted,deleted" {
		t.Fatalf("rows = %s", got)
	}
}

type wrongVolume struct{ *winsys.FakeSnapshots }

func (w *wrongVolume) CreateSnapshot(ctx context.Context, v string) (winsys.Snapshot, error) {
	return w.FakeSnapshots.CreateSnapshot(ctx, oGUID)
}
