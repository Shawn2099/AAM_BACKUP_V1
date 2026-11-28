package app_test

import (
	"path/filepath"
	"testing"

	"aam/internal/app"
	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/testsupport/tempenv"
)

// Review F1: the production runner must be built with the M2 guards enabled.
func TestReview_F1_ProductionRunnerHasGuardsEnabled(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	cfg.Source.Path = env.SourceDir
	cfg.Cloud.Bucket = "b"

	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()

	a, err := app.New(p, &cfg, nil, nil, env.DB, env.Clock.Now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Runner.GuardsEnabled() {
		t.Fatal("app.New built a runner with guards disabled")
	}
	fg, err := app.NewForeground(p, &cfg, nil, nil, env.DB, env.Clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !fg.Runner.GuardsEnabled() {
		t.Fatal("NewForeground built a runner with guards disabled")
	}
}
