package store_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
	"aam/internal/store"
)

// maxStartedRun inserts one backup row for target with the given scheduled_for. When started is nil the
// row stays QUEUED (started_at NULL); otherwise it is moved to RUNNING with that started_at.
func maxStartedRun(t *testing.T, db *store.DB, target string, seq int, started *time.Time) int64 {
	t.Helper()
	ctx := context.Background()
	sched := time.Date(2025, time.January, 1, 0, 0, seq, 0, buildinfo.IST())
	var id int64
	err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       target,
			Trigger:      "manual",
			ScheduledFor: sched,
			Status:       string(status.Queued),
			AppVersion:   "2.0.0",
		})
		if err != nil || started == nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{
			StartedAt: *started,
			BootID:    buildinfo.TS(*started),
			PID:       1234,
			RunDir:    `C:\ProgramData\AAM\run_logs\run`,
		})
	})
	if err != nil {
		t.Fatalf("insert run seq=%d: %v", seq, err)
	}
	return id
}

// istTime builds a whole-second IST instant for the MaxStartedAt cases.
func istTime(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, buildinfo.IST())
}

// assertMaxStarted fails unless got is non-nil, equals want as an instant, and is reported in IST.
func assertMaxStarted(t *testing.T, label string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: MaxStartedAt = nil, want %s", label, want.Format(time.RFC3339))
	}
	if !got.Equal(want) {
		t.Fatalf("%s: MaxStartedAt = %s, want %s", label, got.Format(time.RFC3339), want.Format(time.RFC3339))
	}
	if _, off := got.Zone(); off != 5*3600+30*60 {
		t.Fatalf("%s: MaxStartedAt offset = %d s, want +05:30 (19800 s)", label, off)
	}
}

func TestSTO054_MaxStartedAtEmptyTable(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	for _, exclude := range []int64{0, 7} {
		got, err := db.MaxStartedAt(ctx, exclude)
		if err != nil || got != nil {
			t.Fatalf("empty table exclude=%d: got=%v err=%v, want nil, nil", exclude, got, err)
		}
	}
}

func TestSTO054_MaxStartedAtSkipsNullAndEmpty(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	// A QUEUED row has started_at NULL.
	maxStartedRun(t, db, "cloud", 1, nil)
	// A row whose started_at was blanked to '' must also be ignored.
	blank := maxStartedRun(t, db, "cloud", 2, nil)
	if err := db.ExecWriterForTest(ctx, `UPDATE runs SET started_at = '' WHERE id = ?`, blank); err != nil {
		t.Fatalf("blank started_at: %v", err)
	}

	got, err := db.MaxStartedAt(ctx, 0)
	if err != nil || got != nil {
		t.Fatalf("only NULL and '' rows: got=%v err=%v, want nil, nil", got, err)
	}

	want := istTime(2026, time.November, 29, 9, 30, 0)
	maxStartedRun(t, db, "cloud", 3, &want)
	got, err = db.MaxStartedAt(ctx, 0)
	if err != nil {
		t.Fatalf("MaxStartedAt: %v", err)
	}
	assertMaxStarted(t, "NULL and '' ignored", got, want)
}

func TestSTO054_MaxStartedAtAcrossYearBoundary(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	// Inserted out of order on purpose: the newest value must win by time, not by id.
	dec31 := istTime(2026, time.December, 31, 23, 59, 59)
	jun15 := istTime(2026, time.June, 15, 8, 0, 0)
	jan1 := istTime(2027, time.January, 1, 0, 0, 0)
	dec31Prev := istTime(2026, time.December, 31, 23, 59, 58)

	dec31ID := maxStartedRun(t, db, "cloud", 1, &dec31)
	maxStartedRun(t, db, "cloud", 2, &jun15)
	jan1ID := maxStartedRun(t, db, "cloud", 3, &jan1)
	maxStartedRun(t, db, "cloud", 4, &dec31Prev)

	got, err := db.MaxStartedAt(ctx, 0)
	if err != nil {
		t.Fatalf("MaxStartedAt(0): %v", err)
	}
	assertMaxStarted(t, "year boundary", got, jan1)

	got, err = db.MaxStartedAt(ctx, jan1ID)
	if err != nil {
		t.Fatalf("MaxStartedAt(jan1 id): %v", err)
	}
	assertMaxStarted(t, "year boundary excluding 2027-01-01", got, dec31)

	got, err = db.MaxStartedAt(ctx, dec31ID)
	if err != nil {
		t.Fatalf("MaxStartedAt(dec31 id): %v", err)
	}
	assertMaxStarted(t, "year boundary excluding 2026-12-31 23:59:59", got, jan1)
}

func TestSTO054_MaxStartedAtSecondPrecision(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	// 9 vs 10 in the seconds field: a naive text compare on the wrong width would pick 09.
	s09 := istTime(2026, time.November, 29, 10, 0, 9)
	s10 := istTime(2026, time.November, 29, 10, 0, 10)
	before := istTime(2026, time.November, 29, 9, 59, 59)

	maxStartedRun(t, db, "cloud", 1, &s09)
	id10 := maxStartedRun(t, db, "cloud", 2, &s10)
	maxStartedRun(t, db, "cloud", 3, &before)

	got, err := db.MaxStartedAt(ctx, 0)
	if err != nil {
		t.Fatalf("MaxStartedAt(0): %v", err)
	}
	assertMaxStarted(t, "one-second difference", got, s10)

	got, err = db.MaxStartedAt(ctx, id10)
	if err != nil {
		t.Fatalf("MaxStartedAt(id10): %v", err)
	}
	assertMaxStarted(t, "one-second difference excluding :10", got, s09)
}

func TestSTO061_MaxStartedAtExcludesOwnRow(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	older := istTime(2027, time.January, 1, 9, 0, 5)
	other := istTime(2026, time.November, 1, 6, 0, 0)
	own := istTime(2027, time.January, 2, 10, 0, 0)

	olderID := maxStartedRun(t, db, "local", 1, &older)
	maxStartedRun(t, db, "cloud", 2, &other)
	ownID := maxStartedRun(t, db, "cloud", 3, &own)

	got, err := db.MaxStartedAt(ctx, ownID)
	if err != nil {
		t.Fatalf("MaxStartedAt(own): %v", err)
	}
	assertMaxStarted(t, "own row excluded", got, older)

	got, err = db.MaxStartedAt(ctx, 0)
	if err != nil {
		t.Fatalf("MaxStartedAt(0): %v", err)
	}
	assertMaxStarted(t, "no exclusion", got, own)

	// An id that matches no row excludes nothing.
	got, err = db.MaxStartedAt(ctx, ownID+1000)
	if err != nil {
		t.Fatalf("MaxStartedAt(absent id): %v", err)
	}
	assertMaxStarted(t, "absent id excludes nothing", got, own)

	got, err = db.MaxStartedAt(ctx, olderID)
	if err != nil {
		t.Fatalf("MaxStartedAt(older id): %v", err)
	}
	assertMaxStarted(t, "older id excluded", got, own)
}

func TestSTO061_MaxStartedAtOnlyExcludedRowIsNil(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	started := istTime(2026, time.November, 29, 8, 15, 0)
	ownID := maxStartedRun(t, db, "cloud", 1, &started)

	got, err := db.MaxStartedAt(ctx, ownID)
	if err != nil || got != nil {
		t.Fatalf("only own row excluded: got=%v err=%v, want nil, nil", got, err)
	}

	got, err = db.MaxStartedAt(ctx, 0)
	if err != nil {
		t.Fatalf("MaxStartedAt(0): %v", err)
	}
	assertMaxStarted(t, "only row, no exclusion", got, started)
}
