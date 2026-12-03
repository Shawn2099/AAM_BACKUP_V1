package winsys

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// The two time actions (P166 (5)): the exact w32tm arguments, and starting W32Time only when it is not running.
func TestTimeQueryResyncAndStart(t *testing.T) {
	ctx := context.Background()
	var gotName string
	var gotArgs []string
	q := TimeQuery{Tool: func(_ context.Context, name string, args []string, _ time.Duration) ToolResult {
		gotName, gotArgs = name, args
		return ToolResult{Exit: 0}
	}}
	if err := q.Resync(ctx); err != nil || gotName != "w32tm" || strings.Join(gotArgs, " ") != "/resync /nowait" {
		t.Errorf("resync: %v name=%q args=%v", err, gotName, gotArgs)
	}
	q.Tool = func(context.Context, string, []string, time.Duration) ToolResult {
		return ToolResult{Exit: 1, Stderr: "The computer did not resync because no time data was available."}
	}
	if err := q.Resync(ctx); !errors.Is(err, ErrTimeQuery) {
		t.Errorf("failed resync: err = %v", err)
	}

	state := StateStopped
	starts := 0
	svcQ := TimeQuery{
		QuerySvc: func(name string) (ServiceInfo, error) {
			if name != TimeServiceName {
				t.Errorf("query %q", name)
			}
			return ServiceInfo{State: state}, nil
		},
		StartSvc: func(name string) error {
			starts++
			if name != TimeServiceName {
				t.Errorf("start %q", name)
			}
			state = StateRunning
			return nil
		},
	}
	if err := svcQ.StartTimeService(ctx); err != nil || starts != 1 {
		t.Errorf("stopped: err=%v starts=%d", err, starts)
	}
	if err := svcQ.StartTimeService(ctx); err != nil || starts != 1 {
		t.Errorf("running: err=%v starts=%d, want no second start", err, starts)
	}
	state = StateStopped
	svcQ.StartSvc = func(string) error { starts++; return errors.New("access denied") }
	if err := svcQ.StartTimeService(ctx); !errors.Is(err, ErrTimeQuery) {
		t.Errorf("start failure: err = %v", err)
	}
}
