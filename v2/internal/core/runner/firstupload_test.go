package runner_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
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

// RUN-202: a PARTIAL first_upload row (the quiet reason is kept, P76) writes no continuation: the
// first-upload session and its 10-hour budget are gone (P58), and the next scheduled night continues the
// upload. The row carries no detail.first_upload.
func TestRUN202_FirstUploadPartialWritesNoContinuation(t *testing.T) {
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
	if strings.Contains(first.DetailJSON, `"first_upload"`) {
		t.Fatalf("row detail %s carries first_upload, want none", first.DetailJSON)
	}

	runNASRow(t, r, env, first)

	got := nasPassRow(t, env, first.ID)
	if got.Status != string(status.Partial) || got.StatusReason == nil || *got.StatusReason != "first_upload" {
		t.Fatalf("status=%s reason=%v, want PARTIAL first_upload", got.Status, got.StatusReason)
	}
	for _, rw := range fuNASRows(t, env) {
		if rw.Status == string(status.Queued) {
			t.Fatalf("QUEUED nas row %s after a PARTIAL first_upload, want no continuation", fuDescribe(rw))
		}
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
	// F-6 (scale test F2): the next foreground run of the same (job, target) is refused while that retry waits
	// for the service (07 s6.17: no second run beside a queued one); nothing is written.
	if _, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"}); !errors.Is(err, runner.ErrBusy) {
		t.Errorf("second RunForeground err = %v, want ErrBusy", err)
	}
	if again := nasRetryTransportRows(t, env); len(again) != 1 || again[0].Status != string(status.Queued) {
		t.Errorf("retry rows after the refused run = %+v, want the one QUEUED row", again)
	}
}
