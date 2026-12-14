package runner_test

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/maint"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/report"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// syncBuf is a log sink the two workers can write at once.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) count(msg string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Count(s.b.String(), `msg="`+msg+`"`)
}

// #40 (CORE-3): every write of the runs table fails. On each path where the row state cannot be written the row
// stays QUEUED; the worker waits a tick (Deps.Sleep, TickInterval) before it picks it again, and leaves no run
// folder per attempt. Through the real workers (Runner.Run).
func TestC2StoreWriteFailureWaitsATick(t *testing.T) {
	cases := []struct {
		name string
		job  string
		msg  string // the log line of one failed attempt
		prep func(cfg *config.Config, d *runner.Deps)
	}{
		{"maintenance", "maintenance", "mark running failed", nil},
		{"weekly_report", "weekly_report", "mark running failed", nil},
		{"dest_off", "backup", "queued run of a switched-off destination not ended", func(cfg *config.Config, _ *runner.Deps) {
			cfg.Cloud.Schedule = "off"
		}},
		{"clock_paused", "backup", "paused rows not deferred", func(_ *config.Config, d *runner.Deps) {
			d.Clock = fcChecker(t, time.Now().Add(-2*time.Hour)) // the clock is 2 hours ahead: paused
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := tempenv.New(t, tempenv.Options{})
			cfg := config.Default()
			cfg.Source.Path = env.SourceDir
			cfg.Source.Mode = "whole_drive"
			cfg.Cloud.Bucket = "bucket"
			logs := &syncBuf{}
			var ticks atomic.Int64
			d := runner.Deps{
				DiskFree: diskfree.Fake,
				Store:    env.DB,
				Tool:     withLog(fakeTool{exit: 0}),
				Targets:  map[string]target.Target{"cloud": realStubTarget{name: "cloud"}},
				Notify:   &fakeNotifier{},
				Config:   func() *config.Config { return &cfg },
				Paths:    env.Paths,
				Now:      time.Now,
				Log:      slog.New(slog.NewTextHandler(logs, nil)),
				BootID:   "b",
				PID:      1,
				Maint:    &fakeMaint{res: maint.Result{Status: maint.StatusSuccess}},
				Report: func(context.Context, report.Kind, time.Time) (string, string, string) {
					return "SUCCESS", "", ""
				},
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
			}
			if tc.prep != nil {
				tc.prep(&cfg, &d)
			}
			r, err := runner.New(d)
			if err != nil {
				t.Fatal(err)
			}
			tgt := ""
			if tc.job == "backup" {
				tgt = "cloud"
			}
			now := time.Now()
			dl := now.Add(6 * time.Hour)
			ids := auDispInsertOccurrence(t, env, store.NewRun{Job: tc.job, Target: tgt, Trigger: "scheduled",
				ScheduledFor: now.Add(-time.Minute), DeadlineAt: &dl, Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}"})

			raw, err := sql.Open("sqlite", "file:"+env.Paths.DB())
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if _, err := raw.Exec(`CREATE TRIGGER c2_block BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
				t.Fatal(err)
			}
			rctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			_ = r.Run(rctx)

			attempts, waits := logs.count(tc.msg), ticks.Load()
			t.Logf("attempts %d, tick waits %d", attempts, waits)
			if attempts == 0 {
				t.Fatalf("the failing path %q was not taken; log:\n%s", tc.msg, logs.b.String())
			}
			// Each failed attempt is followed by one tick: at most one attempt more than the waits.
			if waits == 0 || int64(attempts) > waits+1 {
				t.Fatalf("%d attempts with %d tick waits: the worker must wait a tick after each failed state write", attempts, waits)
			}
			var st string
			_ = raw.QueryRow(`SELECT status FROM runs WHERE id=?`, ids[0]).Scan(&st)
			if st != string(status.Queued) {
				t.Fatalf("row status %q, want QUEUED", st)
			}
			leaves := 0
			_ = filepath.WalkDir(env.Paths.RunLogsDir(), func(p string, de os.DirEntry, e error) error {
				if e == nil && de.IsDir() && filepath.Dir(filepath.Dir(p)) == env.Paths.RunLogsDir() {
					leaves++
				}
				return nil
			})
			if leaves > 0 {
				t.Fatalf("%d run folders left by attempts that could not start", leaves)
			}
		})
	}
}
