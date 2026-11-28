package runner_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// fuFirstUploadBudget is FirstUploadSessionHours (spec 07 s6.10, s9): the deadline of a
// first-upload continuation is now + 10 h.
const fuFirstUploadBudget = 10 * time.Hour

// fuGoodTool is a NAS transfer that copies one file and exits 0, so the row ends SUCCESS.
func fuGoodTool() *nasRetryTool {
	return &nasRetryTool{
		base: &stepFakeTool{},
		transfer: rclone.Result{
			Exit:    0,
			Stats:   &rclone.Stats{Transfers: 1, Bytes: 100},
			Summary: rclone.Summary{CopiedCount: 1},
		},
		copied: []string{"doc.txt"},
	}
}

// fuPartialTool is a NAS transfer that exits 10 (time or first-upload limit): PARTIAL first_upload
// while the target is in first-upload state (RUN-126).
func fuPartialTool() *nasRetryTool {
	return &nasRetryTool{
		base:     &stepFakeTool{},
		transfer: rclone.Result{Exit: 10, Stats: &rclone.Stats{Transfers: 1, Bytes: 100}},
	}
}

// fuSetBaseline writes baseline_since:nas (spec 07 s6.10.1).
func fuSetBaseline(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("nas"), at)
	}); err != nil {
		t.Fatalf("set baseline: %v", err)
	}
}

// fuNASRows returns every run row of target nas.
func fuNASRows(t *testing.T, env *tempenv.Env) []store.Run {
	t.Helper()
	tgt := "nas"
	rows, err := env.DB.ListRuns(context.Background(), store.RunFilter{Target: &tgt})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	return rows
}

// fuContinuations returns the QUEUED first-upload continuation rows: trigger retry, reason
// first_upload (spec 07 s6.10 step 4).
func fuContinuations(t *testing.T, env *tempenv.Env) []store.Run {
	t.Helper()
	var out []store.Run
	for _, rw := range fuNASRows(t, env) {
		if rw.Trigger == "retry" && rw.Reason != nil && *rw.Reason == "first_upload" && rw.Status == string(status.Queued) {
			out = append(out, rw)
		}
	}
	return out
}

// fuQueuedInsert inserts one QUEUED backup row for nas with the given trigger. The scheduled
// trigger is the spec's "nightly" row (store trigger value "scheduled").
func fuQueuedInsert(t *testing.T, env *tempenv.Env, trigger string, scheduled time.Time) store.Run {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       "nas",
			FY:           "",
			PassOrder:    0,
			Trigger:      trigger,
			ScheduledFor: scheduled,
			Status:       string(status.Queued),
			AppVersion:   "test",
		})
		return err
	}); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	return nasPassRow(t, env, id)
}

// fuSession returns detail.first_upload.session of a row (0 when absent).
func fuSession(t *testing.T, row store.Run) int {
	t.Helper()
	var d struct {
		FirstUpload struct {
			Session int `json:"session"`
		} `json:"first_upload"`
	}
	if err := json.Unmarshal([]byte(row.DetailJSON), &d); err != nil {
		t.Fatalf("detail json %q: %v", row.DetailJSON, err)
	}
	return d.FirstUpload.Session
}

// fuRunEnd returns the RunEndInfo the notifier got for the terminal row id.
func fuRunEnd(n *nasRetryNotifier, id int64) (notify.RunEndInfo, bool) {
	for i, r := range n.runs {
		if r.ID == id {
			return n.infos[i], true
		}
	}
	return notify.RunEndInfo{}, false
}

// RUN-200: first-upload state is true while baseline_since is set and no good backup row started
// at or after it (spec 07 s6.10.1).
func TestRUN200_FirstUploadStateFromBaseline(t *testing.T) {
	ctx := context.Background()
	t.Run("baseline_no_good_row", func(t *testing.T) {
		src := nasPassSourceDir(t)
		_, env, _ := nasRetryRunner(t, fuGoodTool(), &nasPassTarget{free: 1 << 40}, src, false)
		fuSetBaseline(t, env, env.Clock.Now().Add(-24*time.Hour))

		got, err := runner.FirstUploadState(ctx, env.DB, "nas")
		if err != nil {
			t.Fatalf("FirstUploadState: %v", err)
		}
		if !got {
			t.Fatalf("FirstUploadState=false, want true (baseline set, no good row since)")
		}
	})
	t.Run("good_row_since_baseline", func(t *testing.T) {
		src := nasPassSourceDir(t)
		r, env, _ := nasRetryRunner(t, fuGoodTool(), &nasPassTarget{free: 1 << 40}, src, false)
		fuSetBaseline(t, env, env.Clock.Now().Add(-24*time.Hour))
		row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)
		runNASRow(t, r, env, row)
		if got := nasPassRow(t, env, row.ID); got.Status != string(status.Success) {
			t.Fatalf("setup: status=%s, want SUCCESS", got.Status)
		}

		got, err := runner.FirstUploadState(ctx, env.DB, "nas")
		if err != nil {
			t.Fatalf("FirstUploadState: %v", err)
		}
		if got {
			t.Fatalf("FirstUploadState=true, want false (a good row started after baseline_since)")
		}
	})
	t.Run("good_row_only_before_baseline", func(t *testing.T) {
		src := nasPassSourceDir(t)
		r, env, _ := nasRetryRunner(t, fuGoodTool(), &nasPassTarget{free: 1 << 40}, src, false)
		row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)
		runNASRow(t, r, env, row)
		fuSetBaseline(t, env, env.Clock.Now().Add(time.Hour))

		got, err := runner.FirstUploadState(ctx, env.DB, "nas")
		if err != nil {
			t.Fatalf("FirstUploadState: %v", err)
		}
		if !got {
			t.Fatalf("FirstUploadState=false, want true (the only good row started before baseline_since)")
		}
	})
}

// RUN-201: RunEnd.FirstUploadDone is true for the first good row after baseline_since and false
// for the next good row, so the INFO is raised once per target.
func TestRUN201_FirstUploadDoneOnce(t *testing.T) {
	src := nasPassSourceDir(t)
	r, env, n := nasRetryRunner(t, fuGoodTool(), &nasPassTarget{free: 1 << 40}, src, false)
	fuSetBaseline(t, env, env.Clock.Now().Add(-24*time.Hour))

	first := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)
	runNASRow(t, r, env, first)
	second := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)
	runNASRow(t, r, env, second)

	cases := []struct {
		name string
		row  store.Run
		want bool
	}{
		{"first_good_row", first, true},
		{"next_good_row", second, false},
	}
	for _, c := range cases {
		if got := nasPassRow(t, env, c.row.ID); got.Status != string(status.Success) {
			t.Fatalf("%s: status=%s, want SUCCESS", c.name, got.Status)
		}
		info, ok := fuRunEnd(n, c.row.ID)
		if !ok {
			t.Fatalf("%s: no RunEnd notified for row %d", c.name, c.row.ID)
		}
		if info.FirstUploadDone != c.want {
			t.Errorf("%s: FirstUploadDone=%v, want %v", c.name, info.FirstUploadDone, c.want)
		}
	}
}

// RUN-202: a PARTIAL first_upload row that completes its occurrence writes one QUEUED
// retry/first_upload continuation row in the same transaction: scheduled now, deadline now + 10 h,
// session = previous session + 1, same FY and pass, and the highest id.
func TestRUN202_FirstUploadPartialWritesContinuation(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	r, env, _ := nasRetryRunner(t, fuPartialTool(), &nasPassTarget{free: 1 << 40}, src, false)
	fuSetBaseline(t, env, env.Clock.Now().Add(-24*time.Hour))

	res, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if len(res) != 1 || len(res[0].RowIDs) != 1 {
		t.Fatalf("occurrence rows = %+v, want one backup row", res)
	}
	first := nasPassRow(t, env, res[0].RowIDs[0])
	if got := fuSession(t, first); got != 1 {
		t.Fatalf("first row session=%d, want 1", got)
	}

	runNASRow(t, r, env, first)

	got := nasPassRow(t, env, first.ID)
	if got.Status != string(status.Partial) || got.StatusReason == nil || *got.StatusReason != "first_upload" {
		t.Fatalf("status=%s reason=%v, want PARTIAL first_upload", got.Status, got.StatusReason)
	}

	cont := fuContinuations(t, env)
	if len(cont) != 1 {
		t.Fatalf("QUEUED retry/first_upload rows = %d, want 1", len(cont))
	}
	c := cont[0]
	now := env.Clock.Now()
	if !c.ScheduledFor.Equal(now) {
		t.Errorf("continuation scheduled_for=%s, want now %s", c.ScheduledFor, now)
	}
	if c.DeadlineAt == nil || !c.DeadlineAt.Equal(now.Add(fuFirstUploadBudget)) {
		t.Errorf("continuation deadline_at=%v, want now + 10 h = %s", c.DeadlineAt, now.Add(fuFirstUploadBudget))
	}
	if s := fuSession(t, c); s != 2 {
		t.Errorf("continuation detail.first_upload.session=%d, want 2", s)
	}
	if c.FY != first.FY || c.PassOrder != first.PassOrder {
		t.Errorf("continuation fy=%q pass=%d, want fy=%q pass=%d", c.FY, c.PassOrder, first.FY, first.PassOrder)
	}
	if c.ID <= first.ID {
		t.Errorf("continuation id=%d, want the highest id (> %d)", c.ID, first.ID)
	}
}

// RUN-203: no continuation is written while a QUEUED row of (backup, target) already exists.
// The positive control (the first row is PARTIAL first_upload) keeps the case meaningful.
func TestRUN203_ContinuationSkippedWhenQueuedRowExists(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	r, env, _ := nasRetryRunner(t, fuPartialTool(), &nasPassTarget{free: 1 << 40}, src, false)
	fuSetBaseline(t, env, env.Clock.Now().Add(-24*time.Hour))

	res, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	first := nasPassRow(t, env, res[0].RowIDs[0])
	nightly := fuQueuedInsert(t, env, "scheduled", env.Clock.Now())

	runNASRow(t, r, env, first)

	if got := nasPassRow(t, env, first.ID); got.Status != string(status.Partial) {
		t.Fatalf("setup: status=%s, want PARTIAL", got.Status)
	}
	var queued []int64
	for _, rw := range fuNASRows(t, env) {
		if rw.Status == string(status.Queued) {
			queued = append(queued, rw.ID)
		}
	}
	if len(queued) != 1 || queued[0] != nightly.ID {
		t.Fatalf("QUEUED rows for nas = %v, want only the nightly row %d (no continuation)", queued, nightly.ID)
	}
}

// RUN-205: a continuation and a scheduled nas row are both queued. The nas row has the lower id,
// so the queue (lowest id first) runs it before the continuation.
func TestRUN205_ScheduledRowRunsBeforeContinuation(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	r, env, _ := nasRetryRunner(t, fuPartialTool(), &nasPassTarget{free: 1 << 40}, src, false)
	fuSetBaseline(t, env, env.Clock.Now().Add(-24*time.Hour))

	res, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	first := nasPassRow(t, env, res[0].RowIDs[0])
	// D-062: a queued scheduled row for the SAME (job,target) suppresses the continuation (RUN-203),
	// so the lower-id scheduled row here belongs to another target; the queue is still lowest id first.
	var nid int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		nid, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", Trigger: "scheduled",
			ScheduledFor: env.Clock.Now(), Status: string(status.Queued), AppVersion: "test"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	nightly := nasPassRow(t, env, nid)

	runNASRow(t, r, env, first)

	cont := fuContinuations(t, env)
	if len(cont) != 1 {
		t.Fatalf("QUEUED retry/first_upload rows = %d, want 1 (continuation)", len(cont))
	}
	if nightly.ID >= cont[0].ID {
		t.Fatalf("nightly id=%d, continuation id=%d: want the nas row to have the lower id", nightly.ID, cont[0].ID)
	}
	next, err := env.DB.NextRunnable(ctx, []string{"backup"}, env.Clock.Now())
	if err != nil {
		t.Fatalf("NextRunnable: %v", err)
	}
	if next == nil || next.ID != nightly.ID {
		got := "nil"
		if next != nil {
			got = fuDescribe(*next)
		}
		t.Fatalf("next runnable=%s, want the nas row %d before continuation %d", got, nightly.ID, cont[0].ID)
	}
}

// fuDescribe is a short label for a row in a failure message.
func fuDescribe(row store.Run) string {
	reason := "NULL"
	if row.Reason != nil {
		reason = *row.Reason
	}
	return "id=" + strconv.FormatInt(row.ID, 10) + " trigger=" + row.Trigger + " reason=" + reason
}

// RUN-206: a missing baseline_since means no lower bound: the target is in first-upload state
// until a good row ever exists (spec 07 s6.10.1).
func TestRUN206_MissingBaselineMeansNoGoodRowEver(t *testing.T) {
	ctx := context.Background()
	t.Run("no_good_row_ever", func(t *testing.T) {
		src := nasPassSourceDir(t)
		_, env, _ := nasRetryRunner(t, fuGoodTool(), &nasPassTarget{free: 1 << 40}, src, false)

		got, err := runner.FirstUploadState(ctx, env.DB, "nas")
		if err != nil {
			t.Fatalf("FirstUploadState: %v", err)
		}
		if !got {
			t.Fatalf("FirstUploadState=false, want true (no baseline_since and no good row ever)")
		}
	})
	t.Run("good_row_ever_exists", func(t *testing.T) {
		src := nasPassSourceDir(t)
		r, env, _ := nasRetryRunner(t, fuGoodTool(), &nasPassTarget{free: 1 << 40}, src, false)
		row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)
		runNASRow(t, r, env, row)
		if got := nasPassRow(t, env, row.ID); got.Status != string(status.Success) {
			t.Fatalf("setup: status=%s, want SUCCESS", got.Status)
		}

		got, err := runner.FirstUploadState(ctx, env.DB, "nas")
		if err != nil {
			t.Fatalf("FirstUploadState: %v", err)
		}
		if got {
			t.Fatalf("FirstUploadState=true, want false (a good row exists)")
		}
	})
}

// RUN-243: a foreground run whose transfer fails on the transport leaves the transport retry row
// QUEUED (the foreground does not execute it), and the result is not all good.
func TestRUN243_ForegroundLeavesTransportRetryRow(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	tool := &nasRetryTool{
		base: &stepFakeTool{},
		transfer: rclone.Result{
			Exit:        1,
			StderrLines: []string{nasRetryNetPhrase},
			Stats:       &rclone.Stats{Transfers: 0},
		},
	}
	r, env, _ := nasRetryRunner(t, tool, &nasPassTarget{free: 1 << 40}, src, false)

	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if fg.AllGood {
		t.Errorf("AllGood=true, want false after a FAILED row")
	}
	if len(fg.RowIDs) != 1 {
		t.Fatalf("row ids = %v, want one backup row", fg.RowIDs)
	}
	row := nasPassRow(t, env, fg.RowIDs[0])
	if row.Status != string(status.Failed) || nasRetryFault(row) != faults.CodeNAS07 {
		t.Fatalf("status=%s fault=%s, want FAILED %s", row.Status, nasRetryFault(row), faults.CodeNAS07)
	}
	retries := nasRetryTransportRows(t, env)
	if len(retries) != 1 {
		t.Fatalf("transport retry rows = %d, want 1", len(retries))
	}
	if retries[0].Status != string(status.Queued) {
		t.Errorf("transport retry row status=%s, want QUEUED", retries[0].Status)
	}
}
