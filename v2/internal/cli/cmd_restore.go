package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/rclone"
	"aam/internal/restore"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// restoreStopGrace is the rclone stop grace of the restore verb. Spec 23 s6.9 needs the copy killed within about 5 s of
// a console close, so restore uses a grace shorter than the service grace app.StopGrace (20 s).
const restoreStopGrace = 5 * time.Second

// restoreRun is the seam for restore.Run; tests replace it to record the restore.Env and return a chosen code.
var restoreRun = restore.Run

// cmdRestore builds the restore.Env from config.toml, the secrets store, an rclone Tool and the production WinOps, then
// returns the code of restore.Run unchanged (22 s6.1 step 5: restore is not refused here, restore.Run self-elevates).
func cmdRestore(env Env, args []string) int {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	if err := flags.Parse(args); err != nil {
		return ExitUsage
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "unexpected positional arguments")
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		// A standard user cannot read Root (22 s6.1 step 5, 03 s10.1), so a non-elevated read of config.toml can fail with
		// access denied. That is not an invalid config: no Event Log 190. restore.Run takes over with Config nil and
		// self-elevates before it needs the config; the elevated copy loads it again.
		if !env.Win.IsElevated() && errors.Is(err, fs.ErrPermission) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			return restoreRun(ctx, restore.Env{
				In:    env.Stdin,
				Out:   env.Stdout,
				Paths: env.Paths,
				Now:   env.Now,
				Win:   restore.NewWinOps(),
			})
		}
		msg := err.Error()
		var inv *config.Invalid
		if errors.As(err, &inv) {
			for _, p := range inv.Problems {
				fmt.Fprintf(env.Stderr, "%s (line %d): %s\n", p.Key, p.Line, p.Msg)
			}
			if len(inv.Problems) > 0 {
				msg = inv.Problems[0].Msg
			}
		}
		_ = env.Win.EventLog(190, "ERROR", msg)
		fmt.Fprintf(env.Stderr, "config invalid: %s\n", msg)
		return ExitConfig
	}

	log, closer, lerr := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "aam", Console: env.Stderr, Now: env.Now})
	if lerr != nil {
		log = applog.Discard()
	} else {
		defer func() { _ = closer.Close() }()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	return restoreRun(ctx, restore.Env{
		In:      env.Stdin,
		Out:     env.Stdout,
		Paths:   env.Paths,
		Config:  cfg,
		Secrets: secrets.Open(env.Paths.Secrets(), winsys.DPAPI{}),
		Tool:    rclone.NewTool(env.Paths.RcloneExe(), env.Now, restoreStopGrace, log),
		Now:     env.Now,
		Log:     log,
		Win:     restore.NewWinOps(),
	})
}
