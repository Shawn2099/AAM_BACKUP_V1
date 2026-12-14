package runner_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// mpTarget is the target the multi-pass tests write for. A cloud backup deadline is
// scheduled_for + cloud.max_hours (spec 07 s6.1 step 6); the config default is 6 hours.
const mpTarget = "cloud"

// mpMaxHours is cloud.max_hours (config default).
const mpMaxHours = 7 // P193: 23:00 + 7 h = 06:00

// FY names around the test clock: the previous FY is active or retired per test, the current
// FY is the live one, the next FY enters the window at the overlap activation day (Dec 31).
const (
	mpPrevFY = "FY25-26"
	mpCurFY  = "FY26-27"
	mpNextFY = "FY27-28"
)

// mpNov28 is a date before the 1 Jan activation day of FY26-27 (no next pass).
var mpNov28 = mpAt(2026, time.November, 28, 18, 0)

// mpJan1 is on the overlap activation day of FY26-27 (next pass in the window, P181).
var mpJan1 = mpAt(2027, time.January, 1, 12, 0)

// mpAt returns a wall-clock time in IST.
func mpAt(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, buildinfo.IST())
}

// mpNewRunner builds a runner in the given source mode ("fy" or "whole_drive") on a fake clock
// set to now. No targets are registered: WriteOccurrence does not call them.
func mpNewRunner(t *testing.T, mode string, now time.Time) (*runner.Runner, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: now})
	cfg := config.Default()
	cfg.Source.Mode = mode
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Config:   func() *config.Config { return &cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return r, env
}

// mpStored returns the stored settings of the previous FY for mpTarget with the given fy_state.
// retiredAt is written as fy_retired_at when non-empty.
func mpStored(state, retiredAt string) map[string]string {
	kv := map[string]string{
		store.KeyFYState(mpTarget, mpPrevFY):       state,
		store.KeyFYActiveSince(mpTarget, mpPrevFY): "2025-04-01T00:00:00+05:30",
		store.KeyFinalDeadline(mpTarget, mpPrevFY): "2026-04-30",
	}
	if retiredAt != "" {
		kv[store.KeyFYRetiredAt(mpTarget, mpPrevFY)] = retiredAt
	}
	return kv
}

// mpSeed writes the given settings in one transaction.
func mpSeed(t *testing.T, env *tempenv.Env, kv map[string]string) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		for k, v := range kv {
			if err := tx.SetSetting(ctx, k, v); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
}

// mpSeedInstalled writes installed_at (store.KeyInstalledAt).
func mpSeedInstalled(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyInstalledAt, at)
	}); err != nil {
		t.Fatalf("set installed_at: %v", err)
	}
}

// mpSpec is the scheduled backup occurrence of mpTarget at now. Passes is left nil so the
// runner derives the pass set itself (spec 07 s6.1 step 3).
func mpSpec(now time.Time) runner.OccurrenceSpec {
	return runner.OccurrenceSpec{
		Job:          "backup",
		Target:       mpTarget,
		ScheduledFor: now,
		Trigger:      "scheduled",
		EnqueuedAt:   now,
	}
}

// mpWrite calls WriteOccurrence inside one store transaction, as the scheduled path does.
func mpWrite(t *testing.T, r *runner.Runner, env *tempenv.Env, spec runner.OccurrenceSpec) runner.OccurrenceResult {
	t.Helper()
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = r.WriteOccurrence(ctx, tx, spec)
		return err
	}); err != nil {
		t.Fatalf("WriteOccurrence: %v", err)
	}
	return res
}

// mpBackupRows returns the backup rows of mpTarget in id order.
func mpBackupRows(t *testing.T, env *tempenv.Env) []store.Run {
	t.Helper()
	job, tgt := "backup", mpTarget
	rows, err := env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Target: &tgt})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

// mpCheckPasses asserts the row count and the (FY, pass_order) of each row in id order.
func mpCheckPasses(t *testing.T, rows []store.Run, wantFY []string, wantOrder []int) {
	t.Helper()
	if len(rows) != len(wantFY) || len(wantOrder) != len(wantFY) {
		t.Fatalf("rows = %d, want %d (fy %v, order %v)", len(rows), len(wantFY), wantFY, wantOrder)
	}
	for i, row := range rows {
		if row.FY != wantFY[i] || row.PassOrder != wantOrder[i] {
			t.Errorf("row %d: fy=%q pass_order=%d, want fy=%q pass_order=%d",
				i, row.FY, row.PassOrder, wantFY[i], wantOrder[i])
		}
	}
}

// mpGetSetting reads one setting; ok reports whether the key exists.
func mpGetSetting(t *testing.T, env *tempenv.Env, key string) (string, bool) {
	t.Helper()
	v, ok, err := env.DB.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatalf("get setting %s: %v", key, err)
	}
	return v, ok
}

// mpGetStamp reads a stored RFC 3339 timestamp setting. It fails the test when the key is absent
// or unparsable.
func mpGetStamp(t *testing.T, env *tempenv.Env, key string) time.Time {
	t.Helper()
	v, ok := mpGetSetting(t, env, key)
	if !ok {
		t.Fatalf("setting %s not written", key)
	}
	ts, err := time.Parse(time.RFC3339, v)
	if err != nil {
		t.Fatalf("setting %s = %q: not RFC 3339: %v", key, v, err)
	}
	return ts
}

// RUN-001: in fy mode one Dec 31 occurrence writes three QUEUED rows (current 0, previous 1 while
// active, next 2 in the activation window) with consecutive ids and the same scheduled_for and
// deadline_at.
func TestRUN001_FYModeWritesOneRowPerPassInOneTx(t *testing.T) {
	r, env := mpNewRunner(t, "fy", mpJan1)
	mpSeed(t, env, mpStored("active", ""))

	res := mpWrite(t, r, env, mpSpec(mpJan1))

	rows := mpBackupRows(t, env)
	mpCheckPasses(t, rows, []string{mpCurFY, mpPrevFY, mpNextFY}, []int{0, 1, 2})
	if len(res.RowIDs) != len(rows) {
		t.Fatalf("WriteOccurrence returned %d ids, want %d", len(res.RowIDs), len(rows))
	}
	wantDeadline := mpJan1.Add(mpMaxHours * time.Hour)
	for i, row := range rows {
		if res.RowIDs[i] != row.ID {
			t.Errorf("row %d: returned id %d, stored id %d", i, res.RowIDs[i], row.ID)
		}
		if row.Status != string(status.Queued) {
			t.Errorf("row %d: status %q, want queued", i, row.Status)
		}
		if i > 0 && row.ID != rows[i-1].ID+1 {
			t.Errorf("row %d: id %d is not consecutive after %d", i, row.ID, rows[i-1].ID)
		}
		if !row.ScheduledFor.Equal(mpJan1) {
			t.Errorf("row %d: scheduled_for %v, want %v", i, row.ScheduledFor, mpJan1)
		}
		if row.DeadlineAt == nil || !row.DeadlineAt.Equal(wantDeadline) {
			t.Errorf("row %d: deadline_at %v, want %v", i, row.DeadlineAt, wantDeadline)
		}
	}
}

// RUN-001 (whole_drive sub-case of the brief; the RUN-003 row of spec s13 is owned by M1): in
// whole_drive mode the occurrence has one row with fy ” and pass_order 0, and no fy_state key
// is written.
func TestRUN001_WholeDriveWritesSingleRow(t *testing.T) {
	r, env := mpNewRunner(t, "whole_drive", mpJan1)

	mpWrite(t, r, env, mpSpec(mpJan1))

	rows := mpBackupRows(t, env)
	mpCheckPasses(t, rows, []string{""}, []int{0})
	if _, ok := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY)); ok {
		t.Errorf("whole_drive wrote %s; fy_state belongs to fy mode only", store.KeyFYState(mpTarget, mpPrevFY))
	}
}

// RUN-007: a previous FY that is held or retired gets no previous-FY row. Only the current pass
// (order 0) is written, and the next pass (order 2) is added in the activation window.
func TestRUN007_HeldOrRetiredPreviousFYGivesNoRow(t *testing.T) {
	cases := []struct {
		name      string
		state     string
		retiredAt string
		now       time.Time
		wantFY    []string
		wantOrder []int
	}{
		{"held_before_activation", "held", "", mpNov28, []string{mpCurFY}, []int{0}},
		{"held_on_activation_day", "held", "", mpJan1, []string{mpCurFY, mpNextFY}, []int{0, 2}},
		{"retired_before_activation", "retired", "2026-05-02T10:00:00+05:30", mpNov28, []string{mpCurFY}, []int{0}},
		{"retired_on_activation_day", "retired", "2026-05-02T10:00:00+05:30", mpJan1, []string{mpCurFY, mpNextFY}, []int{0, 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, env := mpNewRunner(t, "fy", tc.now)
			mpSeed(t, env, mpStored(tc.state, tc.retiredAt))

			mpWrite(t, r, env, mpSpec(tc.now))

			mpCheckPasses(t, mpBackupRows(t, env), tc.wantFY, tc.wantOrder)
		})
	}
}

// RUN-008: with no fy_state key and installed_at before the current FY start (Apr 1), the first
// use makes the previous FY active. The rows are written (current 0, previous 1) and the FY keys
// are committed in the same transaction: fy_state=active, fy_active_since=Apr 1 00:00 IST,
// final_deadline=<yyyy>-04-30.
func TestRUN008_FYModeFirstUseWritesStateKeysWithRows(t *testing.T) {
	r, env := mpNewRunner(t, "fy", mpNov28)
	mpSeedInstalled(t, env, mpAt(2026, time.February, 10, 9, 0))

	mpWrite(t, r, env, mpSpec(mpNov28))

	mpCheckPasses(t, mpBackupRows(t, env), []string{mpCurFY, mpPrevFY}, []int{0, 1})
	if st, ok := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY)); !ok || st != "active" {
		t.Errorf("fy_state = %q (written %v), want active", st, ok)
	}
	since := mpGetStamp(t, env, store.KeyFYActiveSince(mpTarget, mpPrevFY))
	if want := mpAt(2026, time.April, 1, 0, 0); !since.Equal(want) {
		t.Errorf("fy_active_since = %v, want %v", since, want)
	}
	if dl, ok := mpGetSetting(t, env, store.KeyFinalDeadline(mpTarget, mpPrevFY)); !ok || dl != "2026-04-30" {
		t.Errorf("final_deadline = %q (written %v), want 2026-04-30", dl, ok)
	}
}

// RUN-009: installed_at on or after the current FY start (Apr 1) retires the previous FY by the
// install floor. No previous-FY pass is written. The retirement is recorded as fy_state=retired
// and fy_retired_at=installed_at (D-071, spec 07 s6.1 step 3). No fy_active_since or
// final_deadline key is written for that FY.
func TestRUN009_InstallFloorRetiresPreviousFYWithoutPass(t *testing.T) {
	installed := mpAt(2026, time.June, 15, 10, 0)
	r, env := mpNewRunner(t, "fy", mpNov28)
	mpSeedInstalled(t, env, installed)

	mpWrite(t, r, env, mpSpec(mpNov28))

	mpCheckPasses(t, mpBackupRows(t, env), []string{mpCurFY}, []int{0})
	if st, ok := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY)); !ok || st != "retired" {
		t.Errorf("fy_state = %q (written %v), want retired", st, ok)
	}
	if at := mpGetStamp(t, env, store.KeyFYRetiredAt(mpTarget, mpPrevFY)); !at.Equal(installed) {
		t.Errorf("fy_retired_at = %v, want installed_at %v", at, installed)
	}
	for _, key := range []string{store.KeyFYActiveSince(mpTarget, mpPrevFY), store.KeyFinalDeadline(mpTarget, mpPrevFY)} {
		if v, ok := mpGetSetting(t, env, key); ok {
			t.Errorf("setting %s = %q written for a retired install-floor FY, want none", key, v)
		}
	}
}
