// Package cli implements command-line verb dispatch, elevation checks, and exit code mapping.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"strings"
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
func Run(env Env, args []string) (exitCode int) {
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

	// L1: "help", "-h", "--help" and "/?" print the usage; "help <verb>" prints that verb's usage.
	if isHelpWord(verb) || verb == "help" {
		if verb == "help" && len(rest) > 0 {
			if v, ok := verbByName(rest[0]); ok {
				fmt.Fprintln(env.Stdout, v.usage)
				return ExitOK
			}
		}
		printUsage(env.Stdout)
		return ExitOK
	}

	info, known := verbByName(verb)
	if !known {
		fmt.Fprintf(env.Stderr, "AAM Backup does not know the command %q.\n", verb)
		printUsage(env.Stderr)
		return ExitUsage
	}

	// L2: "<verb> -h" (or --help) prints the verb's usage and exits 0 for every verb, before the elevation gate, the
	// log and any flag parsing: asking for help needs no administrator rights and changes nothing.
	if wantsHelp(rest) {
		fmt.Fprintln(env.Stdout, info.usage)
		return ExitOK
	}

	if verb == "version" {
		return cmdVersion(env, rest)
	}

	// check reports a missing administrator right itself (group preinstall), so it is not refused here.
	if verb != "watchdog" && verb != "restore" && verb != "check" && !env.Win.IsElevated() {
		fmt.Fprintln(env.Stderr, "This command needs administrator rights. Open the command prompt with 'Run as administrator'. Then run the command again.")
		return ExitNotElevated
	}

	// 22 s6.1 step 6: every verb except version and watchdog opens the app log once, after the elevation gate.
	// watchdog opens its own "watchdog" log. restore elevates itself first (spec 23 s6.1), so a standard user's run
	// does not open the log here: that open would print a WARN before the elevation prompt. The elevated copy opens it.
	log, closeLog := applog.Discard(), func() {}
	// check opens none: before an install there is no log folder, and a check writes nothing.
	if (verb != "restore" || env.Win.IsElevated()) && verb != "watchdog" && verb != "check" {
		log, closeLog = openVerbLog(env, verbLogConsole(env, verb))
	}
	defer func() { closeLog() }()
	// F13: the service, the watchdog and every verb write to the same daily file; each line says which process
	// wrote it, and a verb leaves a start and an end line.
	log = log.With("pid", os.Getpid(), "proc", "cli:"+verb)
	log.Info("cli verb start", applog.KeyFileOnly, true, "event", "cli_verb", "verb", verb, "flags", flagNames(rest))
	defer func() { log.Info("cli verb end", applog.KeyFileOnly, true, "event", "cli_verb", "verb", verb, "exit", exitCode) }()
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
	case "users":
		return cmdUsers(env, rest)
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
	case "check":
		return cmdCheck(env, rest)
	default:
		return ExitUsage
	}
}

// fileOnlyLogVerbs write their app log to the log file only (L3, CLI flow findings 2026-12-04): their own output is
// plain text for office staff, and JSON log lines mixed into it read as faults. The other verbs keep the copy on
// Stderr (22 s6.1 step 6), so a foreground `aam run` still shows its progress.
var fileOnlyLogVerbs = map[string]bool{
	"doctor":         true,
	"mail-test":      true,
	"restore":        true,
	"support-bundle": true,
	"status":         true,
	"users":          true,
}

// verbLogConsole is the console copy of the verb's app log: Stderr, or nil for the verbs of fileOnlyLogVerbs.
func verbLogConsole(env Env, verb string) io.Writer {
	if fileOnlyLogVerbs[verb] {
		return nil
	}
	return env.Stderr
}

// openVerbLog opens Root\logs\aam-YYYY-MM-DD.jsonl with its console copy going to console (22 s6.1 step 6; nil writes
// the file only). A failure is reported at WARN on Stderr and the verb continues with a discarding logger. With no Root
// (a zero Paths, as in tests that call Run without paths) no log is opened, so nothing is written under the working
// directory.
func openVerbLog(env Env, console io.Writer) (*slog.Logger, func()) {
	if env.Paths.Root == "" {
		return applog.Discard(), func() {}
	}
	log, closer, err := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "aam", Console: console, Now: env.Now})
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

// verbInfo is one row of the verb table: the name typed after aam, a one-line summary for the command list and the
// usage text printed for "<verb> --help". The table is the single list of verbs (M1): dispatch, help and the command
// list all read it, so a verb cannot work without being listed.
type verbInfo struct {
	name    string
	summary string
	usage   string
}

var verbTable = []verbInfo{
	{"status", "show each destination (NAS and cloud): last run, next run, open problems", "Usage: aam status"},
	{"run", "start a job now, or put it in the queue (backup, weekly_audit, maintenance, reports)", runUsage},
	{"doctor", "check the installation and show what needs attention", doctorUsage},
	{"restore", "copy a whole financial-year folder back from the NAS or the cloud", restoreUsage},
	{"check", "test the email, the NAS, the cloud and the main server before or after install (it writes nothing)", checkUsage},
	{"mail-test", "send a test email to the alert list and the report list", mailTestUsage},
	{"support-bundle", "make a zip file of logs and settings for support (it has no passwords)", supportBundleUsage},
	{"watchdog", "check AAM Backup one time (the scheduled task does this every 10 minutes)", "Usage: aam watchdog"},
	{"set-secret", "save the email password, the NAS password or the cloud key", setSecretUsage},
	{"set-password", "set the Admin password of the dashboard", setPasswordHelp},
	{"users", "show the Admin and the Users (name, role, last login)", usersUsage},
	{"install", "install, run setup again, or upgrade AAM Backup", installUsage},
	{"uninstall", "remove AAM Backup from the main server (the data stays, unless you use --purge)", "Usage: aam uninstall [--keep-data | --purge [--yes]]"},
	{"rollback", "support only: install the previous version again after an upgrade", "Usage: aam rollback"},
	{"decide", "support only: save a decision from the command line", decideUsage},
	{"version", "show the AAM Backup version", "Usage: aam version"},
}

const (
	restoreUsage = "Usage: aam restore\n" +
		"  This command asks questions. It has no flags. It needs administrator rights and asks for them."
	mailTestUsage = "Usage: aam mail-test [--samples]\n" +
		"  --samples  also send one sample email of each kind to the alert list"
	setSecretUsage = "Usage: aam set-secret <smtp_password|gcs_key_json|nas_password> [--file path]\n" +
		"       aam set-secret --rotate-session-key"
	installUsage = "Usage: aam install [--answers <file>] [--quiet] [--report <file>]\n" +
		"       aam install --upgrade --new-bin <dir> [--bin-dir <dir>] [--quiet] [--report <file>]"
)

// verbByName returns the row of the verb table for name.
func verbByName(name string) (verbInfo, bool) {
	for _, v := range verbTable {
		if v.name == name {
			return v, true
		}
	}
	return verbInfo{}, false
}

// isHelpWord reports whether a is one of the ways to ask for help.
func isHelpWord(a string) bool {
	switch a {
	case "-h", "-help", "--help", "/?":
		return true
	}
	return false
}

// wantsHelp reports whether the arguments of a verb ask for its help. Arguments after "--" are positional.
func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if isHelpWord(a) {
			return true
		}
	}
	return false
}

// newVerbFlags is the flag set of a verb whose parse errors go to Stderr. After the error it prints the verb's usage
// and, when the verb has flags, their defaults; never the bare "Usage of <verb>:" of the flag package (L2).
func newVerbFlags(env Env, name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.Usage = func() {
		if v, ok := verbByName(name); ok {
			fmt.Fprintln(fs.Output(), v.usage)
		}
		n := 0
		fs.VisitAll(func(*flag.Flag) { n++ })
		if n > 0 {
			fs.PrintDefaults()
		}
	}
	return fs
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: aam <command> [flags]")
	fmt.Fprintln(w, "Commands:")
	for _, v := range verbTable {
		fmt.Fprintf(w, "  %-15s %s\n", v.name, v.summary)
	}
	fmt.Fprintln(w, "To see help for one command, type aam <command> --help.")
}

// flagNames lists the flag names in args (never their values: a value can be a path or a secret file).
func flagNames(args []string) []string {
	var out []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
			continue
		}
		name := strings.TrimLeft(a, "-")
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		out = append(out, name)
	}
	return out
}
