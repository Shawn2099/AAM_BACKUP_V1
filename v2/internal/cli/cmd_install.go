package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aam/internal/lab"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

func cmdInstall(env Env, args []string) int {
	fs := newVerbFlags(env, "install")
	answersPath := fs.String("answers", "", "path to the setup answers file (JSON)")
	quiet := fs.Bool("quiet", false, "do not ask questions")
	reportPath := fs.String("report", "", "save the install report in this file")
	upgrade := fs.Bool("upgrade", false, "upgrade the installed program")
	newBin := fs.String("new-bin", "", "folder that has the new program files for --upgrade")
	binDir := fs.String("bin-dir", "", "installed program folder. Use it with --upgrade when the new aam.exe from --new-bin does the upgrade")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "AAM Backup did not expect these arguments")
		return ExitUsage
	}

	env, err := upgradeEnv(env, *upgrade, *binDir, *newBin)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return ExitUsage
	}

	var res setup.Result
	if *upgrade {
		res = setup.Upgrade(context.Background(), setup.Deps{
			Paths: env.Paths,
			Now:   env.Now,
		}, upgradeOptions(env, *newBin, *quiet))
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

	installVerb := "install"
	if *upgrade {
		installVerb = "upgrade"
	}
	logSetupResult(env, installVerb, res)
	if res.Report != "" {
		_, _ = fmt.Fprint(env.Stdout, res.Report)
		if *reportPath != "" {
			if err := os.WriteFile(*reportPath, []byte(res.Report), 0o600); err != nil {
				_, _ = fmt.Fprintf(env.Stderr, "WARN: AAM Backup could not save the report: %v\n", err)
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
			_, _ = fmt.Fprintln(env.Stdout, "Done, with warnings. Read the warning above.")
		} else {
			_, _ = fmt.Fprintln(env.Stdout, "Done.")
		}
	}
	return res.Exit
}

// upgradeEnv applies --bin-dir (#58). The setup program runs the NEW aam.exe from its temporary folder for an
// upgrade, so the new code does the upgrade; the program folder is then not the folder of the running exe
// (paths.Resolve), and --bin-dir names it. Paths.Bin, and the paths of the quick doctor that runs after the
// upgrade, are set from it. It is refused without --upgrade, as a relative path, as a folder without the
// installed aam.exe, and as the --new-bin folder itself. Without --bin-dir env is returned unchanged.
func upgradeEnv(env Env, upgrade bool, binDir, newBin string) (Env, error) {
	if binDir == "" {
		return env, nil
	}
	if !upgrade {
		return env, fmt.Errorf("--bin-dir is only for --upgrade")
	}
	if !filepath.IsAbs(binDir) {
		return env, fmt.Errorf("--bin-dir must be an absolute path: %s", binDir)
	}
	if _, err := os.Stat(filepath.Join(binDir, "aam.exe")); err != nil {
		return env, fmt.Errorf("--bin-dir %s does not hold the installed aam.exe: %v", binDir, err)
	}
	if newBin != "" && strings.EqualFold(filepath.Clean(binDir), filepath.Clean(newBin)) {
		return env, fmt.Errorf("--bin-dir must be the installed program folder. It cannot be the --new-bin folder.")
	}
	if lab.Active() != nil {
		if err := labBinDirCheck(binDir, os.Getenv("ProgramFiles")); err != nil {
			return env, fmt.Errorf("LAB BUILD: %w", err)
		}
	}
	env.Paths = paths.New(env.Paths.Root, binDir)
	if d, ok := env.Doctor.(liveDoctorOps); ok {
		d.paths = env.Paths
		env.Doctor = d
	}
	return env, nil
}

// labBinDirCheck refuses, for a lab build, a --bin-dir that is production's: the folders lab.CheckPath refuses,
// and the real program folder <Program Files>\AAM Backup. Without it a lab upgrade could swap the real binaries.
func labBinDirCheck(binDir, programFiles string) error {
	if err := lab.CheckPath("--bin-dir", binDir); err != nil {
		return err
	}
	if programFiles != "" && strings.EqualFold(filepath.Clean(binDir), filepath.Join(programFiles, "AAM Backup")) {
		return fmt.Errorf("--bin-dir %q is the production program folder", binDir)
	}
	return nil
}

// upgradeOptions are the options of `aam install --upgrade`. After the new service has started, the upgrade runs
// the quick doctor and puts its result in the report (spec 20 s6.7 step 8; finding I4): a FAIL row is shown, the
// upgrade is not rolled back and the exit code is not changed.
func upgradeOptions(env Env, newBin string, quiet bool) setup.UpgradeOptions {
	opts := setup.UpgradeOptions{
		NewBinDir: newBin,
		Quiet:     quiet,
		CurrentUser: func() string {
			if env.Win != nil {
				return env.Win.CurrentUser()
			}
			return "cli"
		},
	}
	if env.Doctor != nil {
		opts.DoctorQuick = func(ctx context.Context) (string, error) {
			var lines, failed []string
			for _, c := range env.Doctor.Run(ctx, true) {
				lines = append(lines, fmt.Sprintf("%s  %s  %s", c.Result, c.Name, c.Detail))
				if c.Result == "FAIL" {
					failed = append(failed, c.Name)
				}
			}
			out := strings.Join(lines, "\n")
			if len(failed) > 0 {
				return "", fmt.Errorf("quick check failed (%s):\n%s", strings.Join(failed, ", "), out)
			}
			return out, nil
		}
	}
	return opts
}
