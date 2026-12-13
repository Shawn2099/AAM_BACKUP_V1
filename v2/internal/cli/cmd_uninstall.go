package cli

import (
	"context"
	"flag"
	"fmt"

	"aam/internal/setup"
)

func cmdUninstall(env Env, args []string) int {
	fs := newVerbFlags(env, "uninstall")
	keepData := fs.Bool("keep-data", true, "keep the data folder (Root)")
	purge := fs.Bool("purge", false, "remove the data folder (Root)")
	yes := fs.Bool("yes", false, "confirm --purge without a question")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "AAM Backup did not expect these arguments")
		return ExitUsage
	}
	keepExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "keep-data" && *keepData {
			keepExplicit = true
		}
	})
	if keepExplicit && *purge {
		fmt.Fprintln(env.Stderr, "You cannot use --keep-data and --purge together.")
		return ExitUsage
	}
	kd := *keepData
	if *purge {
		kd = false
		if !*yes {
			fmt.Fprintln(env.Stderr, "The command uninstall --purge needs --yes.")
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
	logSetupResult(env, "uninstall", res)
	if res.Report != "" {
		_, _ = fmt.Fprint(env.Stdout, res.Report)
	}
	if res.Exit == ExitOK {
		_, _ = fmt.Fprintln(env.Stdout, "Done.")
	}
	return res.Exit
}
