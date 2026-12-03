package runner_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

type stepFakeTool struct {
	probeStdout  string
	probeExit    int
	markerStdout string
	markerExit   int
	sizeStdout   string
	sizeExit     int
	dryDeletes   int64
	dryCopies    int64
	dryBytes     int64
	transferExit int
	checkExit    int
	diffContent  string
	calls        []string
	transferArgs []string
}

func (f *stepFakeTool) CheckVersion(_ context.Context, _ string) (string, string) {
	return "v1.76.0", ""
}

func (f *stepFakeTool) Run(_ context.Context, req rclone.Request) (rclone.Result, error) {
	f.calls = append(f.calls, req.Step)
	if req.Step == "transfer" {
		f.transferArgs = append([]string(nil), req.Args...)
	}
	writeStdout := func(data string) (string, int64) {
		p := filepath.Join(req.RunDir, req.Step+".stdout")
		_ = os.WriteFile(p, []byte(data), 0o600)
		return p, 0
	}
	switch req.Step {
	case "probe":
		p, off := writeStdout(f.probeStdout)
		return rclone.Result{Step: "probe", Exit: f.probeExit, StdoutPath: p, StdoutOffset: off}, nil
	case "marker_read":
		p, off := writeStdout(f.markerStdout)
		return rclone.Result{Step: "marker_read", Exit: f.markerExit, StdoutPath: p, StdoutOffset: off}, nil
	case "marker_write":
		// Simulate writing marker.json content so re-read sees it.
		b, _ := os.ReadFile(filepath.Join(req.RunDir, "marker.json"))
		f.markerStdout = string(b)
		f.markerExit = 0
		return rclone.Result{Step: "marker_write", Exit: 0}, nil
	case "size":
		p, off := writeStdout(f.sizeStdout)
		return rclone.Result{Step: "size", Exit: f.sizeExit, StdoutPath: p, StdoutOffset: off}, nil
	case "transfer":
		return rclone.Result{
			Step:  "transfer",
			Exit:  f.transferExit,
			Stats: &rclone.Stats{Transfers: 1, Bytes: 100, Deletes: f.dryDeletes},
			Summary: rclone.Summary{
				CopiedCount: 1, // a real transfer logs one "Copied" line per file
			},
		}, nil
	case "rerun":
		// The skip rerun (phase B) ends clean: exit 0, no errors.
		return rclone.Result{Step: "rerun", Exit: 0, Stats: &rclone.Stats{}}, nil
	case "check":
		if f.diffContent != "" {
			_ = os.WriteFile(filepath.Join(req.RunDir, "diff.txt"), []byte(f.diffContent), 0o600)
		}
		return rclone.Result{Step: "check", Exit: f.checkExit}, nil
	case "full_check", "recheck":
		// An unscripted full check is clean (the final backup of the old year needs one, P84).
		if p := argAfter(req.Args, "--combined"); p != "" {
			_ = os.WriteFile(p, []byte("= doc.txt\n"), 0o600)
		}
		return rclone.Result{Step: req.Step, Exit: 0}, nil
	default:
		return rclone.Result{Step: req.Step, Exit: 0}, nil
	}
}

func newM2Runner(t *testing.T, tool runner.RcloneRunner, srcDir string) (*runner.Runner, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	cfg.Source.Path = srcDir
	cfg.Guards.MaxDeleteFiles = 10
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 5

	r, err := runner.New(runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         withLog(tool),
		Targets:      map[string]target.Target{"cloud": realStubTarget{name: "cloud"}},
		Notify:       &fakeNotifier{},
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		BootID:       "b1",
		PID:          1,
		EnableGuards: true,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return r, env
}

func TestRUN_M2_GuardsAndVerify(t *testing.T) {
	ctx := context.Background()

	t.Run("happy path first_run adopt + SYNC + clean verify", func(t *testing.T) {
		src := t.TempDir()
		_ = os.WriteFile(filepath.Join(src, "doc.txt"), []byte("hi"), 0o644)

		tool := &stepFakeTool{
			probeStdout: `[]`,
			sizeStdout:  `{"count":100,"bytes":1000}`,
			dryDeletes:  2,
			dryCopies:   1,
			dryBytes:    100,
			checkExit:   0,
		}
		r, env := newM2Runner(t, tool, src)
		_ = env.DB.SetSetting(ctx, store.KeyFirstRun("cloud"), "1")

		fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
		if err != nil || !fg.AllGood {
			t.Fatalf("fg=%+v err=%v", fg, err)
		}
		rw, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
		if rw.Status != string(status.Success) {
			t.Fatalf("status=%s fault=%v detail=%s", rw.Status, rw.FaultCode, rw.DetailJSON)
		}
		adopted, ok, _ := env.DB.GetSetting(ctx, store.KeyAdoptedMarkerID("cloud"))
		if !ok || adopted == "" {
			t.Fatalf("expected adopted_marker_id set, got %q (%v)", adopted, ok)
		}
	})

	t.Run("G1 blocks empty source when dest has files", func(t *testing.T) {
		src := t.TempDir() // empty
		tool := &stepFakeTool{
			probeStdout:  `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`,
			markerStdout: `{"marker_id":"m1"}`,
			sizeStdout:   `{"count":5,"bytes":500}`,
		}
		r, env := newM2Runner(t, tool, src)
		_ = env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")

		fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
		if err != nil || fg.AllGood {
			t.Fatalf("expected blocked, got fg=%+v err=%v", fg, err)
		}
		rw, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
		if rw.Status != string(status.Blocked) || rw.FaultCode == nil || *rw.FaultCode != faults.CodeSRC03 {
			t.Fatalf("got status=%s fault=%v", rw.Status, rw.FaultCode)
		}
	})

	// P43: deletions are never held. Many deletions (8 of 10 destination files, over every limit) are
	// applied by rclone sync in the same run, with no --max-delete and no dry run: SUCCESS, mode SYNC.
	t.Run("large deletion is applied in the same run", func(t *testing.T) {
		src := t.TempDir()
		_ = os.WriteFile(filepath.Join(src, "doc.txt"), []byte("hi"), 0o644)

		tool := &stepFakeTool{
			probeStdout:  `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`,
			markerStdout: `{"marker_id":"m1"}`,
			sizeStdout:   `{"count":10,"bytes":1000}`,
			dryDeletes:   8, // the transfer reports 8 deletes
		}
		r, env := newM2Runner(t, tool, src)
		_ = env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")

		fg, _ := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
		rw, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
		if rw.Status != string(status.Success) || rw.FaultCode != nil {
			t.Fatalf("status=%s fault=%v, want SUCCESS with no fault (detail %s)", rw.Status, rw.FaultCode, rw.DetailJSON)
		}
		if rw.Mode == nil || *rw.Mode != "SYNC" || rw.DecisionID != nil {
			t.Fatalf("mode=%v decision=%v, want SYNC with no decision", rw.Mode, rw.DecisionID)
		}
		if rw.FilesDeleted == nil || *rw.FilesDeleted != 8 {
			t.Fatalf("files_deleted=%v, want 8", rw.FilesDeleted)
		}
		if len(tool.transferArgs) == 0 || tool.transferArgs[0] != "sync" {
			t.Fatalf("transfer argv = %v, want rclone sync", tool.transferArgs)
		}
		if slices.Contains(tool.transferArgs, "--max-delete") {
			t.Fatalf("transfer argv carries --max-delete: %v", tool.transferArgs)
		}
		if slices.Contains(tool.calls, "dryrun") {
			t.Fatalf("a dryrun step ran: %v", tool.calls)
		}
	})

	t.Run("daily verify differences -> CHECK_FAILED AAM-CHK-01", func(t *testing.T) {
		src := t.TempDir()
		p := filepath.Join(src, "old.txt")
		_ = os.WriteFile(p, []byte("hi"), 0o644)
		oldT := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		_ = os.Chtimes(p, oldT, oldT)

		tool := &stepFakeTool{
			probeStdout:  `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`,
			markerStdout: `{"marker_id":"m1"}`,
			sizeStdout:   `{"count":10,"bytes":1000}`,
			dryDeletes:   1,
			checkExit:    1,
			diffContent:  "+ old.txt\n",
		}
		r, env := newM2Runner(t, tool, src)
		_ = env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")

		fg, _ := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
		rw, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
		if rw.Status != string(status.CheckFailed) || rw.FaultCode == nil || *rw.FaultCode != faults.CodeCHK01 {
			t.Fatalf("expected CHECK_FAILED/AAM-CHK-01, got status=%s fault=%v detail=%s", rw.Status, rw.FaultCode, rw.DetailJSON)
		}
		var det map[string]any
		_ = json.Unmarshal([]byte(rw.DetailJSON), &det)
		if _, ok := det["deletes_held"]; ok {
			t.Fatalf("detail carries deletes_held (removed with P43): %s", rw.DetailJSON)
		}
	})
}

var _ = fmt.Sprintf

// argValue returns the value following flag in args ("" if absent); "flag=value" is accepted too.
func argValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, flag+"="); ok {
			return v
		}
	}
	return ""
}

// A normal sync passes the cloud time limit to rclone and no --max-delete (P43).
func TestRunnerTransferLimitsReachRclone(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "doc.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := &stepFakeTool{
		probeStdout:  `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`,
		markerStdout: `{"marker_id":"m1"}`,
		sizeStdout:   `{"count":10,"bytes":1000}`,
		dryDeletes:   1,
	}
	r, env := newM2Runner(t, tool, src)
	_ = env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "m1")
	if _, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tool.transferArgs, "--max-delete") {
		t.Errorf("transfer argv carries --max-delete: %v", tool.transferArgs)
	}
	want := (time.Duration(config.Default().Cloud.MaxHours) * time.Hour)
	got := argValue(tool.transferArgs, "--max-duration")
	if d, err := time.ParseDuration(got); err != nil || d > want || d < want-time.Minute {
		t.Errorf("--max-duration = %q, want about %v (argv %v)", got, want, tool.transferArgs)
	}
}
