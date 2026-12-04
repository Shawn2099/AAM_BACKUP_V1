package runner_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/maint"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// c2PanicMaint panics inside the light worker.
type c2PanicMaint struct{}

func (c2PanicMaint) Run(context.Context, store.Run) maint.Result {
	c2MaintBoom()
	return maint.Result{}
}

func c2MaintBoom() { panic(errors.New("maintenance exploded")) }

// #48 (SURF-03): a panic in a worker goroutine is not lost. Run stops the other worker and panics again in the
// caller's goroutine with a *runner.WorkerPanic carrying the worker's own stack.
func TestC2WorkerPanicReachesTheCaller(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	r, err := runner.New(runner.Deps{DiskFree: diskfree.Fake, Store: env.DB, Paths: env.Paths, Now: time.Now,
		Log: applog.Discard(), Config: func() *config.Config { return &cfg }, Maint: c2PanicMaint{}, Notify: &fakeNotifier{}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	auDispInsertOccurrence(t, env, store.NewRun{Job: "maintenance", Trigger: "scheduled", ScheduledFor: now.Add(-time.Minute),
		Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}"})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var rec any
	func() {
		defer func() { rec = recover() }()
		_ = r.Run(ctx)
	}()
	if ctx.Err() != nil {
		t.Fatalf("Run returned only at the test timeout: the panic did not stop the workers (recovered %v)", rec)
	}
	wp, ok := rec.(*runner.WorkerPanic)
	if !ok {
		t.Fatalf("recovered %T %v, want *runner.WorkerPanic", rec, rec)
	}
	if wp.Worker != "light" || !strings.Contains(wp.Error(), "maintenance exploded") {
		t.Fatalf("worker panic = %q (%s)", wp.Error(), wp.Worker)
	}
	if !strings.Contains(string(wp.Stack), "c2MaintBoom") {
		t.Fatalf("stack does not show where the worker panicked:\n%s", wp.Stack)
	}
}
