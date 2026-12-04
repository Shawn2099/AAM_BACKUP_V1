package app

// P248/P249 (docs/PILOT_PLAN.md T3): whole-folder mode (source.mode "whole_drive") stays a supported choice, so
// the restart behaviour of P219 is also proved for it. Same shape as p219_restart_test.go: the real startup path
// (Execute, its sweep), a run cut by an earlier boot, then the composed runner running the retry. The difference
// is the row: a whole-mode occurrence is ONE row with FY "" and pass_order 0 (RUN-001), and the sweep, the retry
// row and the rerun must keep it that way (no year folder is invented).

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// p219WholeRunningRow seeds a whole-mode backup row (FY "", pass_order 0) RUNNING with boot_id bootID, as a
// run cut off by a restart leaves it.
func p219WholeRunningRow(t *testing.T, env *tempenv.Env, schedFor time.Time, trigger, bootID string) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", FY: "", PassOrder: 0, Trigger: trigger, ScheduledFor: schedFor,
			DeadlineAt: c20cPtrTime(schedFor.Add(8 * time.Hour)), Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
		})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: schedFor, BootID: bootID, PID: 4219, RunDir: env.Paths.RunLogsDir()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestP219_WholeModeRestartAfterCutRun: a whole-mode backup was RUNNING when Windows restarted. The next start
// closes it ABANDONED "reboot" (not a crash: no AAM-RUN-05) and queues ONE retry of the same night with FY ""
// and pass_order 0 (a backoff in front of it). Once the backoff has passed, the real runner runs that retry to
// SUCCESS. No row of the night ever carries a year.
func TestP219_WholeModeRestartAfterCutRun(t *testing.T) {
	env := p219Env(t)
	schedFor := env.Clock.Now()
	env.WriteSource(t, "Clients/a.txt", "content", schedFor.Add(-48*time.Hour)) // whole mode: no year folder at all
	cut := p219WholeRunningRow(t, env, schedFor, "scheduled", p219EarlierBoot(t))
	c20cInstallFakeRclone(t, env, []testsupport.Rule{
		{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"},
		{Cmd: "lsjson", Exit: 0, Stdout: `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`},
		{Cmd: "cat", Exit: 0, Stdout: `{"marker_id":"m1"}`},
		{Cmd: "size", Exit: 0, Stdout: `{"count":5,"bytes":50}`},
		{Cmd: "copyto", Exit: 0},
		{Cmd: "deletefile", Exit: 0},
		{Cmd: "sync", Exit: 0, Log: []map[string]any{{"level": "notice", "msg": "stats", "stats": map[string]any{"transfers": 0, "errors": 0, "deletes": 0, "bytes": 0, "checks": 1, "fatalError": false}}}},
	})

	// The start after the restart: the sweep closes the cut row and queues the retry.
	w := p219Start(t, env)
	p219Stop(t, w, winsys.CmdStop)

	if r := p219Row(t, env, cut); r.Status != string(status.Abandoned) || p219Reason(r) != "reboot" {
		t.Fatalf("cut row ended %s/%q, want ABANDONED/reboot", r.Status, p219Reason(r))
	}
	if p219HasIncident(t, env, faults.CodeRUN05) {
		t.Fatal("a restart raised AAM-RUN-05 (crash loop)")
	}
	queued := p219QueuedRetries(t, env, schedFor)
	if len(queued) != 1 {
		t.Fatalf("queued retries = %d, want 1 (the night is retried)", len(queued))
	}
	retry := queued[0]
	if retry.FY != "" || retry.PassOrder != 0 {
		t.Fatalf("retry has FY %q pass_order %d, want FY empty and pass_order 0 in whole mode", retry.FY, retry.PassOrder)
	}
	if retry.NotBefore == nil || !retry.NotBefore.After(schedFor) {
		t.Fatalf("retry not_before = %v, want a backoff after %v", retry.NotBefore, schedFor)
	}

	// The backoff passes; the composed runner (the real queue loop) runs the retry.
	env.Clock.Advance(retry.NotBefore.Sub(schedFor) + time.Minute)
	a := e2eACompose(t, env, c20cSink(t), &c20cTarget{})
	done := e2eARunUntil(t, env, a, retry.ID, nil)
	if done.Status != string(status.Success) {
		t.Fatalf("the retry ended %s (%s) fault=%s, want SUCCESS; detail=%s", done.Status, p219Reason(done), func() string {
			if done.FaultCode == nil {
				return ""
			}
			return *done.FaultCode
		}(), done.DetailJSON)
	}

	rows, err := env.DB.RowsForOccurrence(context.Background(), "backup", "cloud", schedFor)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("occurrence has %d rows, want 2 (the cut row and ONE retry): %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.FY != "" || r.PassOrder != 0 {
			t.Fatalf("row %d (%s) has FY %q pass_order %d, want FY empty and pass_order 0 in whole mode", r.ID, r.Trigger, r.FY, r.PassOrder)
		}
	}
}
