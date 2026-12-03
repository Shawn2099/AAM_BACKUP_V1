package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// m4Clock starts an httptest server whose HEAD answers with a Date header offset from the fake
// clock by skew. It returns a checker wired to that server only, so no test reaches the network.
// hits counts the requests the checker sent.
func m4Clock(t *testing.T, env *tempenv.Env, skew time.Duration, hits *atomic.Int64) *clockcheck.Checker {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Date", env.Clock.Now().Add(skew).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return &clockcheck.Checker{Client: srv.Client(), URL: srv.URL, URLFallback: srv.URL}
}

// m4App composes the app in fy mode over env with the given clock checker.
func m4App(t *testing.T, env *tempenv.Env, chk *clockcheck.Checker) *App {
	t.Helper()
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = env.SourceDir
	cfg.Cloud.Bucket = "b"
	a, err := compose(env.Paths, &cfg, nil, nil, env.DB, env.Clock.Now, nil, composeSeams{clock: chk, diskFree: diskfree.Fake, snapshots: &winsys.FakeSnapshots{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return a
}

// runM4Maintenance runs one maintenance row through the composed runner and returns it.
func runM4Maintenance(t *testing.T, env *tempenv.Env, a *App) store.Run {
	t.Helper()
	fg, err := a.Runner.RunForeground(context.Background(), runner.ManualRequest{Job: "maintenance", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground rows = %v, want one maintenance row", fg.RowIDs)
	}
	row, err := env.DB.GetRun(context.Background(), fg.RowIDs[0])
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return row
}

// M4 composition: the maintenance row runs the real maint job, which checks the clock through the
// checker compose was given (clock_last is written by maint and the row carries detail.clock).
func TestM4Compose_MaintenanceRowRunsWithClockChecker(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	var hits atomic.Int64
	a := m4App(t, env, m4Clock(t, env, 0, &hits))

	row := runM4Maintenance(t, env, a)
	if row.Status != string(status.Success) {
		t.Fatalf("maintenance status = %q fault=%v, want SUCCESS", row.Status, row.FaultCode)
	}
	if hits.Load() == 0 {
		t.Fatal("clock checker sent no request: the maintenance job did not use the injected checker")
	}
	raw, ok, err := env.DB.GetSetting(context.Background(), store.KeyClockLast)
	if err != nil || !ok {
		t.Fatalf("clock_last missing: ok=%v err=%v", ok, err)
	}
	if want := `"result":"OK"`; !strings.Contains(raw, want) {
		t.Fatalf("clock_last = %s, want %s", raw, want)
	}
	if !strings.Contains(row.DetailJSON, `"clock"`) {
		t.Fatalf("detail_json %s has no clock section", row.DetailJSON)
	}
}

// A SKEWED clock fails the maintenance row with AAM-CLK-03 (07 s6.15 step 6), and the wiring
// records SKEWED in clock_last.
func TestM4Compose_SkewedClockFailsMaintenance(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	var hits atomic.Int64
	a := m4App(t, env, m4Clock(t, env, -2*time.Hour, &hits))

	row := runM4Maintenance(t, env, a)
	if row.Status != string(status.Failed) {
		t.Fatalf("maintenance status = %q, want FAILED", row.Status)
	}
	if row.FaultCode == nil || *row.FaultCode != faults.CodeCLK03 {
		t.Fatalf("fault = %v, want %s", row.FaultCode, faults.CodeCLK03)
	}
	raw, _, err := env.DB.GetSetting(context.Background(), store.KeyClockLast)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"result":"SKEWED"`) {
		t.Fatalf("clock_last = %s, want SKEWED", raw)
	}
}
