package web

// AAM_UI_SNAP=<dir> writes the full /status page of every dashboard demo state, for Admin and for User, to <dir>.
// It is a tool to compare the Dashboard before and after a change to the shared layout or stylesheet. Without the
// variable the test is skipped.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/core/sched"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

func TestUISnapshotStatus(t *testing.T) {
	dir := os.Getenv("AAM_UI_SNAP")
	if dir == "" {
		t.Skip("AAM_UI_SNAP is not set")
	}
	SetCertNotice("")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, s := range dsStates() {
		for _, who := range []struct{ name, role string }{{"Admin", roleAdmin}, {"Priya", roleViewer}} {
			t.Run(s.name+"_"+who.role, func(t *testing.T) {
				mode, now := s.mode, s.now
				if mode == "" {
					mode = "fy"
				}
				if now.IsZero() {
					now = dsNov
				}
				toml, _ := hstConfig(t, mode, !s.noNAS)
				env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: toml})
				for _, tg := range targetNames(env.Config) {
					attBaseline(t, env, tg, now)
				}
				installed := now.Add(-30 * 24 * time.Hour)
				if s.name == "d15_first_run" {
					installed = now.Add(-time.Hour)
				}
				hstSetTime(t, env, store.KeyInstalledAt, installed)
				s.seed(dsEnv{t: t, env: env, now: now})
				cfg := *env.Config
				cfg.Source.Path = `D:\Accounts`
				if cfg.NAS != nil {
					nas := *cfg.NAS
					nas.Path = `\\NAS\backup`
					if s.nas != "" {
						nas.Schedule = s.nas
					}
					cfg.NAS = &nas
				}
				page, err := statusPageFor(context.Background(), ServerDeps{Store: env.DB, Jobs: sched.Jobs}, &cfg, now,
					slog.New(slog.NewTextHandler(io.Discard, nil)), who.role, "")
				if err != nil {
					t.Fatal(err)
				}
				page.Version = "test"
				page.Who, page.Role = who.name, who.role
				body, err := renderPage("status", page)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, s.name+"_"+who.role+".html"), body, 0o644); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
