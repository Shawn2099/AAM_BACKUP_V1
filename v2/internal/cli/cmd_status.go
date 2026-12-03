package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"aam/internal/config"
	"aam/internal/store"
)

func cmdStatus(env Env, args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "unexpected arguments: %v\n", fs.Args())
		return ExitUsage
	}

	if _, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv()); err != nil {
		fmt.Fprintf(env.Stderr, "config error: %v\n", err)
		return ExitConfig
	}

	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeTool,
		Root: env.Paths.Root,
		Now:  env.Now,
	})
	if err != nil {
		if errors.Is(err, store.ErrReaderVersion) {
			fmt.Fprintln(env.Stderr, "The database needs a newer version of AAM Backup. Run the installer of the newer version.")
			return ExitDBNewer
		}
		fmt.Fprintf(env.Stderr, "store error: %v\n", err)
		return ExitFail
	}
	defer db.Close()

	uv, _ := db.UserVersion(context.Background())
	fmt.Fprintf(env.Stdout, "DB schema version: %d\n", uv)
	return ExitOK
}
