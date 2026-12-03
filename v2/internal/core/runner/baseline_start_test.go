package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/rclone"
	"aam/internal/store"
)

// slowTool lets time pass in every tool step, as a real probe or NAS wake does.
type slowTool struct {
	runner.RcloneRunner
	tick func()
}

func (s slowTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	s.tick()
	return s.RcloneRunner.Run(ctx, req)
}

// The run that adopts an empty target must itself end the first-upload state, even though the
// adopt happens some time after the run started. Otherwise the next pass is a first upload again
// and a second "Initial backup complete" mail goes out.
func TestAdoptingRunEndsFirstUploadState(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "doc.txt"), []byte("hi"), 0o644)

	var advance func()
	tool := slowTool{&stepFakeTool{probeStdout: `[]`, sizeStdout: `{"count":0,"bytes":0}`, dryCopies: 1}, func() { advance() }}
	r, env := newM2Runner(t, tool, src)
	advance = func() { env.Clock.Advance(7 * time.Second) }
	_ = env.DB.SetSetting(ctx, store.KeyFirstRun("cloud"), "1")

	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
	if err != nil || !fg.AllGood {
		t.Fatalf("fg=%+v err=%v", fg, err)
	}
	still, err := runner.FirstUploadState(ctx, env.DB, "cloud")
	if err != nil {
		t.Fatal(err)
	}
	if still {
		base, _ := env.DB.GetTime(ctx, store.KeyBaselineSince("cloud"))
		row, _ := env.DB.GetRun(ctx, fg.RowIDs[0])
		t.Fatalf("still in first-upload state: baseline_since=%v, run started=%v", base, row.StartedAt)
	}
}
