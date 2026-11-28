package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/rclone"
	"aam/internal/store"
)

type envFileSecrets struct{}

func (envFileSecrets) Get(name string) (string, error) {
	if name == "gcs_key_json" {
		if p := os.Getenv("AAM_GCS_KEY_FILE"); p != "" {
			b, err := os.ReadFile(p)
			if err != nil {
				return "", err
			}
			return string(b), nil
		}
	}
	return "", errors.New("secret not configured (set AAM_GCS_KEY_FILE in M0)")
}

func cmdRun(env Env, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, "Usage: aam run <job> --target <cloud|nas>")
		return ExitUsage
	}
	job := args[0]
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	targetName := fs.String("target", "", "backup target (cloud or nas)")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 || job != "backup" || *targetName != "cloud" {
		fmt.Fprintln(env.Stderr, "M0 supports: aam run backup --target cloud")
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		fmt.Fprintf(env.Stderr, "config error: %v\n", err)
		_ = env.Win.EventLog(190, "Error", err.Error())
		return ExitConfig
	}

	if err := env.Paths.EnsureDirs(); err != nil {
		fmt.Fprintf(env.Stderr, "paths error: %v\n", err)
		return ExitFail
	}

	logger, logCloser, err := applog.Open(env.Paths.LogsDir(), applog.Options{
		Prefix:  "aam",
		Console: env.Stderr,
		Now:     env.Now,
	})
	if err != nil {
		logger = applog.Discard()
	} else {
		defer logCloser.Close()
	}

	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeService,
		Root: env.Paths.Root,
		Now:  env.Now,
	})
	if err != nil {
		if errors.Is(err, store.ErrNoDatabase) {
			db, _, err = store.Open(context.Background(), store.OpenOptions{
				Mode: store.ModeCreate,
				Root: env.Paths.Root,
				Now:  env.Now,
			})
		}
	}
	if err != nil {
		if errors.Is(err, store.ErrReaderVersion) {
			_ = env.Win.EventLog(191, "Error", err.Error())
			return ExitDBNewer
		}
		fmt.Fprintf(env.Stderr, "store error: %v\n", err)
		return ExitFail
	}
	defer db.Close()

	tool := rclone.NewTool(env.Paths.RcloneExe(), env.Now, 0, logger)
	tgt := cloud.New(cloud.Options{
		Bucket:     cfg.Cloud.Bucket,
		Prefix:     cfg.Cloud.Prefix,
		SourceMode: cfg.Source.Mode,
		Secrets:    envFileSecrets{},
		Log:        logger,
	})

	res, err := runner.RunM0Pass(context.Background(), db, tool, tgt, runner.PassConfig{
		SourcePath:   cfg.Source.Path,
		WholeDrive:   cfg.Source.Mode == "whole_drive",
		MaxHours:     cfg.Cloud.MaxHours,
		MaxDelete:    cfg.Guards.MaxDeleteFiles,
		BWLimit:      cfg.Cloud.BWLimit,
		RunLogsDir:   env.Paths.RunLogsDir(),
		AppVersion:   buildinfo.Version,
		BootID:       buildinfo.TS(env.Now()),
		PID:          os.Getpid(),
		Now:          env.Now,
		NoOutputMins: cfg.Rclone.NoOutputMinutes,
	}, logger)
	if err != nil {
		fmt.Fprintf(env.Stderr, "run error: %v\n", err)
		return ExitFail
	}

	fmt.Fprintf(env.Stdout, "Run %d finished: %s (%s)\n", res.RunID, res.Status, status.Label(status.Status(res.Status), res.Reason, 0))
	if !status.IsGood("backup", status.Status(res.Status)) {
		return ExitFail
	}
	return ExitOK
}
