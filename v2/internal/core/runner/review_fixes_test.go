package runner_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
)

// Regression tests for code-review findings 2-5 (docs/code-review/).

// F2: the MISSED gap row must reach the notifier (it was read through the read pool
// before commit and silently dropped).
func TestReview_F2_GapRowNotified(t *testing.T) {
	r, env, ntf := newTestRunner(t, 0)
	now := env.Clock.Now()
	_, err := r.EnqueueOccurrence(context.Background(), runner.OccurrenceWrite{
		Spec: runner.OccurrenceSpec{Job: "backup", Target: "cloud", ScheduledFor: now, Trigger: "scheduled"},
		Gap:  &runner.GapRow{ScheduledFor: now.Add(-24 * time.Hour), MissedCount: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ntf.ended) != 1 {
		t.Fatalf("OnRunEnd calls = %d, want 1 (gap row)", len(ntf.ended))
	}
	g := ntf.ended[0]
	if g.Status != "MISSED" || g.StatusReason == nil || *g.StatusReason != "gap" {
		t.Fatalf("notified row = %s/%v, want MISSED/gap", g.Status, g.StatusReason)
	}
}

// envTarget is a cloud target that carries credentials in Env() like the real GCS target.
type envTarget struct{ realStubTarget }

func (envTarget) Env() []string          { return []string{"RCLONE_GCS_SERVICE_ACCOUNT_CREDENTIALS=SECRET"} }
func (envTarget) RedactValues() []string { return []string{"SECRET"} }

type recTool struct {
	*stepFakeTool
	seen map[string]rclone.Request
}

func (r *recTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	r.seen[req.Step] = req
	return r.stepFakeTool.Run(ctx, req)
}

func newEnvRunner(t *testing.T, tool runner.RcloneRunner, src string) (*runner.Runner, *store.DB) {
	t.Helper()
	_, env := newM2Runner(t, tool, src)
	cfg := config.Default()
	cfg.Source.Mode, cfg.Source.Path = "whole_drive", src
	cfg.Guards.MaxDeleteFiles, cfg.Guards.MaxDeletePercent, cfg.Guards.MinDeleteFloorFiles = 10, 1000, 5
	rr, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB, Tool: tool, EnableGuards: true,
		Targets: map[string]target.Target{"cloud": envTarget{realStubTarget{name: "cloud"}}},
		Notify:  &fakeNotifier{}, Config: func() *config.Config { return &cfg },
		Paths: env.Paths, Now: env.Clock.Now, BootID: "b1", PID: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return rr, env.DB
}

// F3: every rclone step that touches the target must get the credential env + redaction.
func TestReview_F3_MeasureStepsCarryEnv(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("x"), 0o644)
	tool := &recTool{
		stepFakeTool: &stepFakeTool{
			probeStdout: `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`, markerStdout: `{"marker_id":"m1"}`,
			sizeStdout: `{"count":10,"bytes":1}`, dryDeletes: 1,
		},
		seen: map[string]rclone.Request{},
	}
	r, db := newEnvRunner(t, tool, src)
	_ = db.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")
	if _, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"probe", "size", "dryrun", "transfer"} {
		req, ok := tool.seen[step]
		if !ok {
			t.Fatalf("step %s never ran", step)
		}
		if len(req.Env) != 1 || len(req.Redact) != 1 {
			t.Errorf("step %s: Env=%v Redact=%v, want credential env and redaction", step, req.Env, req.Redact)
		}
	}
}

// F4: the plan is persisted (detail_json.plan + planned_deletes/dest_files columns).
func TestReview_F4_PlanPersisted(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("x"), 0o644)
	tool := &stepFakeTool{
		probeStdout: `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`, markerStdout: `{"marker_id":"m1"}`,
		sizeStdout: `{"count":100,"bytes":1}`, dryDeletes: 3,
	}
	r, env := newM2Runner(t, tool, src)
	_ = env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")
	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "t"})
	if err != nil {
		t.Fatal(err)
	}
	rw, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
	if rw.PlannedDeletes == nil || *rw.PlannedDeletes != 3 {
		t.Fatalf("planned_deletes = %v, want 3", rw.PlannedDeletes)
	}
	if rw.DestFiles == nil || *rw.DestFiles != 100 {
		t.Fatalf("dest_files = %v, want 100", rw.DestFiles)
	}
	var d struct {
		Plan map[string]float64 `json:"plan"`
	}
	if err := json.Unmarshal([]byte(rw.DetailJSON), &d); err != nil {
		t.Fatal(err)
	}
	// limit = min(10, max(5, 10% of 100)) = 10 -> max_delete = 10
	if d.Plan["planned_real"] != 3 || d.Plan["max_delete"] != 10 || d.Plan["allowance"] != 10 {
		t.Fatalf("plan = %v", d.Plan)
	}
}

// F4: the fail-safe accounting counts a crashed SYNC row (files_deleted NULL) by its max_delete.
func TestReview_F4_CrashedRowCountsTowardAllowance(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("x"), 0o644)
	tool := &stepFakeTool{
		probeStdout: `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`, markerStdout: `{"marker_id":"m1"}`,
		sizeStdout: `{"count":100,"bytes":1}`, dryDeletes: 0,
	}
	r, env := newM2Runner(t, tool, src)
	_ = env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")
	sched := env.Clock.Now()

	// Earlier pass of the same occurrence: crashed after sync started, files_deleted never recorded.
	var cur int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		ids, err := tx.InsertOccurrence(ctx, []store.NewRun{
			{Job: "backup", Target: "cloud", PassOrder: 0, Trigger: "scheduled", ScheduledFor: sched, Status: "QUEUED", DetailJSON: "{}"},
			{Job: "backup", Target: "cloud", PassOrder: 1, Trigger: "scheduled", ScheduledFor: sched, Status: "QUEUED", DetailJSON: "{}"},
		})
		if err != nil {
			return err
		}
		prior := ids[0]
		cur = ids[1]
		if err = tx.MarkRunning(ctx, prior, store.RunStart{StartedAt: sched, BootID: "b0", PID: 9, RunDir: "x"}); err != nil {
			return err
		}
		if err = tx.StartTransfer(ctx, prior, sched); err != nil {
			return err
		}
		if err = tx.SetMode(ctx, prior, "SYNC", nil); err != nil {
			return err
		}
		return tx.MergeDetail(ctx, prior, `{"plan":{"max_delete":7}}`)
	}); err != nil {
		t.Fatal(err)
	}
	row, _ := env.DB.GetRun(ctx, cur)
	r.ExecuteRowForTest(ctx, row)
	rw, _ := env.DB.GetRun(ctx, cur)
	var d struct {
		Plan map[string]float64 `json:"plan"`
	}
	_ = json.Unmarshal([]byte(rw.DetailJSON), &d)
	// base = 100 + 7 already, limit = min(10, max(5, 10)) = 10, allowance = 10 - 7 = 3.
	if d.Plan["already_deleted"] != 7 || d.Plan["allowance"] != 3 {
		t.Fatalf("plan = %v (detail=%s)", d.Plan, rw.DetailJSON)
	}
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// F5: a first-run adopt writes a real, unique v4 UUID marker.
func TestReview_F5_MarkerIsUUIDv4(t *testing.T) {
	ctx := context.Background()
	ids := map[string]bool{}
	for i := 0; i < 5; i++ {
		src := t.TempDir()
		_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("x"), 0o644)
		tool := &stepFakeTool{probeStdout: `[]`, sizeStdout: `{"count":0,"bytes":0}`}
		r, env := newM2Runner(t, tool, src)
		_ = env.DB.SetSetting(ctx, store.KeyFirstRun("cloud"), "1")
		if _, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "t"}); err != nil {
			t.Fatal(err)
		}
		id, ok, _ := env.DB.GetSetting(ctx, store.KeyAdoptedMarkerID("cloud"))
		if !ok || !uuidV4.MatchString(id) {
			t.Fatalf("adopted marker %q is not a v4 UUID", id)
		}
		if ids[id] {
			t.Fatalf("duplicate marker id %s", id)
		}
		ids[id] = true
	}
}
