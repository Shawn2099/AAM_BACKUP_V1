package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// TestSTO090_Migration002 seeds a version-1 database with rows of the removed mechanisms and checks what
// migration 002 does to them: LOCKED_FILES becomes SKIPPED_FILES; COPY_ONLY becomes PARTIAL errors with
// AAM-RUN-02; OPEN allow_deletes decisions are cancelled; open incidents of removed mechanisms are closed
// without touching the others; min_reader_version becomes 2, so a version-1 program refuses the database.
func TestSTO090_Migration002(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	openV1DB(t, root)

	v1, _, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: store.ModeService, Root: root, Now: fixedNow}, only001(t))
	if err != nil {
		t.Fatalf("open v1: %v", err)
	}
	ts := buildinfo.TS(fixedNow())
	exec := func(q string, args ...any) {
		t.Helper()
		if err := v1.ExecWriterForTest(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	insRun := `INSERT INTO runs (id, job, target, fy, "trigger", scheduled_for, enqueued_at, status, status_reason, fault_code, app_version)
		VALUES (?, 'backup', 'nas', 'FY26-27', 'scheduled', ?, ?, ?, ?, ?, 'v1')`
	exec(insRun, 1, ts, ts, "LOCKED_FILES", nil, nil)
	exec(insRun, 2, ts, ts, "COPY_ONLY", "g3", "AAM-DEL-01")
	exec(insRun, 3, ts, ts, "SUCCESS", nil, nil)
	exec(insRun, 4, ts, ts, "BLOCKED", "backstop", "AAM-DEL-03")

	insDec := `INSERT INTO decisions (id, kind, target, fy, params_json, created_by, created_at, state) VALUES (?, ?, 'nas', ?, '{}', 'web:admin', ?, ?)`
	exec(insDec, 1, "allow_deletes", "FY26-27", ts, "OPEN")
	exec(insDec, 2, "allow_deletes", "FY26-27", ts, "USED")
	exec(insDec, 3, "adopt_target", "", ts, "OPEN")

	insInc := `INSERT INTO incidents ("key", class, kind, fault_code, target, fy, guard, opened_at, held_until) VALUES (?, ?, 'ACTION', ?, 'nas', 'FY26-27', ?, ?, ?)`
	closeKeys := map[string][4]any{
		"copy_only":     {"copy_only", "AAM-DEL-01", nil, ts},
		"backstop":      {"blocked", "AAM-DEL-03", "BACKSTOP", nil},
		"dryrun_failed": {"run_failed", "AAM-DEL-02", nil, nil},
		"retired":       {"retired_changed", "AAM-FY-02", nil, nil},
	}
	keepKeys := map[string][4]any{
		"target_block": {"blocked", "AAM-DST-09", "TARGET", nil},
		"g1_block":     {"blocked", "AAM-SRC-03", "G1", nil},
		"net_failed":   {"run_failed", "AAM-NET-01", nil, ts},
	}
	for k, v := range closeKeys {
		exec(insInc, k, v[0], v[1], v[2], ts, v[3])
	}
	for k, v := range keepKeys {
		exec(insInc, k, v[0], v[1], v[2], ts, v[3])
	}
	_ = v1.Close()

	db, rep, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: root, Now: fixedNow})
	if err != nil {
		t.Fatalf("open with migration 002: %v", err)
	}
	defer db.Close()
	if rep.UserVersion != newestMigration || len(rep.Applied) < 1 || rep.Applied[0] != 2 {
		t.Fatalf("OpenReport = %+v, want 002 (and later) applied", rep)
	}
	if _, err := os.Stat(filepath.Join(root, "aam.pre-002.db")); err != nil {
		t.Errorf("pre-migration copy missing: %v", err)
	}

	type wantRun struct{ status, reason, fault string }
	for id, w := range map[int64]wantRun{
		1: {"SKIPPED_FILES", "", ""},
		2: {"PARTIAL", "errors", "AAM-RUN-02"},
		3: {"SUCCESS", "", ""},
		4: {"BLOCKED", "backstop", "AAM-DEL-03"}, // history row: unchanged
	} {
		r, err := db.GetRun(ctx, id)
		if err != nil {
			t.Fatalf("GetRun(%d): %v", id, err)
		}
		reason, fault := "", ""
		if r.StatusReason != nil {
			reason = *r.StatusReason
		}
		if r.FaultCode != nil {
			fault = *r.FaultCode
		}
		if r.Status != w.status || reason != w.reason || fault != w.fault {
			t.Errorf("run %d = %s/%q/%q, want %s/%q/%q", id, r.Status, reason, fault, w.status, w.reason, w.fault)
		}
	}

	for id, want := range map[int64]string{1: "CANCELLED", 2: "USED", 3: "OPEN"} {
		d, err := db.GetDecision(ctx, id)
		if err != nil || d.State != want {
			t.Errorf("decision %d state = %q (err %v), want %s", id, d.State, err, want)
		}
	}

	for k := range closeKeys {
		inc, err := db.GetIncident(ctx, k)
		if err != nil || inc == nil {
			t.Fatalf("GetIncident(%s): %v", k, err)
		}
		if inc.ClosedAt == nil || inc.CloseNote == nil || *inc.CloseNote != "retired_mechanism" || inc.HeldUntil != nil {
			t.Errorf("incident %s: closed_at=%v note=%v held=%v, want closed retired_mechanism, no hold", k, inc.ClosedAt, inc.CloseNote, inc.HeldUntil)
		}
		if inc.ClosedAt != nil && time.Since(*inc.ClosedAt) > time.Hour {
			t.Errorf("incident %s closed_at %v is not the migration time", k, inc.ClosedAt)
		}
	}
	for k := range keepKeys {
		inc, err := db.GetIncident(ctx, k)
		if err != nil || inc == nil {
			t.Fatalf("GetIncident(%s): %v", k, err)
		}
		if inc.ClosedAt != nil {
			t.Errorf("incident %s closed by migration 002, want open", k)
		}
	}

	if v, ok, err := db.GetSetting(ctx, store.KeyMinReaderVersion); err != nil || !ok || v != "2" {
		t.Errorf("min_reader_version = (%q, %v, %v), want 2", v, ok, err)
	}
	_ = db.Close()

	// A version-1 program now refuses the database instead of writing LOCKED_FILES or COPY_ONLY into it.
	if _, _, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: store.ModeService, Root: root, Now: fixedNow}, only001(t)); !errors.Is(err, store.ErrReaderVersion) {
		t.Errorf("v1 open after 002: err = %v, want ErrReaderVersion", err)
	}
}

// TestSTO091_LastSuccessForFY: only SUCCESS rows count, and a newer SKIPPED_FILES row does not hide an
// older SUCCESS row (the R5 retire rule reads this).
func TestSTO091_LastSuccessForFY(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	ins := `INSERT INTO runs (id, job, target, fy, "trigger", scheduled_for, enqueued_at, started_at, status, app_version)
		VALUES (?, ?, 'nas', ?, 'scheduled', ?, ?, ?, ?, 'v2')`
	at := func(h int) string { return buildinfo.TS(fixedNow().Add(time.Duration(h) * time.Hour)) }
	for _, r := range []struct {
		id              int64
		job, fy, status string
		h               int
	}{
		{1, "backup", "FY26-27", "SUCCESS", 0},
		{2, "backup", "FY26-27", "SKIPPED_FILES", 1},
		{3, "backup", "FY25-26", "SUCCESS", 2},
		{4, "weekly_audit", "FY26-27", "VERIFIED", 3},
	} {
		if err := db.ExecWriterForTest(ctx, ins, r.id, r.job, r.fy, at(r.h), at(r.h), at(r.h), r.status); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.LastSuccessForFY(ctx, "nas", "FY26-27")
	if err != nil || got == nil || got.ID != 1 {
		t.Fatalf("LastSuccessForFY = %+v, %v; want row 1", got, err)
	}
	good, err := db.LastGoodForFY(ctx, "nas", "FY26-27")
	if err != nil || good == nil || good.ID != 2 {
		t.Fatalf("LastGoodForFY = %+v, %v; want row 2 (SKIPPED_FILES is good)", good, err)
	}
	if got, err := db.LastSuccessForFY(ctx, "cloud", "FY26-27"); err != nil || got != nil {
		t.Fatalf("LastSuccessForFY(cloud) = %+v, %v; want nil", got, err)
	}
}
