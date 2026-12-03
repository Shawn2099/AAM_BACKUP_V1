package cli

import (
	"context"
	"flag"
	"fmt"
	"os"

	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

func cmdInstall(env Env, args []string) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	answersPath := fs.String("answers", "", "path to setup answers JSON")
	quiet := fs.Bool("quiet", false, "non-interactive")
	reportPath := fs.String("report", "", "write installation report to file")
	upgrade := fs.Bool("upgrade", false, "upgrade existing installation in place")
	newBin := fs.String("new-bin", "", "directory containing new binaries for --upgrade")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "unexpected positional arguments")
		return ExitUsage
	}

	var res setup.Result
	if *upgrade {
		res = setup.Upgrade(context.Background(), setup.Deps{
			Paths: env.Paths,
			Now:   env.Now,
		}, setup.UpgradeOptions{
			NewBinDir: *newBin,
			Quiet:     *quiet,
			CurrentUser: func() string {
				if env.Win != nil {
					return env.Win.CurrentUser()
				}
				return "cli"
			},
		})
	} else {
		sec := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
		res = setup.Install(context.Background(), setup.Deps{
			Paths:   env.Paths,
			Secrets: sec,
			Now:     env.Now,
		}, setup.Options{
			AnswersPath: *answersPath,
			Quiet:       *quiet,
		})
	}

	if res.Report != "" {
		_, _ = fmt.Fprint(env.Stdout, res.Report)
		if *reportPath != "" {
			if err := os.WriteFile(*reportPath, []byte(res.Report), 0o600); err != nil {
				_, _ = fmt.Fprintf(env.Stderr, "WARN: write report: %v\n", err)
			}
		}
	}
	if res.Exit == setup.ExitAnswersRequired && !*upgrade {
		if *answersPath != "" {
			_, _ = fmt.Fprintf(env.Stderr, "%v\n", setup.ErrAdminPasswordRequired)
		} else {
			_, _ = fmt.Fprintf(env.Stderr, "%v\nusage: aam install --answers <file> [--quiet] [--report <file>]\n", setup.ErrAnswersRequired)
		}
	}
	if res.Exit == ExitOK {
		if res.Warned {
			// P197: installed, but a check failed; exit stays 0 (no "installed with warnings" code exists).
			_, _ = fmt.Fprintln(env.Stdout, "Done, WITH WARNINGS: see the warning above.")
		} else {
			_, _ = fmt.Fprintln(env.Stdout, "Done.")
		}
	}
	return res.Exit
}
