package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/cloud"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/rclone"
	"aam/internal/testsupport"
	"aam/internal/testsupport/tempenv"
)

type mapSecrets map[string]string

func (m mapSecrets) Get(name string) (string, error) {
	return m[name], nil
}

const testGCSKey = `{"type":"service_account","client_email":"aam@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nABC\n-----END PRIVATE KEY-----\n"}`

// TestRUN054_055_120_121_M0Pass verifies M0 pass execution: prepare -> sync -> classify -> runs row + run folder.
func TestRUN054_055_120_121_M0Pass(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	env.WriteSource(t, "doc.txt", "hello", time.Now())

	exe := testsupport.BuildFakerclone(t)
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	scriptPath := testsupport.Script{
		Rules: []testsupport.Rule{
			{
				Cmd:   "sync",
				Times: 1,
				Exit:  0,
				Log: []map[string]any{
					{"time": "2026-11-28T18:00:01+05:30", "level": "info", "msg": "Copied (new)", "object": "doc.txt"},
					{"time": "2026-11-28T18:00:02+05:30", "level": "notice", "msg": "Transferred", "stats": map[string]any{"bytes": 5, "transfers": 1, "errors": 0}},
				},
			},
			{
				Cmd:  "sync",
				Exit: 1,
				Log: []map[string]any{
					{"time": "2026-11-28T18:00:01+05:30", "level": "error", "msg": "The process cannot access the file because it is being used by another process.", "object": "locked.xlsx"},
				},
			},
		},
	}.Write(t, t.TempDir())
	t.Setenv("AAM_FAKERCLONE_SCRIPT", scriptPath)
	t.Setenv("AAM_FAKERCLONE_CALLS", callsPath)

	logger, closer, err := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "aam", Now: env.Clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()

	tool := rclone.NewTool(exe, env.Clock.Now, time.Second, logger)
	tgt := cloud.New(cloud.Options{
		Bucket:     "test-bkt",
		Prefix:     "aam-v2-test",
		SourceMode: "whole_drive",
		Secrets:    mapSecrets{"gcs_key_json": testGCSKey},
		Log:        logger,
	})

	cfg := runner.PassConfig{
		SourcePath:   env.SourceDir,
		WholeDrive:   true,
		MaxHours:     6,
		MaxDelete:    500,
		BWLimit:      "",
		RunLogsDir:   env.Paths.RunLogsDir(),
		AppVersion:   buildinfo.Version,
		BootID:       buildinfo.TS(env.Clock.Now()),
		PID:          os.Getpid(),
		Now:          env.Clock.Now,
		NoOutputMins: 45,
	}

	// Pass 1: SUCCESS
	res1, err := runner.RunM0Pass(context.Background(), env.DB, tool, tgt, cfg, logger)
	if err != nil {
		t.Fatalf("RunM0Pass 1 failed: %v", err)
	}
	if res1.Status != string(status.Success) {
		t.Fatalf("pass 1 Status = %q, want SUCCESS", res1.Status)
	}
	row1, err := env.DB.GetRun(context.Background(), res1.RunID)
	if err != nil || row1.Status != "SUCCESS" || row1.RunDir == nil {
		t.Fatalf("GetRun 1 = (%+v, %v)", row1, err)
	}
	if _, err := os.Stat(filepath.Join(*row1.RunDir, "commands.jsonl")); err != nil {
		t.Errorf("commands.jsonl missing in %s: %v", *row1.RunDir, err)
	}

	// Pass 2: LOCKED_FILES (ERRATA E-11)
	res2, err := runner.RunM0Pass(context.Background(), env.DB, tool, tgt, cfg, logger)
	if err != nil {
		t.Fatalf("RunM0Pass 2 failed: %v", err)
	}
	if res2.Status != string(status.LockedFiles) {
		t.Fatalf("pass 2 Status = %q, want LOCKED_FILES", res2.Status)
	}
}
