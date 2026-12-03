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
	yes := fs.Bool("yes", false, "confirm --purge without interactive prompt")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "unexpected positional arguments")
		return ExitUsage
	}
	keepExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "keep-data" && *keepData {
			keepExplicit = true
		}
	})
	if keepExplicit && *purge {
		fmt.Fprintln(env.Stderr, "cannot combine --keep-data with --purge")
		return ExitUsage
	}
	kd := *keepData
	if *purge {
		kd = false
		if !*yes {
			fmt.Fprintln(env.Stderr, "uninstall --purge requires --yes")
			return ExitUsage
		}
	}
	res := setup.UninstallWithOptions(context.Background(), setup.Deps{
		Paths: env.Paths,
		Now:   env.Now,
	}, setup.UninstallOptions{
		KeepData: kd,
		Purge:    *purge,
	})
	if res.Report != "" {
		_, _ = fmt.Fprint(env.Stdout, res.Report)
	}
	if res.Exit == ExitOK {
		_, _ = fmt.Fprintln(env.Stdout, "Done.")
	}
	return res.Exit
}
