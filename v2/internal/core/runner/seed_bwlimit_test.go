package runner_test

import (
	"context"
	"encoding/json"
	"testing"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// The first-upload seed bandwidth limit is gone (P58, ARCHITECTURE s15): every cloud transfer uses
// cloud.bwlimit, in first-upload state too, and no limit is frozen into the row.

// sbwBWLimitValue is a nightly cloud.bwlimit used by the fallback sub-cases.
const sbwBWLimitValue = "4M"

// sbwTool records the argv of every transfer step and reports a clean exit 0 for every step, so a
// cloud row ends SUCCESS and the recorded argv is the one the runner built (07 s6.10.6).
type sbwTool struct {
	transferArgs [][]string
}

func (f *sbwTool) CheckVersion(context.Context, string) (string, string) {
	return "v1.76.0", ""
}

func (f *sbwTool) Run(_ context.Context, req rclone.Request) (rclone.Result, error) {
	if req.Step == "transfer" {
		f.transferArgs = append(f.transferArgs, append([]string(nil), req.Args...))
	}
	return rclone.Result{Exit: 0, Stats: &rclone.Stats{}}, nil
}

// sbwEnv is a runner with the cloud target "cloud" only.
type sbwEnv struct {
	r    *runner.Runner
	env  *tempenv.Env
	tool *sbwTool
	cfg  *config.Config
}

// sbwNewEnv builds the runner with cloud.bwlimit = bw.
func sbwNewEnv(t *testing.T, bw string) *sbwEnv {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Path = env.SourceDir
	cfg.Source.Mode = "whole_drive"
	cfg.Cloud.Bucket = "bucket"
	cfg.Cloud.BWLimit = bw

	tool := &sbwTool{}
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Tool:     withLog(tool),
		Targets:  map[string]target.Target{"cloud": realStubTarget{name: "cloud"}},
		Notify:   &fakeNotifier{},
		Config:   func() *config.Config { return &cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		BootID:   "b1",
		PID:      1,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return &sbwEnv{r: r, env: env, tool: tool, cfg: &cfg}
}

// sbwEnqueue enqueues one cloud backup for actor and returns the QUEUED row ids it wrote.
func sbwEnqueue(t *testing.T, e *sbwEnv, actor string) []store.Run {
	t.Helper()
	ctx := context.Background()
	res, err := e.r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: actor})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	var rows []store.Run
	for _, oc := range res {
		for _, id := range oc.RowIDs {
			rw, err := e.env.DB.GetRun(ctx, id)
			if err != nil {
				t.Fatalf("get run %d: %v", id, err)
			}
			rows = append(rows, rw)
		}
	}
	return rows
}

// sbwExecute runs one enqueued cloud row through the runner.
func sbwExecute(e *sbwEnv, row store.Run) {
	e.r.ExecuteRowForTest(context.Background(), row)
}

// sbwLastArgs returns the argv of the most recent transfer step (nil when none ran).
func sbwLastArgs(e *sbwEnv) []string {
	if len(e.tool.transferArgs) == 0 {
		return nil
	}
	return e.tool.transferArgs[len(e.tool.transferArgs)-1]
}

// sbwBWLimit returns the value that follows "--bwlimit" in argv and whether the flag is present.
func sbwBWLimit(args []string) (string, bool) {
	for i, a := range args {
		if a == "--bwlimit" && i+1 < len(args) {
			return args[i+1], true
		}
		if a == "--bwlimit" {
			return "", true
		}
	}
	return "", false
}

// sbwHasFirstUploadDetail reports whether detail_json of a row carries a first_upload key.
func sbwHasFirstUploadDetail(t *testing.T, row store.Run) bool {
	t.Helper()
	var d map[string]json.RawMessage
	if err := json.Unmarshal([]byte(row.DetailJSON), &d); err != nil {
		t.Fatalf("detail json %q: %v", row.DetailJSON, err)
	}
	_, ok := d["first_upload"]
	return ok
}

// sbwQueuedCloud counts the QUEUED rows of target cloud.
func sbwQueuedCloud(t *testing.T, e *sbwEnv) int {
	t.Helper()
	tgt := "cloud"
	rows, err := e.env.DB.ListRuns(context.Background(), store.RunFilter{Target: &tgt})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	n := 0
	for _, rw := range rows {
		if rw.Status == string(status.Queued) {
			n++
		}
	}
	return n
}

// sbwSeedGoodRow runs one cloud backup that ends SUCCESS. Afterwards no good row is missing since
// the zero baseline, so the target leaves first-upload state (07 s6.10.1).
func sbwSeedGoodRow(t *testing.T, e *sbwEnv) {
	t.Helper()
	rows := sbwEnqueue(t, e, "cli:test")
	if len(rows) != 1 {
		t.Fatalf("setup enqueue rows = %d, want 1", len(rows))
	}
	sbwExecute(e, rows[0])
	after, err := e.env.DB.GetRun(context.Background(), rows[0].ID)
	if err != nil || after.Status != string(status.Success) {
		t.Fatalf("setup row not SUCCESS: err=%v status=%q", err, after.Status)
	}
}

// RUN-207: while the cloud target is in first-upload state, the transfer argv carries cloud.bwlimit
// (the seed limit is gone, P58) and the row carries no detail.first_upload.
func TestRUN207_FirstUploadUsesCloudBWLimit(t *testing.T) {
	e := sbwNewEnv(t, sbwBWLimitValue)
	ctx := context.Background()
	fu, err := runner.FirstUploadState(ctx, e.env.DB, "cloud")
	if err != nil || !fu {
		t.Fatalf("precondition: fresh cloud target must be in first-upload state (fu=%v err=%v)", fu, err)
	}

	rows := sbwEnqueue(t, e, "cli:test")
	if len(rows) != 1 {
		t.Fatalf("enqueue rows = %d, want 1", len(rows))
	}
	if sbwHasFirstUploadDetail(t, rows[0]) {
		t.Errorf("row detail %s carries first_upload, want none", rows[0].DetailJSON)
	}
	sbwExecute(e, rows[0])

	args := sbwLastArgs(e)
	if args == nil {
		t.Fatalf("no transfer step ran")
	}
	val, ok := sbwBWLimit(args)
	if !ok || val != sbwBWLimitValue {
		t.Errorf("transfer --bwlimit = %q (present=%v), want cloud.bwlimit %q; argv=%q", val, ok, sbwBWLimitValue, args)
	}
}

// RUN-208: once the target has left first-upload state (a good row exists), the transfer argv
// uses cloud.bwlimit; with cloud.bwlimit "" the flag is omitted.
func TestRUN208_CloudBWLimitAfterFirstUpload(t *testing.T) {
	t.Run("cloud.bwlimit used", func(t *testing.T) {
		e := sbwNewEnv(t, sbwBWLimitValue)
		sbwSeedGoodRow(t, e)
		fu, err := runner.FirstUploadState(context.Background(), e.env.DB, "cloud")
		if err != nil || fu {
			t.Fatalf("precondition: target must have left first-upload state (fu=%v err=%v)", fu, err)
		}

		rows := sbwEnqueue(t, e, "cli:test")
		if len(rows) != 1 {
			t.Fatalf("enqueue rows = %d, want 1", len(rows))
		}
		sbwExecute(e, rows[0])

		args := sbwLastArgs(e)
		if args == nil {
			t.Fatalf("no transfer step ran")
		}
		val, ok := sbwBWLimit(args)
		if !ok || val != sbwBWLimitValue {
			t.Errorf("transfer --bwlimit = %q (present=%v), want cloud.bwlimit %q; argv=%q", val, ok, sbwBWLimitValue, args)
		}
	})

	t.Run("omitted when cloud.bwlimit empty", func(t *testing.T) {
		e := sbwNewEnv(t, "")
		sbwSeedGoodRow(t, e)

		rows := sbwEnqueue(t, e, "cli:test")
		if len(rows) != 1 {
			t.Fatalf("enqueue rows = %d, want 1", len(rows))
		}
		sbwExecute(e, rows[0])

		args := sbwLastArgs(e)
		if args == nil {
			t.Fatalf("no transfer step ran")
		}
		if val, ok := sbwBWLimit(args); ok {
			t.Errorf("transfer carries --bwlimit %q, want no flag; argv=%q", val, args)
		}
	})
}

// RUN-209: the enqueue made by setup with all checks PASS leaves exactly one cloud occurrence QUEUED
// with no user action (SET-060 is the setup side of this step), and it runs with cloud.bwlimit.
func TestRUN209_FirstUploadStartsAutomatically(t *testing.T) {
	for _, run := range []string{"once"} {
		t.Run(run, func(t *testing.T) {
			e := sbwNewEnv(t, sbwBWLimitValue)

			rows := sbwEnqueue(t, e, "setup")
			if len(rows) != 1 {
				t.Fatalf("setup enqueue rows = %d, want 1", len(rows))
			}
			if n := sbwQueuedCloud(t, e); n != 1 {
				t.Errorf("QUEUED cloud rows after setup enqueue = %d, want exactly 1", n)
			}

			sbwExecute(e, rows[0])

			args := sbwLastArgs(e)
			if args == nil {
				t.Fatalf("no transfer step ran")
			}
			val, ok := sbwBWLimit(args)
			if !ok || val != sbwBWLimitValue {
				t.Errorf("transfer --bwlimit = %q (present=%v), want cloud.bwlimit %q; argv=%q", val, ok, sbwBWLimitValue, args)
			}
		})
	}
}
