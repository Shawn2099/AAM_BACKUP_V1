package store

// ---------------------------------------------------------------------------
// M5-C14 store tests: dashboard reads and the config-change recorder (02 s3.4, s3.5, s3.8, s6.8;
// M5.md row C14). Covered here: STO-040, 046, 049 (QUEUED sub-case), 051, 052 (column named),
// 055 (decisions and config_changes), 056, 057 (bytes unchanged), 058.
// Already green in other files (not repeated here): STO-050 and STO-049 base case (store_m1_test.go
// TestSTO048_049_050_053_055_...), STO-054 and STO-061 (maxstarted_test.go), STO-060 (store_m1_test.go
// TestSTO021_to_036_RunsAndSweep), STO-057 ModeReadOnly open (store_m1_test.go TestSTO005_to_010...).
//
// Package store (not store_test), because the helpers use the package-internal Tx and Write. tempenv imports
// store, so it cannot be used here; the DB is opened with Open(ModeCreate) on a t.TempDir, which is real
// SQLite with the real migrations.
// ---------------------------------------------------------------------------

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// ---- helpers ---------------------------------------------------------------------------------------

// c14Now is the clock of every store in this file: 2027-01-15 13:30 IST, whole seconds.
var c14Now = time.Date(2027, time.January, 15, 13, 30, 0, 0, buildinfo.IST())

// c14DB opens a fresh real database in a temp root and returns it with the root path.
func c14DB(t *testing.T) (*DB, string) {
	t.Helper()
	dir := t.TempDir()
	db, _, err := Open(context.Background(), OpenOptions{
		Mode: ModeCreate,
		Root: dir,
		Now:  func() time.Time { return c14Now },
	})
	if err != nil {
		t.Fatalf("Open ModeCreate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, dir
}

// c14Seed describes one run row. Final "" with Running false leaves the row QUEUED; Running true moves
// it to RUNNING; a terminal Final finishes it (from RUNNING) with Reason and Ended.
type c14Seed struct {
	Job, Target, FY, Trigger string
	PassOrder                int
	Sched                    time.Time
	Deadline                 *time.Time
	Running                  bool
	Final                    string
	Reason                   string
	Ended                    time.Time
}

// c14Insert writes one row through the production InsertRun / MarkRunning / Finish and returns its id.
func c14Insert(t *testing.T, db *DB, s c14Seed) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := db.Write(ctx, func(tx *Tx) error {
		nid, err := tx.InsertRun(ctx, NewRun{
			Job: s.Job, Target: s.Target, FY: s.FY, PassOrder: s.PassOrder, Trigger: s.Trigger,
			ScheduledFor: s.Sched, DeadlineAt: s.Deadline, Status: "QUEUED", AppVersion: "test",
		})
		if err != nil {
			return err
		}
		id = nid
		if !s.Running && s.Final == "" {
			return nil
		}
		if err := tx.MarkRunning(ctx, id, RunStart{StartedAt: s.Sched, BootID: "boot-c14", PID: 1, RunDir: "run"}); err != nil {
			return err
		}
		if s.Final == "" {
			return nil
		}
		return tx.Finish(ctx, id, Terminal{Status: s.Final, StatusReason: s.Reason, EndedAt: s.Ended, DetailPatch: "{}"})
	})
	if err != nil {
		t.Fatalf("seed %+v: %v", s, err)
	}
	return id
}

// c14At is the whole-second instant d after c14Now.
func c14At(d time.Duration) time.Time {
	return c14Now.Add(d).Truncate(time.Second)
}

func c14Ptr(t time.Time) *time.Time { return &t }

// ---- STO-040: HeavyBusy ------------------------------------------------------------------------------

// STO-040: RUNNING audit; QUEUED pass 2 after terminal pass 1; QUEUED only fresh occurrence.
// Expected true, true, false; busy-until = the deadline of the busy occurrence.
func TestSTO040_HeavyBusy(t *testing.T) {
	ctx := context.Background()
	heavy := []string{"backup", "weekly_audit"}

	t.Run("running_audit", func(t *testing.T) {
		db, _ := c14DB(t)
		dl := c14At(6 * time.Hour)
		c14Insert(t, db, c14Seed{
			Job: "weekly_audit", Target: "nas", Trigger: "scheduled", Sched: c14At(0),
			Deadline: c14Ptr(dl), Running: true,
		})
		busy, until, err := db.HeavyBusy(ctx, heavy)
		if err != nil {
			t.Fatalf("HeavyBusy: %v", err)
		}
		if !busy {
			t.Fatalf("busy = false with a RUNNING weekly_audit row, want true")
		}
		if until == nil || !until.Equal(dl) {
			t.Fatalf("busy-until = %v, want the deadline %v", until, dl)
		}
	})

	t.Run("queued_pass2_after_terminal_pass1", func(t *testing.T) {
		db, _ := c14DB(t)
		occ := c14At(0)
		d1 := c14At(6 * time.Hour)
		d2 := c14At(7 * time.Hour)
		c14Insert(t, db, c14Seed{
			Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled", PassOrder: 1,
			Sched: occ, Deadline: c14Ptr(d1), Final: "SUCCESS", Ended: occ.Add(time.Hour),
		})
		c14Insert(t, db, c14Seed{
			Job: "backup", Target: "cloud", FY: "FY27-28", Trigger: "scheduled", PassOrder: 2,
			Sched: occ, Deadline: c14Ptr(d2),
		})
		busy, until, err := db.HeavyBusy(ctx, heavy)
		if err != nil {
			t.Fatalf("HeavyBusy: %v", err)
		}
		if !busy {
			t.Fatalf("busy = false with QUEUED pass 2 after a terminal pass 1, want true")
		}
		if until == nil || !until.Equal(d2) {
			t.Fatalf("busy-until = %v, want MAX(deadline_at) of the occurrence %v", until, d2)
		}
	})

	t.Run("queued_only_fresh_occurrence", func(t *testing.T) {
		db, _ := c14DB(t)
		c14Insert(t, db, c14Seed{
			Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled", PassOrder: 1,
			Sched: c14At(0), Deadline: c14Ptr(c14At(6 * time.Hour)),
		})
		busy, until, err := db.HeavyBusy(ctx, heavy)
		if err != nil {
			t.Fatalf("HeavyBusy: %v", err)
		}
		if busy {
			t.Fatalf("busy = true for a QUEUED fresh occurrence, want false")
		}
		if until != nil {
			t.Fatalf("busy-until = %v for an idle store, want nil", until)
		}
	})

	t.Run("running_light_job_is_not_heavy", func(t *testing.T) {
		db, _ := c14DB(t)
		c14Insert(t, db, c14Seed{
			Job: "weekly_report", Trigger: "scheduled", Sched: c14At(0), Running: true,
		})
		busy, _, err := db.HeavyBusy(ctx, heavy)
		if err != nil {
			t.Fatalf("HeavyBusy: %v", err)
		}
		if busy {
			t.Fatalf("busy = true for a RUNNING weekly_report row, which is not in heavyJobs; want false")
		}
	})
}

// ---- STO-046: RecordConfigChange in one transaction -------------------------------------------------

// STO-046: a save with two schedule jobs writes one config_changes row, both schedule_changed_at
// settings and db_restored_from cleared (empty). When the second setting fails, nothing is written.
func TestSTO046_RecordConfigChangeOneTx(t *testing.T) {
	ctx := context.Background()

	t.Run("commits_row_and_settings", func(t *testing.T) {
		db, _ := c14DB(t)
		if err := db.SetSetting(ctx, KeyDBRestoredFrom, "aam.db.bak-2027-01-01"); err != nil {
			t.Fatal(err)
		}
		at := c14At(0)
		err := db.RecordConfigChange(ctx, ConfigChangeRecord{
			At:    at,
			Actor: "web:admin",
			Changes: []Change{
				{Key: "cloud.schedule", OldValue: "daily 18:00", NewValue: "daily 19:00"},
				{Key: "nas.schedule", OldValue: "daily 20:00", NewValue: "daily 21:00"},
			},
			ScheduleJobs:    []JobTarget{{Job: "backup", Target: "cloud"}, {Job: "backup", Target: "nas"}},
			ClearDBRestored: true,
		})
		if err != nil {
			t.Fatalf("RecordConfigChange: %v", err)
		}
		rows, err := db.ListConfigChanges(ctx, 10)
		if err != nil || len(rows) != 1 {
			t.Fatalf("config_changes rows = %d (err %v), want 1", len(rows), err)
		}
		if rows[0].Actor != "web:admin" || !rows[0].At.Equal(at) {
			t.Errorf("row = actor %q at %v, want web:admin at %v", rows[0].Actor, rows[0].At, at)
		}
		if !strings.Contains(rows[0].DiffJSON, "cloud.schedule") || !strings.Contains(rows[0].DiffJSON, "nas.schedule") {
			t.Errorf("diff_json %q lacks the two changed keys", rows[0].DiffJSON)
		}
		for _, jt := range []string{"backup:cloud", "backup:nas"} {
			got, err := db.GetTime(ctx, "schedule_changed_at:"+jt)
			if err != nil || got == nil || !got.Equal(at) {
				t.Errorf("schedule_changed_at:%s = %v (err %v), want %v", jt, got, err, at)
			}
		}
		if v, _, err := db.GetSetting(ctx, KeyDBRestoredFrom); err != nil || v != "" {
			t.Errorf("db_restored_from = %q (err %v), want empty", v, err)
		}
	})

	t.Run("forced_failure_on_second_setting_writes_nothing", func(t *testing.T) {
		db, _ := c14DB(t)
		if err := db.SetSetting(ctx, KeyDBRestoredFrom, "keep-me"); err != nil {
			t.Fatal(err)
		}
		// Triggers that refuse the second schedule_changed_at key force the failure inside the tx.
		for _, q := range []string{
			`CREATE TRIGGER c14_refuse_second_insert BEFORE INSERT ON settings
			   WHEN NEW.key = 'schedule_changed_at:backup:nas'
			   BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
			`CREATE TRIGGER c14_refuse_second_update BEFORE UPDATE ON settings
			   WHEN NEW.key = 'schedule_changed_at:backup:nas'
			   BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
		} {
			if err := db.ExecWriterForTest(ctx, q); err != nil {
				t.Fatalf("create trigger: %v", err)
			}
		}
		err := db.RecordConfigChange(ctx, ConfigChangeRecord{
			At:      c14At(0),
			Actor:   "web:admin",
			Changes: []Change{{Key: "cloud.schedule", OldValue: "a", NewValue: "b"}},
			ScheduleJobs: []JobTarget{
				{Job: "backup", Target: "cloud"},
				{Job: "backup", Target: "nas"},
			},
			ClearDBRestored: true,
		})
		if err == nil {
			t.Fatalf("RecordConfigChange succeeded although the second setting was refused")
		}
		rows, lerr := db.ListConfigChanges(ctx, 10)
		if lerr != nil || len(rows) != 0 {
			t.Errorf("config_changes rows = %d (err %v) after a failed record, want 0", len(rows), lerr)
		}
		if got, err := db.GetTime(ctx, "schedule_changed_at:backup:cloud"); err != nil || got != nil {
			t.Errorf("schedule_changed_at:backup:cloud = %v (err %v) after a failed record, want unset", got, err)
		}
		if v, _, err := db.GetSetting(ctx, KeyDBRestoredFrom); err != nil || v != "keep-me" {
			t.Errorf("db_restored_from = %q (err %v) after a failed record, want keep-me", v, err)
		}
	})
}

// ---- STO-049 (QUEUED sub-case), STO-051: PurgeRuns rules ----------------------------------------------

// STO-049 sub-cases not in store_m1_test.go: a QUEUED and a RUNNING row older than the cutoff are never
// deleted; the newest good row per (target, fy) survives per target, and the older good row goes.
func TestSTO049_PurgeRunsKeepsQueuedAndNewestGood(t *testing.T) {
	ctx := context.Background()
	db, _ := c14DB(t)
	cutoff := c14At(0)
	old := func(h int) time.Time { return cutoff.Add(-time.Duration(h) * time.Hour) }

	g1 := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
		Sched: old(3), Final: "SUCCESS", Ended: old(3)})
	g2 := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
		Sched: old(2), Final: "SUCCESS", Ended: old(2)})
	nasGood := c14Insert(t, db, c14Seed{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "retry",
		Sched: old(4), Final: "SUCCESS", Ended: old(4)})
	queued := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
		Sched: old(5)})
	running := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
		Sched: old(6), Running: true})

	var n int
	err := db.Write(ctx, func(tx *Tx) error {
		var err error
		n, err = tx.PurgeRuns(ctx, cutoff)
		return err
	})
	if err != nil {
		t.Fatalf("PurgeRuns: %v", err)
	}
	if n != 1 {
		t.Fatalf("PurgeRuns deleted %d rows, want 1 (the older good cloud row only)", n)
	}
	if _, err := db.GetRun(ctx, g1); !errors.Is(err, ErrNotFound) {
		t.Errorf("older good cloud row: GetRun err = %v, want ErrNotFound", err)
	}
	for name, id := range map[string]int64{"newest good cloud": g2, "newest good nas": nasGood,
		"QUEUED": queued, "RUNNING": running} {
		if _, err := db.GetRun(ctx, id); err != nil {
			t.Errorf("%s row %d was purged: %v", name, id, err)
		}
	}
}

// STO-051 (PROPOSED rules 4-5, spec 02 s6.7): the newest scheduled row per (job, target) is kept, and so
// is a row referenced by an open incident (last_run_id). Other old terminal rows are deleted.
func TestSTO051_PurgeRunsKeepsNewestScheduledAndIncidentRows(t *testing.T) {
	ctx := context.Background()
	db, _ := c14DB(t)
	cutoff := c14At(0)
	old := func(h int) time.Time { return cutoff.Add(-time.Duration(h) * time.Hour) }

	olderSched := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
		Sched: old(3), Final: "FAILED", Reason: "fault", Ended: old(3)})
	newestSched := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
		Sched: old(2), Final: "FAILED", Reason: "fault", Ended: old(2)})
	openRef := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
		Sched: old(1), Final: "FAILED", Reason: "fault", Ended: old(1)})
	plain := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
		Sched: old(4), Final: "FAILED", Reason: "fault", Ended: old(4)})

	err := db.Write(ctx, func(tx *Tx) error {
		return tx.PutIncident(ctx, Incident{
			Key: "c14-open", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-SYS-13",
			Job: "backup", Target: "cloud", FY: "FY26-27", OpenedAt: old(1), LastRunID: &openRef,
		})
	})
	if err != nil {
		t.Fatalf("PutIncident: %v", err)
	}

	var n int
	err = db.Write(ctx, func(tx *Tx) error {
		var err error
		n, err = tx.PurgeRuns(ctx, cutoff)
		return err
	})
	if err != nil {
		t.Fatalf("PurgeRuns: %v", err)
	}
	if n != 2 {
		t.Fatalf("PurgeRuns deleted %d rows, want 2 (older scheduled and the unreferenced retry)", n)
	}
	if _, err := db.GetRun(ctx, olderSched); !errors.Is(err, ErrNotFound) {
		t.Errorf("older scheduled row: GetRun err = %v, want ErrNotFound", err)
	}
	if _, err := db.GetRun(ctx, plain); !errors.Is(err, ErrNotFound) {
		t.Errorf("unreferenced retry row: GetRun err = %v, want ErrNotFound", err)
	}
	for name, id := range map[string]int64{"newest scheduled": newestSched, "incident-referenced": openRef} {
		if _, err := db.GetRun(ctx, id); err != nil {
			t.Errorf("%s row %d was purged: %v", name, id, err)
		}
	}
}

// ---- STO-052: ErrBadTimestamp names the column ---------------------------------------------------

// STO-052: a corrupt started_at gives ErrBadTimestamp, and the error names the column.
func TestSTO052_BadTimestampNamesColumn(t *testing.T) {
	ctx := context.Background()
	db, _ := c14DB(t)
	id := c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
		Sched: c14At(0), Final: "SUCCESS", Ended: c14At(time.Hour)})
	if err := db.ExecWriterForTest(ctx, `UPDATE runs SET started_at = 'x' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	_, err := db.GetRun(ctx, id)
	if !errors.Is(err, ErrBadTimestamp) {
		t.Fatalf("GetRun err = %v, want ErrBadTimestamp", err)
	}
	if !strings.Contains(err.Error(), "started_at") {
		t.Errorf("error %q does not name the column started_at", err.Error())
	}
}

// ---- STO-055: PurgeDecisions and PurgeConfigChanges (incidents in store_m1_test.go) ---------------------

// STO-055: closed old incidents go; a terminal old decision goes unless a kept run references it; an
// OPEN old decision stays; a config_changes row older than the cutoff goes and a newer one stays.
func TestSTO055_PurgeDecisionsAndConfigChanges(t *testing.T) {
	ctx := context.Background()
	db, _ := c14DB(t)
	cutoff := c14At(0)
	old := cutoff.Add(-48 * time.Hour)
	fresh := cutoff.Add(time.Hour)

	// Incidents: closed old (purged), closed new (kept), OPEN old (kept).
	closedOld, closedNew := old, fresh
	err := db.Write(ctx, func(tx *Tx) error {
		for _, inc := range []Incident{
			{Key: "c14-closed-old", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-SYS-13", OpenedAt: old, ClosedAt: &closedOld},
			{Key: "c14-closed-new", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-SYS-13", OpenedAt: old, ClosedAt: &closedNew},
			{Key: "c14-open-old", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-SYS-13", OpenedAt: old},
		} {
			if err := tx.PutIncident(ctx, inc); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("PutIncident: %v", err)
	}

	// Decisions: a terminal unreferenced one (purged), an OPEN one (kept), a terminal one referenced by a
	// kept run (kept).
	var terminalOld, openOld, referenced, keptRun int64
	err = db.Write(ctx, func(tx *Tx) error {
		var err error
		if terminalOld, err = tx.CreateDecision(ctx, Decision{Kind: "retire_folder", Target: "cloud", FY: "FY25-26",
			CreatedBy: "web:admin", CreatedAt: old, State: "USED"}); err != nil {
			return err
		}
		if openOld, err = tx.CreateDecision(ctx, Decision{Kind: "allow_deletes", Target: "cloud", FY: "FY26-27",
			CreatedBy: "web:admin", CreatedAt: old, State: "OPEN"}); err != nil {
			return err
		}
		if referenced, err = tx.CreateDecision(ctx, Decision{Kind: "extend_final", Target: "cloud", FY: "FY24-25",
			CreatedBy: "web:admin", CreatedAt: old, State: "USED"}); err != nil {
			return err
		}
		keptRun, err = tx.InsertRun(ctx, NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "manual",
			ScheduledFor: fresh, Status: "QUEUED", AppVersion: "test"})
		if err != nil {
			return err
		}
		return tx.SetDecisionID(ctx, keptRun, referenced)
	})
	if err != nil {
		t.Fatalf("seed decisions: %v", err)
	}

	// config_changes: one old (purged), one new (kept).
	if err := db.RecordConfigChange(ctx, ConfigChangeRecord{At: old, Actor: "web:admin",
		Changes: []Change{{Key: "firm_name", OldValue: "a", NewValue: "b"}}}); err != nil {
		t.Fatalf("RecordConfigChange old: %v", err)
	}
	if err := db.RecordConfigChange(ctx, ConfigChangeRecord{At: fresh, Actor: "web:admin",
		Changes: []Change{{Key: "firm_name", OldValue: "b", NewValue: "c"}}}); err != nil {
		t.Fatalf("RecordConfigChange new: %v", err)
	}

	var nDec, nCfg, nInc int
	err = db.Write(ctx, func(tx *Tx) error {
		var err error
		if nInc, err = tx.PurgeIncidents(ctx, cutoff); err != nil {
			return err
		}
		if nDec, err = tx.PurgeDecisions(ctx, cutoff); err != nil {
			return err
		}
		nCfg, err = tx.PurgeConfigChanges(ctx, cutoff)
		return err
	})
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if nInc != 1 {
		t.Errorf("PurgeIncidents deleted %d, want 1 (the closed old one)", nInc)
	}
	if nDec != 1 {
		t.Errorf("PurgeDecisions deleted %d, want 1 (the terminal unreferenced one)", nDec)
	}
	if nCfg != 1 {
		t.Errorf("PurgeConfigChanges deleted %d, want 1 (the old row)", nCfg)
	}

	if _, err := db.GetDecision(ctx, terminalOld); !errors.Is(err, ErrNotFound) {
		t.Errorf("terminal unreferenced decision: GetDecision err = %v, want ErrNotFound", err)
	}
	for name, id := range map[string]int64{"OPEN old": openOld, "referenced terminal": referenced} {
		if _, err := db.GetDecision(ctx, id); err != nil {
			t.Errorf("%s decision %d was purged: %v", name, id, err)
		}
	}
	for _, key := range []string{"c14-closed-new", "c14-open-old"} {
		if inc, err := db.GetIncident(ctx, key); err != nil || inc == nil {
			t.Errorf("incident %s was purged: %v", key, err)
		}
	}
	if inc, err := db.GetIncident(ctx, "c14-closed-old"); err != nil || inc != nil {
		t.Errorf("closed old incident still present (inc=%v err=%v)", inc, err)
	}
	rows, err := db.ListConfigChanges(ctx, 10)
	if err != nil || len(rows) != 1 || !rows[0].At.Equal(fresh) {
		t.Errorf("config_changes after purge = %d rows (err %v), want the one at %v", len(rows), err, fresh)
	}
}

// ---- STO-056: Incident.Job round trip ----------------------------------------------------------------

// STO-056: PutIncident with Job "report" and Target "" comes back with Job "report".
func TestSTO056_IncidentJobRoundTrip(t *testing.T) {
	ctx := context.Background()
	db, _ := c14DB(t)
	if err := db.PutIncident(ctx, Incident{Key: "c14-report", Class: "run_failed", Kind: "ACTION",
		FaultCode: "AAM-SYS-13", Job: "report", Target: "", OpenedAt: c14At(0)}); err != nil {
		t.Fatalf("PutIncident: %v", err)
	}
	inc, err := db.GetIncident(ctx, "c14-report")
	if err != nil || inc == nil {
		t.Fatalf("GetIncident = (%v, %v)", inc, err)
	}
	if inc.Job != "report" || inc.Target != "" {
		t.Errorf("Job = %q Target = %q, want report and empty", inc.Job, inc.Target)
	}
}

// ---- STO-057: read-only open leaves the file alone ------------------------------------------------

// STO-057: ModeReadOnly on a good DB refuses Write with ErrReadOnly and leaves the bytes unchanged; on a
// damaged DB it answers ErrCorruptNoBackup, changes no bytes and moves nothing aside.
func TestSTO057_ReadOnlyLeavesFileBytesAlone(t *testing.T) {
	ctx := context.Background()
	now := func() time.Time { return c14Now }

	t.Run("good_db_write_refused_bytes_unchanged", func(t *testing.T) {
		dir := t.TempDir()
		db, _, err := Open(ctx, OpenOptions{Mode: ModeCreate, Root: dir, Now: now})
		if err != nil {
			t.Fatalf("Open ModeCreate: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(dir, "aam.db")
		before, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		ro, _, err := Open(ctx, OpenOptions{Mode: ModeReadOnly, Root: dir, Now: now})
		if err != nil {
			t.Fatalf("Open ModeReadOnly: %v", err)
		}
		werr := ro.Write(ctx, func(tx *Tx) error { return nil })
		_ = ro.Close()
		if !errors.Is(werr, ErrReadOnly) {
			t.Fatalf("Write on ModeReadOnly = %v, want ErrReadOnly", werr)
		}
		after, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(before) != string(after) {
			t.Errorf("aam.db bytes changed by a read-only open (%d -> %d bytes)", len(before), len(after))
		}
	})

	t.Run("damaged_db_refused_nothing_moved", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "aam.db")
		if err := os.WriteFile(dbPath, []byte("not a database at all"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := Open(ctx, OpenOptions{Mode: ModeReadOnly, Root: dir, Now: now})
		if !errors.Is(err, ErrCorruptNoBackup) {
			t.Fatalf("Open ModeReadOnly on damaged DB = %v, want ErrCorruptNoBackup", err)
		}
		got, err := os.ReadFile(dbPath)
		if err != nil || string(got) != "not a database at all" {
			t.Errorf("damaged aam.db changed by a read-only open: %q (err %v)", got, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != "aam.db" {
				t.Errorf("read-only open left %q in the root (moved or created)", e.Name())
			}
		}
	})
}

// ---- STO-058: OccurrenceGood (R3 D) -----------------------------------------------------------------------

// STO-058: good when a FAILED row is healed by a later SUCCESS of the same fy; ABANDONED only is not
// good; a FAILED newest row in one of two fys is not good; a RETIRED newest row is skipped (the other
// fy is good); a QUEUED newest row is not good.
func TestSTO058_OccurrenceGood(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		want bool
		seed func(t *testing.T, db *DB, s time.Time)
	}{
		{"failed_then_success_same_fy", true, func(t *testing.T, db *DB, s time.Time) {
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
				Sched: s, Final: "FAILED", Reason: "fault", Ended: s.Add(time.Hour)})
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
				Sched: s, Final: "SUCCESS", Ended: s.Add(2 * time.Hour)})
		}},
		{"abandoned_only", false, func(t *testing.T, db *DB, s time.Time) {
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
				Sched: s, Final: "ABANDONED", Reason: "crash", Ended: s.Add(time.Hour)})
		}},
		{"two_fys_newest_failed", false, func(t *testing.T, db *DB, s time.Time) {
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY25-26", Trigger: "scheduled",
				Sched: s, Final: "SUCCESS", Ended: s.Add(time.Hour)})
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
				Sched: s, Final: "FAILED", Reason: "fault", Ended: s.Add(2 * time.Hour)})
		}},
		{"newest_retired_other_fy_good", true, func(t *testing.T, db *DB, s time.Time) {
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY25-26", Trigger: "scheduled",
				Sched: s, Final: "SUCCESS", Ended: s.Add(time.Hour)})
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
				Sched: s, Final: "RETIRED", Reason: "folder_retired", Ended: s.Add(2 * time.Hour)})
		}},
		{"newest_queued_not_good", false, func(t *testing.T, db *DB, s time.Time) {
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
				Sched: s, Final: "FAILED", Reason: "fault", Ended: s.Add(time.Hour)})
			c14Insert(t, db, c14Seed{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry",
				Sched: s})
		}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := c14DB(t)
			s := c14At(time.Duration(i) * 24 * time.Hour)
			tc.seed(t, db, s)
			got, err := db.OccurrenceGood(ctx, "backup", "cloud", s)
			if err != nil {
				t.Fatalf("OccurrenceGood: %v", err)
			}
			if got != tc.want {
				t.Fatalf("OccurrenceGood = %v, want %v", got, tc.want)
			}
		})
	}
}
