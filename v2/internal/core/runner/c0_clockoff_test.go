package runner_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/core/target"
)

// #39 (CORE-2), wiring through the real runner and its clock watcher: on 1 January a clock 20 minutes off
// internet time (OFF) still makes next year's folder and the next-year pass does not end AAM-SRC-01, unless the
// offset puts internet time on the previous day.
func TestC0OffClockMakesNextYearFolder(t *testing.T) {
	cases := []struct {
		name     string
		at       time.Time
		ahead    time.Duration // clock minus internet time
		wantNext bool
	}{
		{"jan1_10:00_ahead_20m", time.Date(2027, time.January, 1, 10, 0, 0, 0, buildinfo.IST()), 20 * time.Minute, true},
		{"jan1_10:00_behind_20m", time.Date(2027, time.January, 1, 10, 0, 0, 0, buildinfo.IST()), -20 * time.Minute, true},
		{"jan1_00:10_ahead_20m", time.Date(2027, time.January, 1, 0, 10, 0, 0, buildinfo.IST()), 20 * time.Minute, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var g *pipeRig
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Date", g.env.Clock.Now().Add(-tc.ahead).UTC().Format(http.TimeFormat))
			}))
			t.Cleanup(srv.Close)
			g = newPipeRig(t, pipeOpts{years: []string{yfCur}, noSnap: true, clock: &clockcheck.Checker{URL: srv.URL},
				targets: []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}}})
			g.tool.guard.sizeStdout = `{"count":0,"bytes":0}` // the next year is new at the destination too
			g.env.Clock.Set(tc.at)

			rows := g.yfNight("cloud", tc.at)
			next, ok := rows[yfNext]
			if !ok {
				t.Fatalf("no row for %s: %+v", yfNext, rows)
			}
			if !strings.Contains(next.DetailJSON, `"result":"OFF"`) {
				t.Fatalf("clock in detail is not OFF: %s", next.DetailJSON)
			}
			_, err := os.Stat(filepath.Join(g.src, yfNext))
			if made := err == nil; made != tc.wantNext {
				t.Errorf("next year's folder %s made = %v, want %v", yfNext, made, tc.wantNext)
			}
			src01 := next.Status == string(status.Failed) && bdPtr(next.FaultCode) == faults.CodeSRC01
			if tc.wantNext && src01 {
				t.Errorf("next-year pass ended FAILED AAM-SRC-01 on an OFF clock on the same date, want it to run")
			}
			if tc.wantNext && (next.Status != string(status.Success) || bdPtr(next.StatusReason) != "nothing_to_do") {
				t.Errorf("next-year pass status = %s (reason %s, fault %s), want SUCCESS nothing_to_do",
					next.Status, bdPtr(next.StatusReason), bdPtr(next.FaultCode))
			}
		})
	}
}
