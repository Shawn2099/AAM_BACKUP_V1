package cli

import (
	"context"
	"flag"
	"fmt"

	"aam/internal/setup"
)

func cmdUninstall(env Env, args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	keepData := fs.Bool("keep-data", true, "keep Root data directory")
	purge := fs.Bool("purge", false, "remove Root data directory and service account")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "unexpected positional arguments")
		return ExitUsage
	}
	kd := *keepData
	if *purge {
		kd = false
	}
	res := setup.Uninstall(context.Background(), setup.Deps{
		Paths: env.Paths,
		Now:   env.Now,
	}, kd, *purge)
	if res.Report != "" {
		_, _ = fmt.Fprint(env.Stdout, res.Report)
	}
	if res.Exit == ExitOK {
		_, _ = fmt.Fprintln(env.Stdout, "Done.")
	}
	return res.Exit
}
