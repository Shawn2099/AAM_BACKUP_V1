package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"aam/internal/app"
	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/mail"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

// checkUsage is the usage text of `aam check` (2.1 plan 4.1).
const checkUsage = "Usage: aam check [--answers <file>] [--only <group>[,<group>...]] [--upgrade] [--i-know-it-shuts-down]\n" +
	"  Groups: preinstall, mail, nas, wol-send, nas-reach, nas-shutdown, gcs (default: preinstall, mail, nas, gcs).\n" +
	"  --answers <file>         the wizard's answers file; without it the installed config and stored secrets are used.\n" +
	"                           The file is read, never changed or deleted.\n" +
	"  --upgrade                the upgrade form of preinstall: the dashboard port is not tested.\n" +
	"  --i-know-it-shuts-down   lets the group nas-shutdown really switch the NAS off; without it that group says NOT_TESTED.\n" +
	"  Output: one line per check, four fields separated by a tab: id, PASS|WARN|FAIL|NOT_TESTED, message, fix.\n" +
	"  Exit code: 0 whenever the checks ran, whatever they found; 1 when they could not run (nothing is printed on\n" +
	"  stdout); 2 for a wrong command line. Needs no administrator rights and writes nothing to disk."

// checkDepsFor builds the side effects of `aam check`. Tests replace it with fakes.
var checkDepsFor = liveCheckDeps

// liveCheckDeps is the production CheckDeps: the real Windows, network and mail seams, the clock checked through
// the configured proxy (M1) and the cloud test run through it too.
func liveCheckDeps(env Env, proxy string) setup.CheckDeps {
	d := setup.CheckDeps{
		Clock: func(ctx context.Context) clockcheck.Result {
			return app.ClockChecker(env.Now, proxy).Check(ctx, env.Now(), time.Time{}, clockcheck.ForBackup)
		},
		SendMail: func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
			s.RootCAs = mailRootCAs
			return mail.SendWith(ctx, s, pw, m, mail.Options{Attempts: 1, Timeout: 15 * time.Second})
		},
		WindowsUser: env.Win.CurrentUser(),
	}
	d.Probe.Now = env.Now
	d.Probe.RcloneExe = env.Paths.RcloneExe()
	d.Probe.Proxy = proxy
	d.Probe.Log = applog.Discard()
	return d
}

// cmdCheck implements `aam check` (2.1 plan 4.1): the checks of the install wizard and the dashboard. It needs no
// administrator rights (the group preinstall reports a missing right as a FAIL line) and opens no log, so before an
// install it leaves nothing behind.
func cmdCheck(env Env, args []string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	answers := fs.String("answers", "", "the wizard answers file")
	only := fs.String("only", "", "the groups to run, separated by commas")
	upgrade := fs.Bool("upgrade", false, "use the upgrade form of preinstall")
	shut := fs.Bool("i-know-it-shuts-down", false, "let nas-shutdown shut down the NAS")
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(env.Stdout, checkUsage)
			return ExitOK
		}
		fmt.Fprintf(env.Stderr, "%v\n%s\n", err, checkUsage)
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "AAM Backup did not expect the argument %q\n%s\n", fs.Arg(0), checkUsage)
		return ExitUsage
	}
	groups := setup.DefaultCheckGroups
	if *only != "" {
		groups = nil
		for _, g := range strings.Split(*only, ",") {
			g = strings.TrimSpace(g)
			if !knownCheckGroup(g) {
				fmt.Fprintf(env.Stderr, "AAM Backup does not know the check group %q\n%s\n", g, checkUsage)
				return ExitUsage
			}
			groups = append(groups, g)
		}
	}

	stored := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{}).Get
	var in setup.CheckInput
	if *answers != "" {
		raw, err := os.ReadFile(*answers)
		if err != nil {
			fmt.Fprintf(env.Stderr, "check: AAM Backup cannot read the answers file: %v\n", err)
			return ExitFail
		}
		if in, err = setup.CheckInputFromAnswers(raw, env.Paths.Config(), stored); err != nil {
			fmt.Fprintf(env.Stderr, "check: %v\n", err)
			return ExitFail
		}
	} else {
		cfg, err := config.Load(env.Paths.Config())
		if err != nil {
			fmt.Fprintf(env.Stderr, "check: there is no answers file, and AAM Backup cannot read the installed settings: %v\n", err)
			return ExitFail
		}
		in = setup.CheckInputFromConfig(*cfg, stored)
	}
	in.Upgrade = in.Upgrade || *upgrade
	in.AllowShutdown = *shut

	for _, r := range setup.RunChecks(context.Background(), checkDepsFor(env, in.Cfg.Network.Proxy), groups, in) {
		fmt.Fprintln(env.Stdout, setup.FormatCheckLine(r))
	}
	return ExitOK
}

func knownCheckGroup(g string) bool {
	for _, k := range setup.CheckGroups {
		if k == g {
			return true
		}
	}
	return false
}
