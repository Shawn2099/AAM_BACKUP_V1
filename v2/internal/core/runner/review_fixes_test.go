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
		Store:    env.DB, Tool: withLog(tool), EnableGuards: true,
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
	for _, step := range []string{"probe", "size", "transfer"} {
		req, ok := tool.seen[step]
		if !ok {
			t.Fatalf("step %s never ran", step)
		}
		if len(req.Env) != 1 || len(req.Redact) != 1 {
			t.Errorf("step %s: Env=%v Redact=%v, want credential env and redaction", step, req.Env, req.Redact)
		}
	}
}

// F4 (since P43): there is no dry run and no plan. dest_files (the size step) is still persisted for the
// large-deletion mail; planned_deletes and detail.plan are no longer written, and no dryrun step runs.
func TestReview_F4_DestFilesPersistedNoPlan(t *testing.T) {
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
	if rw.DestFiles == nil || *rw.DestFiles != 100 {
		t.Fatalf("dest_files = %v, want 100", rw.DestFiles)
	}
	if rw.PlannedDeletes != nil {
		t.Fatalf("planned_deletes = %v, want NULL (no dry run)", *rw.PlannedDeletes)
	}
	var d map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rw.DetailJSON), &d); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"plan", "deletes_held"} {
		if _, ok := d[k]; ok {
			t.Errorf("detail carries %q, want none: %s", k, rw.DetailJSON)
		}
	}
	for _, c := range tool.calls {
		if c == "dryrun" {
			t.Fatalf("a dryrun step ran: %v", tool.calls)
		}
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
