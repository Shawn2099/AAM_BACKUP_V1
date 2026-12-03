// Package cli implements command-line verb dispatch, elevation checks, and exit code mapping.
package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"time"

	"aam/internal/app"
	"aam/internal/applog"
	"aam/internal/lab"
	"aam/internal/paths"
	"aam/internal/winsys"
)

const (
	ExitOK          = 0
	ExitFail        = 1
	ExitUsage       = 2
	ExitNotElevated = 3
	ExitLockHeld    = 4
	ExitConfig      = 5
	ExitDBNewer     = 6
	ExitBusy        = 10
)

// WinOps abstracts Windows elevation/service/eventlog checks for testing.
type WinOps interface {
	IsWindowsService() (bool, error)
	IsElevated() bool
	CurrentUser() string
	ServiceState(name string) (string, error)
	EventLog(id int, typ, msg string) error
	RunService(ctx context.Context) int
}

// Env holds injected CLI dependencies.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Paths  paths.Paths
	Now    func() time.Time
	Win    WinOps
	// Decide is the decision seam for `decide` (17 PrepareDecision, 07 ApplyDecision); see cmd_decide.go.
	Decide DecisionOps
	// Doctor is the check seam for `doctor` (19 doctor.Run); see cmd_doctor.go.
	Doctor DoctorOps
	// Run is the runner seam for `run` (22 s6.2); see cmd_run.go.
	Run RunOps
	// Log is the app log of the verb. Run opens it once (22 s6.1 step 6) and passes it down; a verb called directly
	// without Run may see nil and must fall back to applog.Discard().
	Log *slog.Logger
}

type defaultWinOps struct{}

func (defaultWinOps) IsWindowsService() (bool, error) { return winsys.IsWindowsService() }
func (defaultWinOps) IsElevated() bool                { return winsys.IsElevated() }
func (defaultWinOps) ServiceState(name string) (string, error) {
	info, err := winsys.QueryService(name)
	if err != nil {
		return "stopped", err
	}
	switch info.State {
	case winsys.StateRunning:
		return "running", nil
	case winsys.StateStartPending:
		return "start_pending", nil
	case winsys.StateStopPending:
		return "stop_pending", nil
	case winsys.StateNotInstalled:
		return "not_installed", nil
	default:
		return "stopped", nil
	}
}
func (defaultWinOps) EventLog(id int, typ, msg string) error {
	return winsys.EventLog(id, typ, msg)
}
func (defaultWinOps) RunService(context.Context) int { return app.RunService() }
func (defaultWinOps) CurrentUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return "unknown"
}

// Main is the entry point called by cmd/aam.
func Main(args []string) int {
	// A lab build (tag testseams) takes "--lab-file <path>" first (the watchdog task has no environment);
	// a release build leaves args alone. app.ResolvePaths loads a named lab file and applies its names; a
	// named but bad lab file refuses here, with no fallback to production settings.
	args = lab.StripArgs(args)
	p, err := app.ResolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "paths error: %v\n", err)
		return ExitFail
	}
	if s := lab.Active(); s != nil {
		mailRootCAs = s.MailRoots()
	}
	now := lab.NowFunc()
	env := Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Paths:  p,
		Now:    now,
		Win:    defaultWinOps{},
		Decide: liveDecisionOps{paths: p, now: now},
		Run:    newLiveRunOps(p, now),
		Doctor: newLiveDoctorOps(p, now),
	}
	if len(args) > 0 {
		args = args[1:]
	}
	return Run(env, args)
}

// Run dispatches a CLI invocation (args without argv[0]) and returns an exit code.
func Run(env Env, args []string) int {
	if env.Win == nil {
		env.Win = defaultWinOps{}
	}
	if env.Now == nil {
		env.Now = time.Now
	}
	if isSvc, err := env.Win.IsWindowsService(); err == nil && isSvc {
		return env.Win.RunService(context.Background())
	}

	if len(args) == 0 {
		printUsage(env.Stderr)
		return ExitUsage
	}
	verb := args[0]
	rest := args[1:]

	if verb == "-h" || verb == "--help" {
		printUsage(env.Stdout)
		return ExitOK
	}

	if verb == "version" {
		return cmdVersion(env, rest)
	}

	switch verb {
	case "run", "status", "install", "uninstall", "rollback", "watchdog", "set-secret", "set-password", "mail-test", "decide", "doctor", "restore", "support-bundle":
	default:
		fmt.Fprintf(env.Stderr, "Unknown command %q.\n", verb)
		printUsage(env.Stderr)
		return ExitUsage
	}

	if verb != "watchdog" && verb != "restore" && !env.Win.IsElevated() {
		fmt.Fprintln(env.Stderr, "This command needs administrator rights. Open the command prompt with 'Run as administrator'.")
		return ExitNotElevated
	}

	// 22 s6.1 step 6: every verb except version and watchdog opens the app log once, after the elevation gate.
	// watchdog opens its own "watchdog" log. restore elevates itself first (spec 23 s6.1), so a standard user's run
	// does not open the log here: that open would print a WARN before the elevation prompt. The elevated copy opens it.
	log, closeLog := applog.Discard(), func() {}
	if (verb != "restore" || env.Win.IsElevated()) && verb != "watchdog" {
		log, closeLog = openVerbLog(env)
	}
	defer func() { closeLog() }()
	env.Log = log
	if r, ok := env.Run.(liveRunOps); ok && r.log == nil {
		r.log = log
		env.Run = r
	}
	if d, ok := env.Doctor.(liveDoctorOps); ok && d.log == nil {
		d.log = log
		env.Doctor = d
	}

	switch verb {
	case "status":
		return cmdStatus(env, rest)
	case "run":
		return cmdRun(env, rest)
	case "install":
		return cmdInstall(env, rest)
	case "uninstall":
		return cmdUninstall(env, rest)
	case "rollback":
		return cmdRollback(env, rest)
	case "watchdog":
		return cmdWatchdog(env, rest)
	case "set-secret":
		return cmdSetSecret(env, rest)
	case "set-password":
		return cmdSetPassword(env, rest)
	case "mail-test":
		return cmdMailTest(env, rest)
	case "decide":
		return cmdDecide(env, rest)
	case "doctor":
		return cmdDoctor(env, rest)
	case "restore":
		return cmdRestore(env, rest)
	case "support-bundle":
		return cmdSupportBundle(env, rest)
	default:
		return ExitUsage
	}
}

// openVerbLog opens Root\logs\aam-YYYY-MM-DD.jsonl with Console set to Stderr (22 s6.1 step 6). A failure is reported at
// WARN on Stderr and the verb continues with a discarding logger. With no Root (a zero Paths, as in tests that call Run
// without paths) no log is opened, so nothing is written under the working directory.
func openVerbLog(env Env) (*slog.Logger, func()) {
	if env.Paths.Root == "" {
		return applog.Discard(), func() {}
	}
	log, closer, err := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "aam", Console: env.Stderr, Now: env.Now})
	if err != nil {
		fmt.Fprintf(env.Stderr, "WARN applog: %v\n", err)
		return applog.Discard(), func() {}
	}
	labBanner(log)
	return log, func() { _ = closer.Close() }
}

// labBanner writes "LAB BUILD lane <lane>" at the start of a log in a lab (HARNESS.md: every log start).
func labBanner(log *slog.Logger) {
	if s := lab.Active(); s != nil && log != nil {
		log.Warn(s.Banner(), "lab_file", s.File, "service", s.ServiceName)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: aam <command> [flags]")
	fmt.Fprintln(w, "Commands: run, status, install, uninstall, watchdog, set-secret, set-password, mail-test, restore, support-bundle, version")
}
