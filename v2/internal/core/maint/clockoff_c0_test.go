package maint

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// #39 (CORE-2), wiring through the real maint.Job and the real clock watcher: an OFF clock (more than 5 minutes,
// at most 1 hour off internet time) takes the year steps when the offset cannot change the IST date.

// mtOffRig is mtNewRig with a clock that is ahead of internet time by ahead (internet time = clock - ahead).
func mtOffRig(t *testing.T, start time.Time, ahead time.Duration) *mtRig {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: start})
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", env.Clock.Now().Add(-ahead).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	r := &mtRig{t: t, env: env, cfg: cfg, src: cfg.Source.Path, ntf: &mtNotifier{}}
	r.job = New(Deps{
		Store:    env.DB,
		Notify:   r.ntf,
		Clock:    &clockcheck.Checker{Client: srv.Client(), URL: srv.URL, URLFallback: srv.URL},
		Source:   mtSource{},
		Config:   func() *config.Config { return &r.cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		DiskFree: func(string) (int64, error) { return 64 << 30, nil },
		Purge:    func(string, time.Duration, time.Time) ([]string, error) { return nil, nil },
	})
	return r
}

func mtHasStep(res Result, name string) bool {
	for _, s := range res.Steps {
		if s.Name == name {
			return true
		}
	}
	return false
}

func TestC0OffClockSameDateTakesYearSteps(t *testing.T) {
	cases := []struct {
		name     string
		at       time.Time
		ahead    time.Duration
		wantNext bool
	}{
		// 1 January 10:00, clock 20 minutes ahead: internet time is 09:40 the same day.
		{"jan1_10:00_ahead_20m", mtAt(2027, 1, 1, 10, 0), 20 * time.Minute, true},
		// 1 January 10:00, clock 20 minutes behind: internet time is 10:20 the same day.
		{"jan1_10:00_behind_20m", mtAt(2027, 1, 1, 10, 0), -20 * time.Minute, true},
		// 1 January 00:10, clock 20 minutes ahead: internet time is still 31 December 23:50.
		{"jan1_00:10_ahead_20m", mtAt(2027, 1, 1, 0, 10), 20 * time.Minute, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mtOffRig(t, tc.at, tc.ahead)
			r.seedInstalled()
			res := r.run(tc.at)
			if res.Clock.Kind != clockcheck.KindOff {
				t.Fatalf("clock kind = %s, want OFF (%+v)", res.Clock.Kind, res.Clock)
			}
			if res.Clock.DateSafe != tc.wantNext {
				t.Errorf("DateSafe = %v, want %v", res.Clock.DateSafe, tc.wantNext)
			}
			if got := mtHasStep(res, stepFYFolders); got != tc.wantNext {
				t.Errorf("fy_folders step ran = %v, want %v (steps %+v)", got, tc.wantNext, res.Steps)
			}
			if got := mtHasStep(res, stepFYDeadline); got != tc.wantNext {
				t.Errorf("fy_deadline step ran = %v, want %v", got, tc.wantNext)
			}
			if got := mtExists(filepath.Join(r.src, "FY27-28")); got != tc.wantNext {
				t.Errorf("next year's folder FY27-28 exists = %v, want %v", got, tc.wantNext)
			}
			// The purge stays on a confirmed clock only.
			if mtHasStep(res, stepRetention) {
				t.Errorf("retention ran on an OFF clock, want it gated on a confirmed clock")
			}
			if v, _, err := r.env.DB.GetSetting(context.Background(), store.KeyClockLast); err != nil || v == "" {
				t.Errorf("clock_last not written: %q %v", v, err)
			}
		})
	}
}

func mtExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
