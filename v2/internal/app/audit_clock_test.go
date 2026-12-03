package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/audit"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/tempenv"
)

// "Verify now" on an unconfirmed clock, through the composed app (real runner prepare, real notify): the check
// does not run, the row ends FAILED with the clock code and says why, and the clock incident is opened under the
// one key for the PC clock. A wrong clock gives AAM-CLK-03; a clock that cannot be checked gives AAM-CLK-02.
func TestAuditClockGateWiring(t *testing.T) {
	cases := []struct {
		name   string
		clock  func(t *testing.T, now func() time.Time, hits *atomic.Int64) *clockcheck.Checker
		code   string
		reason string
	}{
		{"wrong clock", func(t *testing.T, now func() time.Time, hits *atomic.Int64) *clockcheck.Checker {
			return acClock(t, hits, func(w http.ResponseWriter) {
				w.Header().Set("Date", now().Add(2*time.Hour).UTC().Format(http.TimeFormat))
			})
		}, faults.CodeCLK03, "clock_wrong"},
		{"cannot check", func(t *testing.T, _ func() time.Time, hits *atomic.Int64) *clockcheck.Checker {
			return acClock(t, hits, func(w http.ResponseWriter) { w.Header()["Date"] = nil })
		}, faults.CodeCLK02, "clock_cannot_check"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := c20cEnv(t)
			sink := c20cSink(t)
			cfg := c20cConfig(env, sink)
			c20cSeedGoodCloudBackup(t, env, c20cBaselineFY)

			now := env.Clock.Now()
			id := c20cInsertQueued(t, env, store.NewRun{
				Job: "weekly_audit", Target: "cloud", FY: c20cAuditFY, PassOrder: 1,
				Trigger: "manual", ScheduledFor: now, DeadlineAt: c20cPtrTime(now.Add(6 * time.Hour)),
				Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
			})
			day, leaf := runlog.Name(now, "weekly_audit", "cloud", c20cAuditFY, id)
			diffPath := filepath.Join(env.Paths.RunLogsDir(), day, leaf, "diff.txt")
			calls := c20cInstallFakeRclone(t, env, []testsupport.Rule{{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"}, {
				Cmd: "check", Exit: 0, WriteFiles: []testsupport.FileSpec{{Path: diffPath, Body: "= a.txt\n"}},
			}})

			var hits atomic.Int64
			a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{},
				tc.clock(t, env.Clock.Now, &hits), c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}})
			if err != nil {
				t.Fatalf("compose: %v", err)
			}

			key := notify.IncidentKey("clock", "", "", tc.code, "")
			row, inc := acRunUntilIncident(t, env, a, id, key)
			if hits.Load() == 0 {
				t.Fatal("the clock checker was never asked")
			}
			if row.Status != string(status.Failed) || row.FaultCode == nil || *row.FaultCode != tc.code {
				t.Fatalf("row = (%s, %v), want (FAILED, %s)", row.Status, row.FaultCode, tc.code)
			}
			var detail struct {
				Audit map[string]any `json:"audit"`
				Clock map[string]any `json:"clock"`
			}
			if err := json.Unmarshal([]byte(row.DetailJSON), &detail); err != nil {
				t.Fatalf("detail_json %s: %v", row.DetailJSON, err)
			}
			if detail.Audit["not_run"] != audit.NotRunClock || detail.Audit["reason"] != tc.reason {
				t.Fatalf("detail.audit = %v, want not_run %s, reason %s", detail.Audit, audit.NotRunClock, tc.reason)
			}
			if detail.Clock == nil {
				t.Fatal("detail has no clock record")
			}
			for _, c := range testsupport.Calls(t, calls) {
				if len(c.Argv) > 0 && c.Argv[0] == "check" {
					t.Fatalf("rclone check ran on an unconfirmed clock: %v", c.Argv)
				}
			}
			if inc == nil || inc.ClosedAt != nil {
				t.Fatalf("incident %s = %+v, want open", key, inc)
			}
		})
	}
}

// acClock is a clock checker on a local server only; answer sets the response headers.
func acClock(t *testing.T, hits *atomic.Int64, answer func(w http.ResponseWriter)) *clockcheck.Checker {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		answer(w)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return &clockcheck.Checker{Client: srv.Client(), URL: srv.URL, URLFallback: srv.URL}
}

// acRunUntilIncident runs the composed runner until row id is terminal and incident key exists (notify hears of
// the row just after its terminal write, so the runner is kept running until then), or 20 s pass. inc is nil
// when the incident never came.
func acRunUntilIncident(t *testing.T, env *tempenv.Env, a *App, id int64, key string) (store.Run, *store.Incident) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.Runner.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	end := time.Now().Add(20 * time.Second)
	for {
		row, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			t.Fatalf("GetRun(%d): %v", id, err)
		}
		terminal := row.Status != string(status.Queued) && row.Status != string(status.Running)
		inc, err := env.DB.GetIncident(context.Background(), key)
		if err != nil {
			t.Fatalf("GetIncident(%s): %v", key, err)
		}
		if terminal && inc != nil {
			return row, inc
		}
		if time.Now().After(end) {
			if !terminal {
				t.Fatalf("row %d still %s after 20s", id, row.Status)
			}
			return row, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
}
