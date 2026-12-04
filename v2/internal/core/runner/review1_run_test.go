package runner_test

// Regression tests of production review 1, part 2: R1-3 (store write failure), R1-4 (repair `_versions`
// folder), R1-6 (purge on a refused destination). Through the real backup run.

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// R1-3: every write of the runs table fails (disk full). The backup worker used to pick the same QUEUED row
// again at once, thousands of times a second. It now waits a tick (Deps.Sleep, TickInterval) after a run whose
// row state could not be written, and leaves no run folder per attempt.
func TestR1_3_StoreWriteFailureBacksOff(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Path = env.SourceDir
	cfg.Source.Mode = "whole_drive"
	cfg.Cloud.Bucket = "bucket"
	var picks, ticks atomic.Int64
	ntf := &fakeNotifier{}
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Tool:     withLog(fakeTool{exit: 0}),
		Targets:  map[string]target.Target{"cloud": realStubTarget{name: "cloud"}},
		Notify:   ntf,
		Config:   func() *config.Config { picks.Add(1); return &cfg },
		Paths:    env.Paths,
		Now:      time.Now,
		Log:      applog.Discard(),
		BootID:   "b",
		PID:      1,
		Sleep: func(ctx context.Context, d time.Duration) error {
			if d == runner.TickInterval {
				ticks.Add(1)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond): // a short real wait stands in for the tick
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli"}); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", "file:"+env.Paths.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`CREATE TRIGGER review_block BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	before := picks.Load()
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = r.Run(rctx)
	n := picks.Load() - before
	var st string
	_ = raw.QueryRow(`SELECT status FROM runs WHERE job='backup' ORDER BY id LIMIT 1`).Scan(&st)
	leaves := 0
	_ = filepath.WalkDir(env.Paths.RunLogsDir(), func(p string, d os.DirEntry, e error) error {
		if e == nil && d.IsDir() && p != env.Paths.RunLogsDir() && filepath.Dir(filepath.Dir(p)) == env.Paths.RunLogsDir() {
			leaves++
		}
		return nil
	})
	t.Logf("in 2 s: runs %d, tick waits %d, run folders left %d, row %q", n, ticks.Load(), leaves, st)
	if st != "QUEUED" {
		t.Fatalf("row status %q, want QUEUED (every runs update fails)", st)
	}
	// A run reads the config a few times; at one run per 300 ms "tick" that is a few dozen reads in 2 s. Without
	// the wait the review saw about 2,600 runs in 3 s.
	if n > 60 {
		t.Fatalf("config read %d times in 2 s; the worker must wait a tick after a failed state write", n)
	}
	if ticks.Load() == 0 {
		t.Fatal("no TickInterval wait")
	}
	if len(ntf.ended) != 0 || len(ntf.pings) != 0 {
		t.Fatalf("notify told of %d rows and %d pings for rows that were never written (mail per attempt)", len(ntf.ended), len(ntf.pings))
	}
	if leaves > 0 {
		t.Fatalf("%d run folders left by attempts that could not start", leaves)
	}
}

// R1-6: the marker guard refused the destination (another install's marker): the run is BLOCKED and the old
// versions on that destination are not purged (SAFE-2).
func TestR1_6_NoPurgeWhenMarkerRefused(t *testing.T) {
	nas := &pipeNAS{pipeTarget{name: "nas", kind: "nas", root: `\\nas\share`}}
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nas}, clockOK: true})
	g.tool.guard.markerStdout = `{"marker_id":"foreign"}`
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "BLOCKED", "*", "AAM-DST-08")
	if nas.purges != 0 {
		t.Fatalf("purges = %d on a destination whose marker is not ours", nas.purges)
	}
}

// R1-6, the other side: our own destination is still purged, also on a night whose passes had nothing to do.
func TestR1_6_PurgeOnOwnDestination(t *testing.T) {
	for _, sizeOut := range []string{`{"count":5,"bytes":500}`, `{"count":0,"bytes":0}`} {
		t.Run(sizeOut, func(t *testing.T) {
			nas := &pipeNAS{pipeTarget{name: "nas", kind: "nas", root: `\\nas\share`}}
			g := newPipeRig(t, pipeOpts{targets: []target.Target{nas}, clockOK: true})
			g.tool.guard.sizeStdout = sizeOut
			if sizeOut == `{"count":0,"bytes":0}` {
				// an empty year at both ends: SUCCESS nothing_to_do
				if err := os.Remove(filepath.Join(g.src, "FY26-27", "doc.txt")); err != nil {
					t.Fatal(err)
				}
			}
			rows := g.occurrence("nas", nil)
			g.run(context.Background(), rows[0])
			g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
			if nas.purges != 1 {
				t.Fatalf("purges = %d, want 1", nas.purges)
			}
		})
	}
}

// R1-4: the NAS repair gets its own `_versions` folder, never the sync's: rclone overwrites a file already in the
// backup folder, and the sync's folder holds the night's old good versions. The rig's clock does not move, so the
// repair starts in the sync's stamp and must move on.
func TestR1_4_RepairHasItsOwnVersionsFolder(t *testing.T) {
	nas := &pipeNAS{pipeTarget{name: "nas", kind: "nas", root: `\\nas\share`}}
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nas}, checkNight: true, clockOK: true})
	g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* b.txt\n"})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	tr, rp := g.tool.steps("transfer"), g.tool.steps("repair")
	if len(tr) != 1 || len(rp) != 1 {
		t.Fatalf("transfer %d, repair %d; detail %s", len(tr), len(rp), g.row(rows[0].ID).DetailJSON)
	}
	syncDir, repDir := argAfter(tr[0].Args, "--backup-dir"), argAfter(rp[0].Args, "--backup-dir")
	if syncDir == "" || repDir == "" || syncDir == repDir {
		t.Fatalf("sync --backup-dir %q, repair --backup-dir %q: want two different folders", syncDir, repDir)
	}
}
