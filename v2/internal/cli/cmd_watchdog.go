package cli

import (
	"context"
	"flag"
	"io"

	"aam/internal/applog"
	"aam/internal/watchdog"
)

func cmdWatchdog(env Env, args []string) int {
	fs := flag.NewFlagSet("watchdog", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	log, closer, err := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "watchdog", Now: env.Now})
	if err != nil {
		log = applog.Discard()
		closer = io.NopCloser(nil)
	}
	defer func() { _ = closer.Close() }()

	watchdog.Run(context.Background(), watchdog.Deps{
		Paths: env.Paths,
		Now:   env.Now,
		Log:   log,
	})
	return ExitOK
}
