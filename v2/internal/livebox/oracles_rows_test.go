//go:build livebox

package livebox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/core/verify"
	"aam/internal/store"
)

// Fixtures for LB-ORA-01..11 (GO-ROWS-01..05, GO-MET-01..03, GO-FY-01..03). Every test runs the real
// store.Open on a temp aam.db; rows are written through the store's own Tx methods (InsertRun, MarkRunning,
// Finish), settings through SetSetting, config changes through RecordConfigChange.

// orrFixedNow is the store clock. Rows are written with explicit times, so it only fills enqueued_at.
var orrFixedNow = time.Date(2027, 4, 6, 12, 0, 0, 0, time.UTC)

// orrDay is Monday 2027-04-05 00:00 IST, a healthy FY27-28 day (previous FY is FY26-27).
var orrDay = orrIST(2027, time.April, 5, 0, 0)

// orrAfter is the sim instant a drain ends on orrDay (GO-ROWS-03 `now`).
var orrAfter = orrIST(2027, time.April, 5, 23, 59)

func orrIST(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, buildinfo.IST())
}

func orrI(v int64) *int64 { return &v }

// orrOpen opens a fresh aam.db in a temp root with the real store code.
func orrOpen(t *testing.T) *store.DB {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeCreate,
		Root: t.TempDir(),
		Now:  func() time.Time { return orrFixedNow },
	})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// orrRow describes one runs row. Status QUEUED stops after insert, RUNNING after MarkRunning, any other status
// goes through Finish (the same path the runner uses).
type orrRow struct {
	Job, Target, FY string
	Order           int
	At              time.Time // scheduled_for
	NotBefore       *time.Time
	Status          string
	Reason          string
	Fault           string
	Files           *int64
	Errors          *int64
	Deleted         *int64
	Planned         *int64
	Detail          string // json merged into detail_json on Finish
}

func orrInsert(t *testing.T, db *store.DB, r orrRow) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: r.Job, Target: r.Target, FY: r.FY, PassOrder: r.Order, Trigger: "schedule",
			ScheduledFor: r.At, NotBefore: r.NotBefore, Status: "QUEUED", AppVersion: "test",
		})
		if err != nil {
			return err
		}
		if r.Status == "QUEUED" {
			return nil
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: r.At, BootID: "boot", PID: 1, RunDir: "run"}); err != nil {
			return err
		}
		if r.Status == "RUNNING" {
			return nil
		}
		var fault *string
		if r.Fault != "" {
			f := r.Fault
			fault = &f
		}
		return tx.Finish(ctx, id, store.Terminal{
			Status: r.Status, StatusReason: r.Reason, FaultCode: fault, EndedAt: r.At.Add(time.Hour),
			FilesTransferred: r.Files, FilesDeleted: r.Deleted, PlannedDeletes: r.Planned, Errors: r.Errors,
			DetailPatch: r.Detail,
		})
	})
	if err != nil {
		t.Fatalf("write run %s %s %s: %v", r.Job, r.Target, r.FY, err)
	}
	return id
}

func orrSet(t *testing.T, db *store.DB, key, value string) {
	t.Helper()
	if err := db.SetSetting(context.Background(), key, value); err != nil {
		t.Fatalf("SetSetting %s: %v", key, err)
	}
}

func orrFind(t *testing.T, checks []Check, id string) Check {
	t.Helper()
	for _, c := range checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %s not returned (got %d checks)", id, len(checks))
	return Check{}
}

func orrWant(t *testing.T, c Check, verdict string) {
	t.Helper()
	if c.Verdict != verdict {
		t.Fatalf("%s on %s: verdict %s, want %s; expected=%v observed=%v evidence=%v",
			c.ID, c.Day, c.Verdict, verdict, c.Expected, c.Observed, c.Evidence)
	}
}

func orrHasEvidence(t *testing.T, c Check, substr string) {
	t.Helper()
	for _, e := range c.Evidence {
		if strings.Contains(e, substr) {
			return
		}
	}
	t.Fatalf("%s evidence %q does not contain %q", c.ID, c.Evidence, substr)
}

func orrRowsChecks(t *testing.T, db *store.DB, day PlannedDay, now time.Time) []Check {
	t.Helper()
	checks, err := RowsChecks(context.Background(), db, day, now)
	if err != nil {
		t.Fatalf("RowsChecks: %v", err)
	}
	return checks
}

func orrMetricChecks(t *testing.T, db *store.DB, day PlannedDay) []Check {
	t.Helper()
	checks, err := MetricChecks(context.Background(), db, day)
	if err != nil {
		t.Fatalf("MetricChecks: %v", err)
	}
	return checks
}

func orrFYChecksOf(t *testing.T, db *store.DB, day PlannedDay, facts FYFacts) []Check {
	t.Helper()
	checks, err := FYChecks(context.Background(), db, day, facts)
	if err != nil {
		t.Fatalf("FYChecks: %v", err)
	}
	return checks
}

// orrBackupPlan is the planned backup passes of orrDay: cloud 02:01 and nas 21:01, current and previous FY.
func orrBackupPlan() []PlannedPass {
	ok := []string{"SUCCESS"}
	return []PlannedPass{
		{Job: "backup", Target: "cloud", FY: "FY27-28", Order: 0, Allowed: ok},
		{Job: "backup", Target: "cloud", FY: "FY26-27", Order: 1, Allowed: ok},
		{Job: "backup", Target: "nas", FY: "FY27-28", Order: 0, Allowed: ok},
		{Job: "backup", Target: "nas", FY: "FY26-27", Order: 1, Allowed: ok},
	}
}

// orrBackupRows is the healthy set of backup rows for the day starting at day (all SUCCESS, no transfer).
func orrBackupRows(day time.Time) []orrRow {
	cloud := day.Add(2*time.Hour + time.Minute)
	nas := day.Add(21*time.Hour + time.Minute)
	return []orrRow{
		{Job: "backup", Target: "cloud", FY: "FY27-28", Order: 0, At: cloud, Status: "SUCCESS", Files: orrI(0)},
		{Job: "backup", Target: "cloud", FY: "FY26-27", Order: 1, At: cloud, Status: "SUCCESS", Files: orrI(0)},
		{Job: "backup", Target: "nas", FY: "FY27-28", Order: 0, At: nas, Status: "SUCCESS", Files: orrI(0)},
		{Job: "backup", Target: "nas", FY: "FY26-27", Order: 1, At: nas, Status: "SUCCESS", Files: orrI(0)},
	}
}

func orrInsertAll(t *testing.T, db *store.DB, rows []orrRow) {
	t.Helper()
	for _, r := range rows {
		orrInsert(t, db, r)
	}
}

// ---- LB-ORA-01 GO-ROWS-01: backup rows per target x FY pass ----

func TestLBORA01RowsBackupPassFail(t *testing.T) {
	day := PlannedDay{Date: orrDay, Passes: orrBackupPlan()}
	run := func(t *testing.T, rows []orrRow) Check {
		db := orrOpen(t)
		orrInsertAll(t, db, rows)
		return orrFind(t, orrRowsChecks(t, db, day, orrAfter), "GO-ROWS-01")
	}
	all := orrBackupRows(orrDay)

	t.Run("pass", func(t *testing.T) {
		orrWant(t, run(t, all), Pass)
	})
	t.Run("missing row", func(t *testing.T) {
		c := run(t, all[:3])
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "no backup row for nas/FY26-27/1")
	})
	t.Run("extra row", func(t *testing.T) {
		rows := append(append([]orrRow{}, all...), orrRow{
			Job: "backup", Target: "cloud", FY: "FY25-26", Order: 2,
			At: orrDay.Add(2*time.Hour + time.Minute), Status: "SUCCESS", Files: orrI(0),
		})
		c := run(t, rows)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "unexpected backup row")
	})
	t.Run("wrong status", func(t *testing.T) {
		rows := append([]orrRow{}, all...)
		rows[0] = orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", Order: 0, At: rows[0].At,
			Status: "FAILED", Reason: "fault", Fault: faults.CodeSYS13}
		c := run(t, rows)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "status FAILED not in [SUCCESS]")
	})
}

// ---- LB-ORA-02 GO-ROWS-02: weekly_audit rows per target x pass ----

func TestLBORA02RowsWeeklyAuditPassFail(t *testing.T) {
	sunday := orrIST(2027, time.April, 4, 0, 0)
	at := sunday.Add(8 * time.Hour)
	day := PlannedDay{Date: sunday, Passes: []PlannedPass{
		{Job: "weekly_audit", Target: "cloud", FY: "FY27-28", Order: 0, Allowed: []string{"VERIFIED", "PENDING_BACKUP"}},
		{Job: "weekly_audit", Target: "nas", FY: "FY27-28", Order: 0, Allowed: []string{"VERIFIED", "PENDING_BACKUP"}},
	}}
	cloud := orrRow{Job: "weekly_audit", Target: "cloud", FY: "FY27-28", At: at, Status: "VERIFIED"}
	nas := orrRow{Job: "weekly_audit", Target: "nas", FY: "FY27-28", At: at, Status: "PENDING_BACKUP"}
	run := func(t *testing.T, rows ...orrRow) Check {
		db := orrOpen(t)
		orrInsertAll(t, db, rows)
		return orrFind(t, orrRowsChecks(t, db, day, orrAfter), "GO-ROWS-02")
	}

	t.Run("pass", func(t *testing.T) {
		orrWant(t, run(t, cloud, nas), Pass)
	})
	t.Run("missing nas audit", func(t *testing.T) {
		c := run(t, cloud)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "no weekly_audit row for nas/FY27-28/0")
	})
	t.Run("failed audit", func(t *testing.T) {
		bad := nas
		bad.Status, bad.Reason, bad.Fault = "FAILED", "fault", faults.CodeSYS13
		c := run(t, cloud, bad)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "status FAILED")
	})
}

// ---- LB-ORA-03 GO-ROWS-03: nothing QUEUED (due) or RUNNING after the drain ----

func TestLBORA03NoRowsLeftBehind(t *testing.T) {
	day := PlannedDay{Date: orrDay, Passes: orrBackupPlan()}
	future := orrAfter.Add(time.Hour)
	due := orrAfter.Add(-time.Hour)
	run := func(t *testing.T, extra ...orrRow) Check {
		db := orrOpen(t)
		orrInsertAll(t, db, orrBackupRows(orrDay))
		orrInsertAll(t, db, extra)
		return orrFind(t, orrRowsChecks(t, db, day, orrAfter), "GO-ROWS-03")
	}

	t.Run("pass nothing left", func(t *testing.T) {
		orrWant(t, run(t), Pass)
	})
	t.Run("pass queued retry not yet due", func(t *testing.T) {
		orrWant(t, run(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: orrDay.Add(21 * time.Hour),
			NotBefore: &future, Status: "QUEUED"}), Pass)
	})
	t.Run("fail RUNNING left behind", func(t *testing.T) {
		c := run(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: orrDay.Add(21 * time.Hour), Status: "RUNNING"})
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "is still RUNNING")
	})
	t.Run("fail QUEUED and due", func(t *testing.T) {
		c := run(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: orrDay.Add(21 * time.Hour),
			NotBefore: &due, Status: "QUEUED"})
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "is QUEUED and due")
	})
	t.Run("fail QUEUED without not_before", func(t *testing.T) {
		c := run(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: orrDay.Add(21 * time.Hour), Status: "QUEUED"})
		orrWant(t, c, Fail)
	})
}

// ---- LB-ORA-04 GO-ROWS-04: no-change night transfers nothing ----

func TestLBORA04IdleNightTransfersNothing(t *testing.T) {
	sunday := orrIST(2027, time.April, 4, 0, 0)
	idleDay := PlannedDay{Date: sunday, Idle: true, Passes: orrBackupPlan()}
	run := func(t *testing.T, rows []orrRow, day PlannedDay) Check {
		db := orrOpen(t)
		orrInsertAll(t, db, rows)
		return orrFind(t, orrRowsChecks(t, db, day, orrAfter), "GO-ROWS-04")
	}
	idleRows := orrBackupRows(sunday)

	t.Run("pass idle night SUCCESS with zero files", func(t *testing.T) {
		orrWant(t, run(t, idleRows, idleDay), Pass)
	})
	t.Run("fail idle night transferred files", func(t *testing.T) {
		rows := append([]orrRow{}, idleRows...)
		rows[2].Files = orrI(3)
		c := run(t, rows, idleDay)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "transferred 3 files on an idle night")
	})
	t.Run("fail idle night row not SUCCESS", func(t *testing.T) {
		rows := append([]orrRow{}, idleRows...)
		rows[1] = orrRow{Job: "backup", Target: "cloud", FY: "FY26-27", Order: 1, At: rows[1].At,
			Status: "FAILED", Reason: "fault", Fault: faults.CodeSYS13}
		c := run(t, rows, idleDay)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "status FAILED on an idle night")
	})
	t.Run("fail idle night files_transferred unknown", func(t *testing.T) {
		rows := append([]orrRow{}, idleRows...)
		rows[0].Files = nil
		orrWant(t, run(t, rows, idleDay), Fail)
	})
	t.Run("not run on a working night", func(t *testing.T) {
		workDay := PlannedDay{Date: orrDay, Idle: false, Passes: orrBackupPlan()}
		orrWant(t, run(t, orrBackupRows(orrDay), workDay), NotRun)
	})
}

// ---- LB-ORA-05 GO-ROWS-05: maintenance 05:00, weekly_report Monday 08:00, monthly_report 1st, clock detail ----

// orrClockPatch is the maintenance detail patch the product writes (maintrow.go: {"clock": Result.DetailJSON()}).
func orrClockPatch(t *testing.T, r clockcheck.Result) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"clock": r.DetailJSON()})
	if err != nil {
		t.Fatalf("marshal clock detail: %v", err)
	}
	return string(b)
}

func TestLBORA05MaintenanceAndReports(t *testing.T) {
	maintPlan := PlannedPass{Job: "maintenance", Allowed: []string{"SUCCESS"}}
	weeklyPlan := PlannedPass{Job: "weekly_report", Allowed: []string{"SUCCESS"}}
	maintRow := func(detail string) orrRow {
		return orrRow{Job: "maintenance", At: orrDay.Add(5 * time.Hour), Status: "SUCCESS", Detail: detail}
	}
	weeklyRow := orrRow{Job: "weekly_report", At: orrDay.Add(8 * time.Hour), Status: "SUCCESS"}
	monday := PlannedDay{Date: orrDay, Passes: []PlannedPass{maintPlan, weeklyPlan}}

	run := func(t *testing.T, day PlannedDay, rows ...orrRow) Check {
		db := orrOpen(t)
		orrInsertAll(t, db, rows)
		return orrFind(t, orrRowsChecks(t, db, day, orrAfter), "GO-ROWS-05")
	}

	// The product shape: detail_json.clock is an object with key "result" (clockcheck.Result.DetailJSON).
	okPatch := orrClockPatch(t, clockcheck.Result{Kind: clockcheck.KindOK, Source: "google"})

	t.Run("pass product clock shape and weekly report", func(t *testing.T) {
		orrWant(t, run(t, monday, maintRow(okPatch), weeklyRow), Pass)
	})
	t.Run("pass clock as bare string OK", func(t *testing.T) {
		orrWant(t, run(t, monday, maintRow(`{"clock":"OK"}`), weeklyRow), Pass)
	})
	t.Run("pass monthly report on the 1st", func(t *testing.T) {
		first := PlannedDay{Date: orrIST(2027, time.May, 1, 0, 0), Passes: []PlannedPass{
			maintPlan, {Job: "monthly_report", Allowed: []string{"SUCCESS"}},
		}}
		rows := []orrRow{
			{Job: "maintenance", At: first.Date.Add(5 * time.Hour), Status: "SUCCESS", Detail: `{"clock":"OK"}`},
			{Job: "monthly_report", At: first.Date.Add(8 * time.Hour), Status: "SUCCESS"},
		}
		orrWant(t, run(t, first, rows...), Pass)
	})
	t.Run("fail clock SKEWED", func(t *testing.T) {
		skew := orrClockPatch(t, clockcheck.Result{Kind: clockcheck.KindSkewed, SkewS: 900, Source: "google"})
		c := run(t, monday, maintRow(skew), weeklyRow)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "clock detail")
	})
	t.Run("finding clock key absent", func(t *testing.T) {
		c := run(t, monday, maintRow(""), weeklyRow)
		orrWant(t, c, Finding)
	})
	t.Run("fail weekly report missing on Monday", func(t *testing.T) {
		c := run(t, monday, maintRow(okPatch))
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "no weekly_report row")
	})
	t.Run("fail maintenance row missing", func(t *testing.T) {
		c := run(t, monday, weeklyRow)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "no maintenance row")
	})
}

// ---- LB-ORA-06..08 GO-MET-01..03 ----

// orrVerifyDetail is the detail_json the runner writes after a daily verify (runner.go:767, key "verify").
func orrVerifyDetail(t *testing.T, v verify.DailyVerdict) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"verify": v})
	if err != nil {
		t.Fatalf("marshal verify: %v", err)
	}
	return string(b)
}

func orrMetricRun(t *testing.T, row orrRow) (m1, m2, m3 Check) {
	t.Helper()
	db := orrOpen(t)
	orrInsert(t, db, row)
	checks := orrMetricChecks(t, db, PlannedDay{Date: orrDay})
	return orrFind(t, checks, "GO-MET-01"), orrFind(t, checks, "GO-MET-02"), orrFind(t, checks, "GO-MET-03")
}

func TestLBORA06MetricSuccessRows(t *testing.T) {
	at := orrDay.Add(2*time.Hour + time.Minute)
	t.Run("pass files moved with clean verify", func(t *testing.T) {
		m1, _, _ := orrMetricRun(t, orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", At: at, Status: "SUCCESS",
			Files: orrI(5), Errors: orrI(0), Detail: orrVerifyDetail(t, verify.DailyVerdict{Pass: true})})
		orrWant(t, m1, Pass)
	})
	t.Run("pass no files moved needs no verify", func(t *testing.T) {
		m1, _, _ := orrMetricRun(t, orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", At: at, Status: "SUCCESS",
			Files: orrI(0), Errors: orrI(0)})
		orrWant(t, m1, Pass)
	})
	t.Run("fail SUCCESS with a fault code", func(t *testing.T) {
		m1, _, _ := orrMetricRun(t, orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", At: at, Status: "SUCCESS",
			Fault: faults.CodeSYS13, Files: orrI(0), Errors: orrI(0)})
		orrWant(t, m1, Fail)
		orrHasEvidence(t, m1, "SUCCESS with fault AAM-SYS-13")
	})
	t.Run("fail SUCCESS with errors", func(t *testing.T) {
		m1, _, _ := orrMetricRun(t, orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", At: at, Status: "SUCCESS",
			Files: orrI(0), Errors: orrI(2)})
		orrWant(t, m1, Fail)
		orrHasEvidence(t, m1, "errors=2")
	})
	t.Run("fail files moved without verify detail", func(t *testing.T) {
		m1, _, _ := orrMetricRun(t, orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", At: at, Status: "SUCCESS",
			Files: orrI(5), Errors: orrI(0)})
		orrWant(t, m1, Fail)
		orrHasEvidence(t, m1, "no detail.verify")
	})
	t.Run("fail verify not clean", func(t *testing.T) {
		m1, _, _ := orrMetricRun(t, orrRow{Job: "backup", Target: "cloud", FY: "FY27-28", At: at, Status: "SUCCESS",
			Files: orrI(5), Errors: orrI(0), Detail: orrVerifyDetail(t, verify.DailyVerdict{Pass: false, Failing: 2})})
		orrWant(t, m1, Fail)
		orrHasEvidence(t, m1, "verify not clean")
	})
}

func TestLBORA07MetricCopyOnlyHoldsDeletes(t *testing.T) {
	at := orrDay.Add(2*time.Hour + time.Minute)
	copyOnly := func(fault string, deleted, planned int64) orrRow {
		return orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: at, Status: "COPY_ONLY", Reason: "g3",
			Fault: fault, Files: orrI(0), Deleted: orrI(deleted), Planned: orrI(planned)}
	}
	t.Run("pass deletes held with AAM-DEL-01", func(t *testing.T) {
		_, m2, _ := orrMetricRun(t, copyOnly(faults.CodeDEL01, 0, 12))
		orrWant(t, m2, Pass)
	})
	t.Run("fail COPY_ONLY without AAM-DEL-01", func(t *testing.T) {
		_, m2, _ := orrMetricRun(t, copyOnly("", 0, 12))
		orrWant(t, m2, Fail)
		orrHasEvidence(t, m2, "want AAM-DEL-01")
	})
	t.Run("fail COPY_ONLY with no planned deletes", func(t *testing.T) {
		_, m2, _ := orrMetricRun(t, copyOnly(faults.CodeDEL01, 0, 0))
		orrWant(t, m2, Fail)
		orrHasEvidence(t, m2, "no planned deletes")
	})
	t.Run("fail COPY_ONLY deleted files", func(t *testing.T) {
		_, m2, _ := orrMetricRun(t, copyOnly(faults.CodeDEL01, 3, 12))
		orrWant(t, m2, Fail)
		orrHasEvidence(t, m2, "deleted 3 files")
	})
}

func TestLBORA08MetricDelete03OnlyOnBackstop(t *testing.T) {
	at := orrDay.Add(2*time.Hour + time.Minute)
	t.Run("pass BLOCKED backstop with AAM-DEL-03", func(t *testing.T) {
		_, _, m3 := orrMetricRun(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: at, Status: "BLOCKED",
			Reason: "backstop", Fault: faults.CodeDEL03, Files: orrI(0)})
		orrWant(t, m3, Pass)
	})
	t.Run("pass BLOCKED g1 without AAM-DEL-03", func(t *testing.T) {
		_, _, m3 := orrMetricRun(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: at, Status: "BLOCKED",
			Reason: "g1", Files: orrI(0)})
		orrWant(t, m3, Pass)
	})
	t.Run("fail AAM-DEL-03 on SUCCESS", func(t *testing.T) {
		_, _, m3 := orrMetricRun(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: at, Status: "SUCCESS",
			Fault: faults.CodeDEL03, Files: orrI(0), Errors: orrI(0)})
		orrWant(t, m3, Fail)
		orrHasEvidence(t, m3, "SUCCESS")
	})
	t.Run("fail backstop BLOCKED without AAM-DEL-03", func(t *testing.T) {
		_, _, m3 := orrMetricRun(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: at, Status: "BLOCKED",
			Reason: "backstop", Files: orrI(0)})
		orrWant(t, m3, Fail)
		orrHasEvidence(t, m3, "backstop without AAM-DEL-03")
	})
	t.Run("fail AAM-DEL-03 on BLOCKED g1", func(t *testing.T) {
		_, _, m3 := orrMetricRun(t, orrRow{Job: "backup", Target: "nas", FY: "FY27-28", At: at, Status: "BLOCKED",
			Reason: "g1", Fault: faults.CodeDEL03, Files: orrI(0)})
		orrWant(t, m3, Fail)
		orrHasEvidence(t, m3, "without backstop reason")
	})
}

// ---- LB-ORA-09..11 GO-FY-01..03 ----

// orrFYDay is orrDay with the previous-FY backup pass planned for cloud (order 1, FY26-27).
func orrFYDay() PlannedDay {
	return PlannedDay{Date: orrDay, Passes: []PlannedPass{
		{Job: "backup", Target: "cloud", FY: "FY26-27", Order: 1, Allowed: []string{"SUCCESS"}},
	}}
}

func orrFYFacts() FYFacts {
	return FYFacts{Targets: []string{"cloud"}, LaneStart: orrIST(2026, time.December, 25, 0, 0)}
}

// orrGoodPrevRun writes a SUCCESS cloud backup row of the previous FY (FY26-27) scheduled at at.
func orrGoodPrevRun(t *testing.T, db *store.DB, at time.Time) {
	t.Helper()
	orrInsert(t, db, orrRow{Job: "backup", Target: "cloud", FY: "FY26-27", Order: 1, At: at,
		Status: "SUCCESS", Files: orrI(0)})
}

func TestLBORA09FYStateRetiredAfterGoodRun(t *testing.T) {
	goodAt := orrIST(2027, time.April, 5, 2, 1)
	t.Run("pass active before any good run", func(t *testing.T) {
		db := orrOpen(t)
		orrSet(t, db, "fy_state:cloud:FY26-27", "active")
		orrWant(t, orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-01"), Pass)
	})
	t.Run("pass retired after the good run", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, goodAt)
		orrSet(t, db, "fy_state:cloud:FY26-27", "retired")
		orrWant(t, orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-01"), Pass)
	})
	t.Run("fail still active after the good run", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, goodAt)
		orrSet(t, db, "fy_state:cloud:FY26-27", "active")
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-01")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, `expected "retired"`)
	})
	t.Run("fail fy_state missing", func(t *testing.T) {
		db := orrOpen(t)
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-01")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "missing")
	})
	t.Run("fail fy_state exists for the next FY", func(t *testing.T) {
		db := orrOpen(t)
		orrSet(t, db, "fy_state:cloud:FY26-27", "active")
		orrSet(t, db, "fy_state:cloud:FY28-29", "active")
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-01")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "exists for the next FY")
	})
	// Latent oracle bug: the oracle reads only the newest good row (LastGoodForFY). Here an earlier good run on
	// 3 Apr retired FY26-27 before the check day, and a later good run on 10 Apr exists. The state on 5 Apr must
	// still be retired, so this expects PASS and fails with the current oracle (it wants active).
	t.Run("pass retired by an earlier good run when a later good run exists", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, orrIST(2027, time.April, 3, 2, 1))
		orrGoodPrevRun(t, db, orrIST(2027, time.April, 10, 2, 1))
		orrSet(t, db, "fy_state:cloud:FY26-27", "retired")
		orrWant(t, orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-01"), Pass)
	})
}

func TestLBORA10FYConfigAndFolders(t *testing.T) {
	configPath, sha := orrConfigFixture(t)
	root := orrSourceRoot(t, "FY26-27", "FY27-28", "Clients")
	day := orrFYDay()
	day.FYFolders = []string{"FY27-28", "FY26-27"}
	facts := func() FYFacts {
		return FYFacts{Targets: []string{"cloud"}, SourceRoot: root, ConfigPath: configPath,
			ConfigSHA256: sha, LaneStart: orrIST(2026, time.December, 25, 0, 0)}
	}
	check := func(t *testing.T, db *store.DB, d PlannedDay, f FYFacts) Check {
		t.Helper()
		return orrFind(t, orrFYChecksOf(t, db, d, f), "GO-FY-02")
	}

	t.Run("pass config unchanged, no lane changes, folders as planned", func(t *testing.T) {
		db := orrOpen(t)
		orrWant(t, check(t, db, day, facts()), Pass)
	})
	t.Run("pass config change before lane start and after the day", func(t *testing.T) {
		db := orrOpen(t)
		ctx := context.Background()
		if err := db.RecordConfigChange(ctx, store.ConfigChangeRecord{At: orrIST(2026, time.December, 1, 9, 0), Actor: "setup"}); err != nil {
			t.Fatal(err)
		}
		if err := db.RecordConfigChange(ctx, store.ConfigChangeRecord{At: orrIST(2027, time.April, 6, 0, 30), Actor: "x"}); err != nil {
			t.Fatal(err)
		}
		orrWant(t, check(t, db, day, facts()), Pass)
	})
	t.Run("fail config_changes row inside the lane", func(t *testing.T) {
		db := orrOpen(t)
		if err := db.RecordConfigChange(context.Background(), store.ConfigChangeRecord{
			At: orrIST(2027, time.April, 5, 10, 0), Actor: "owner",
			Changes: []store.Change{{Key: "nas.schedule", OldValue: "daily 21:01", NewValue: "daily 22:01"}},
		}); err != nil {
			t.Fatal(err)
		}
		c := check(t, db, day, facts())
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "config_changes row")
	})
	t.Run("fail config.toml sha256 differs", func(t *testing.T) {
		db := orrOpen(t)
		f := facts()
		f.ConfigSHA256 = strings.Repeat("0", 64)
		c := check(t, db, day, f)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "sha256")
	})
	t.Run("fail extra FY folder", func(t *testing.T) {
		db := orrOpen(t)
		extra := orrSourceRoot(t, "FY25-26", "FY26-27", "FY27-28")
		f := facts()
		f.SourceRoot = extra
		c := check(t, db, day, f)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "FY folders")
	})
	t.Run("fail planned FY folder missing", func(t *testing.T) {
		db := orrOpen(t)
		d := day
		d.FYFolders = []string{"FY26-27", "FY27-28", "FY28-29"}
		c := check(t, db, d, facts())
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "FY28-29")
	})
	t.Run("not run without a source root", func(t *testing.T) {
		db := orrOpen(t)
		f := FYFacts{Targets: []string{"cloud"}, LaneStart: orrIST(2026, time.December, 25, 0, 0)}
		orrWant(t, check(t, db, day, f), NotRun)
	})
}

func TestLBORA11FYRetiredAtStamp(t *testing.T) {
	goodAt := orrIST(2027, time.April, 5, 2, 1)
	t.Run("pass active with no retired_at", func(t *testing.T) {
		db := orrOpen(t)
		orrSet(t, db, "fy_state:cloud:FY26-27", "active")
		orrWant(t, orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-03"), Pass)
	})
	t.Run("pass retired with RFC 3339 retired_at on the day", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, goodAt)
		orrSet(t, db, "fy_state:cloud:FY26-27", "retired")
		orrSet(t, db, "fy_retired_at:cloud:FY26-27", orrIST(2027, time.April, 5, 2, 5).Format(time.RFC3339))
		orrWant(t, orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-03"), Pass)
	})
	t.Run("fail retired without retired_at", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, goodAt)
		orrSet(t, db, "fy_state:cloud:FY26-27", "retired")
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-03")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "missing on a retired FY")
	})
	t.Run("fail retired_at on an active FY", func(t *testing.T) {
		db := orrOpen(t)
		orrSet(t, db, "fy_state:cloud:FY26-27", "active")
		orrSet(t, db, "fy_retired_at:cloud:FY26-27", orrIST(2027, time.April, 5, 2, 5).Format(time.RFC3339))
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-03")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "set on an active FY")
	})
	t.Run("fail retired_at not RFC 3339", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, goodAt)
		orrSet(t, db, "fy_state:cloud:FY26-27", "retired")
		orrSet(t, db, "fy_retired_at:cloud:FY26-27", "5 April 2027")
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-03")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "not RFC3339")
	})
	t.Run("fail retired_at after the day", func(t *testing.T) {
		db := orrOpen(t)
		orrGoodPrevRun(t, db, goodAt)
		orrSet(t, db, "fy_state:cloud:FY26-27", "retired")
		orrSet(t, db, "fy_retired_at:cloud:FY26-27", orrIST(2027, time.April, 6, 0, 0).Format(time.RFC3339))
		c := orrFind(t, orrFYChecksOf(t, db, orrFYDay(), orrFYFacts()), "GO-FY-03")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "after the day")
	})
}

// orrConfigFixture writes a config.toml and returns its path and sha256 at lane start.
func orrConfigFixture(t *testing.T) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	raw := []byte("[source]\npath = \"lane\"\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return path, hex.EncodeToString(sum[:])
}

// orrSourceRoot makes a temp source root holding the named folders.
func orrSourceRoot(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(root, n), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
