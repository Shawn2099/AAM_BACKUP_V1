// Package cli implements command-line verb dispatch, elevation checks, and exit code mapping.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/user"
	"time"

	"aam/internal/paths"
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
}

type defaultWinOps struct{}

func (defaultWinOps) IsWindowsService() (bool, error)       { return false, nil }
func (defaultWinOps) IsElevated() bool                      { return true }
func (defaultWinOps) ServiceState(string) (string, error)   { return "stopped", nil }
func (defaultWinOps) EventLog(int, string, string) error    { return nil }
func (defaultWinOps) RunService(context.Context) int        { return 0 }
func (defaultWinOps) CurrentUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return "unknown"
}

// Main is the entry point called by cmd/aam.
func Main(args []string) int {
	p, err := paths.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "paths error: %v\n", err)
		return ExitFail
	}
	env := Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Paths:  p,
		Now:    time.Now,
		Win:    defaultWinOps{},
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

	if verb != "run" && verb != "status" {
		fmt.Fprintf(env.Stderr, "Unknown command %q.\n", verb)
		printUsage(env.Stderr)
		return ExitUsage
	}

	if !env.Win.IsElevated() {
		fmt.Fprintln(env.Stderr, "This command needs administrator rights. Open the command prompt with 'Run as administrator'.")
		return ExitNotElevated
	}

	switch verb {
	case "status":
		return cmdStatus(env, rest)
	case "run":
		return cmdRun(env, rest)
	default:
		return ExitUsage
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: aam <command> [flags]")
	fmt.Fprintln(w, "Commands: run, status, version")
}
