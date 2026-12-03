package cli

import (
	"context"
	"flag"
	"fmt"

	"aam/internal/setup"
)

func cmdRollback(env Env, args []string) int {
	fs := flag.NewFlagSet("rollback", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "unexpected positional arguments")
		return ExitUsage
	}

	res := setup.Rollback(context.Background(), setup.Deps{
		Paths: env.Paths,
		Now:   env.Now,
	}, setup.RollbackOptions{
		CurrentUser: func() string {
			if env.Win != nil {
				return env.Win.CurrentUser()
			}
			return "cli"
		},
	})
	if res.Report != "" {
		_, _ = fmt.Fprint(env.Stdout, res.Report)
	}
	if res.Exit == ExitOK {
		_, _ = fmt.Fprintln(env.Stdout, "Done.")
	}
	return res.Exit
}
