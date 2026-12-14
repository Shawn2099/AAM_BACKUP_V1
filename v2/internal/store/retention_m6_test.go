package store

// ---------------------------------------------------------------------------
// M6-C06 store tests: run-row reads for the audit and the report (02 s3.3; M6.md row C06).
// Covered here: STO-038 (BackupRowsNewestFirst: excludes MISSED, RETIRED and non-terminal rows) and
// STO-039 (RowsInPeriod: half-open on scheduled_for).
//
// Package store (not store_test), because the compile-only stub block at the bottom declares the two new
// methods on *DB and *Tx, and Go only allows methods in the package that owns the type. Same convention as
// dashboard_reads_test.go. Real SQLite in t.TempDir with the real migrations; rows go in through the
// production InsertRun.
// ---------------------------------------------------------------------------

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// ---- helpers ---------------------------------------------------------------------------------------

// m6c06Now is the clock of every store in this file: 2027-01-18 09:00 IST, whole seconds.
var m6c06Now = time.Date(2027, time.January, 18, 9, 0, 0, 0, buildinfo.IST())

// m6c06DB opens a fresh real database in a temp root.
func m6c06DB(t *testing.T) *DB {
	t.Helper()
	db, _, err := Open(context.Background(), OpenOptions{
		Mode: ModeCreate,
		Root: t.TempDir(),
		Now:  func() time.Time { return m6c06Now },
	})
	if err != nil {
		t.Fatalf("Open ModeCreate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// m6c06Row inserts one runs row with the given job, target, fy, trigger, scheduled_for, status and
// status_reason ("" = NULL) through the production InsertRun, and returns its id.
func m6c06Row(t *testing.T, db *DB, job, target, fy, trigger string, sched time.Time, st, reason string) int64 {
	t.Helper()
	ctx := context.Background()
	var sr *string
	if reason != "" {
		sr = &reason
	}
	var ended *time.Time
	if st != "QUEUED" && st != "RUNNING" {
		e := sched.Add(time.Hour)
		ended = &e
	}
	var id int64
	err := db.Write(ctx, func(tx *Tx) error {
		nid, err := tx.InsertRun(ctx, NewRun{
			Job: job, Target: target, FY: fy, Trigger: trigger, ScheduledFor: sched,
			Status: st, StatusReason: sr, EndedAt: ended, AppVersion: "test",
		})
		id = nid
		return err
	})
	if err != nil {
		t.Fatalf("insert %s/%s/%s %s at %s: %v", job, target, fy, st, sched, err)
	}
	return id
}

// m6c06CheckIDs fails unless got holds exactly the want ids, in that order.
func m6c06CheckIDs(t *testing.T, label string, got []Run, want []int64) {
	t.Helper()
	ids := make([]int64, len(got))
	for i, r := range got {
		ids[i] = r.ID
	}
	if len(ids) != len(want) {
		t.Fatalf("%s: got ids %v, want %v", label, ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("%s: got ids %v, want %v", label, ids, want)
		}
	}
}

// ---- STO-038: BackupRowsNewestFirst ----------------------------------------------------------------

// STO-038: BackupRowsNewestFirst excludes MISSED, RETIRED, QUEUED and RUNNING rows, returns the other
// rows of job='backup' for (target, fy) newest id first, and honours limit (0 = no limit).
// Other jobs, other targets and other fys never appear.
func TestSTO038_BackupRowsNewestFirstExcludesMissedRetiredNonTerminal(t *testing.T) {
	ctx := context.Background()

	// Each excluded status alone next to one SUCCESS row: only the SUCCESS row comes back.
	excluded := []struct{ name, st, reason string }{
		{"MISSED", "MISSED", "gap"},
		{"RETIRED", "RETIRED", "folder_retired"},
		{"QUEUED", "QUEUED", ""},
		{"RUNNING", "RUNNING", ""},
	}
	for i, tc := range excluded {
		t.Run("excludes_"+tc.name, func(t *testing.T) {
			db := m6c06DB(t)
			base := m6c06Now.Add(time.Duration(i) * 24 * time.Hour)
			okID := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", base, "SUCCESS", "")
			m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", base.Add(time.Hour), tc.st, tc.reason)

			got, err := db.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 0)
			if err != nil {
				t.Fatalf("BackupRowsNewestFirst: %v", err)
			}
			m6c06CheckIDs(t, "DB variant", got, []int64{okID})
		})
	}

	t.Run("mixed_order_limit_and_scope", func(t *testing.T) {
		db := m6c06DB(t)
		at := func(h int) time.Time { return m6c06Now.Add(time.Duration(h) * time.Hour) }

		success1 := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", at(0), "SUCCESS", "")
		m6c06Row(t, db, "backup", "cloud", "FY26-27", "retry", at(1), "MISSED", "gap")
		failed := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", at(2), "FAILED", "fault")
		m6c06Row(t, db, "backup", "cloud", "FY26-27", "retry", at(3), "QUEUED", "")
		m6c06Row(t, db, "backup", "cloud", "FY26-27", "retry", at(4), "RUNNING", "")
		m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", at(5), "RETIRED", "folder_retired")
		abandoned := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", at(6), "ABANDONED", "crash")
		skipped := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", at(7), "SKIPPED_FILES", "")

		// Rows that must never be returned for (cloud, FY26-27, backup).
		m6c06Row(t, db, "weekly_audit", "cloud", "FY26-27", "scheduled", at(8), "VERIFIED", "")
		m6c06Row(t, db, "backup", "cloud", "FY25-26", "scheduled", at(9), "SUCCESS", "")
		m6c06Row(t, db, "backup", "nas", "FY26-27", "scheduled", at(10), "SUCCESS", "")

		// Newest id first: SKIPPED_FILES, ABANDONED, FAILED, SUCCESS.
		want := []int64{skipped, abandoned, failed, success1}

		got, err := db.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 0)
		if err != nil {
			t.Fatalf("BackupRowsNewestFirst(limit 0): %v", err)
		}
		m6c06CheckIDs(t, "DB variant limit 0", got, want)
		for _, r := range got {
			if r.Job != "backup" || r.Target != "cloud" || r.FY != "FY26-27" {
				t.Fatalf("row %d is %s/%s/%s, want backup/cloud/FY26-27", r.ID, r.Job, r.Target, r.FY)
			}
		}

		// Tx variant inside a write transaction returns the same rows.
		var viaTx []Run
		err = db.Write(ctx, func(tx *Tx) error {
			var err error
			viaTx, err = tx.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 0)
			return err
		})
		if err != nil {
			t.Fatalf("Tx.BackupRowsNewestFirst: %v", err)
		}
		m6c06CheckIDs(t, "Tx variant limit 0", viaTx, want)

		// limit is applied after the ordering: the two newest included rows.
		got2, err := db.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 2)
		if err != nil {
			t.Fatalf("BackupRowsNewestFirst(limit 2): %v", err)
		}
		m6c06CheckIDs(t, "DB variant limit 2", got2, want[:2])
	})
}

// ---- STO-039: RowsInPeriod -------------------------------------------------------------------------

// STO-039: RowsInPeriod is half-open on scheduled_for: a row at from is included, a row at to is
// excluded. Rows are returned ORDER BY scheduled_for, id. Other jobs and other targets are excluded.
func TestSTO039_RowsInPeriodHalfOpen(t *testing.T) {
	ctx := context.Background()
	db := m6c06DB(t)

	from := time.Date(2027, time.January, 18, 0, 0, 0, 0, buildinfo.IST())
	to := from.AddDate(0, 0, 7)

	m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", from.Add(-time.Second), "SUCCESS", "")
	atFrom := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", from, "SUCCESS", "")
	// Inserted out of chronological order on purpose: ORDER BY scheduled_for must sort them, not id.
	late := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", from.Add(2*time.Hour), "FAILED", "fault")
	mid := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", from.Add(time.Hour), "SUCCESS", "")
	// Same scheduled_for as mid, inserted later: ties broken by id.
	midRetry := m6c06Row(t, db, "backup", "cloud", "FY26-27", "retry", from.Add(time.Hour), "FAILED", "fault")
	beforeTo := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", to.Add(-time.Second), "SUCCESS", "")
	atTo := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", to, "SUCCESS", "")
	after := m6c06Row(t, db, "backup", "cloud", "FY26-27", "scheduled", to.Add(time.Second), "SUCCESS", "")

	// Same instant inside the period but another job and another target: must not appear.
	m6c06Row(t, db, "weekly_audit", "cloud", "", "scheduled", from.Add(time.Hour), "VERIFIED", "")
	m6c06Row(t, db, "backup", "nas", "FY26-27", "scheduled", from.Add(time.Hour), "SUCCESS", "")

	got, err := db.RowsInPeriod(ctx, "backup", "cloud", from, to)
	if err != nil {
		t.Fatalf("RowsInPeriod: %v", err)
	}
	m6c06CheckIDs(t, "RowsInPeriod(backup, cloud, [from, to))", got,
		[]int64{atFrom, mid, midRetry, late, beforeTo})

	// The row at to belongs to the next period [to, to+7d), together with the row at to+1s; no overlap
	// with the period above.
	next, err := db.RowsInPeriod(ctx, "backup", "cloud", to, to.AddDate(0, 0, 7))
	if err != nil {
		t.Fatalf("RowsInPeriod next period: %v", err)
	}
	m6c06CheckIDs(t, "next period [to, to+7d)", next, []int64{atTo, after})
}
