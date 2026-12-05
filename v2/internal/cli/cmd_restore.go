package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/rclone"
	"aam/internal/restore"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// restoreStopGrace is the rclone stop grace of the restore verb. Spec 23 s6.9 needs the copy killed within about 5 s of
// a console close, so restore uses a grace shorter than the service grace app.StopGrace (20 s).
const restoreStopGrace = 5 * time.Second

// restoreRun is the seam for restore.Run; tests replace it to record the restore.Env and return a chosen code.
var restoreRun = restore.Run

// printConfigProblems prints every error-level problem of a *config.Invalid to w as "<key> (line N): <msg>" (the
// format of 22 s6.1 step 7) and returns the message of the first one for the Event Log. Any other error is returned
// as its own text. Warnings from LoadAndValidate are not errors and are not printed here.
func printConfigProblems(w io.Writer, err error) string {
	msg := err.Error()
	var inv *config.Invalid
	if errors.As(err, &inv) {
		for _, p := range inv.Problems {
			fmt.Fprintf(w, "%s (line %d): %s\n", p.Key, p.Line, p.Msg)
		}
		if len(inv.Problems) > 0 {
			msg = inv.Problems[0].Msg
		}
	}
	return msg
}

// consoleOwnedByThisProcess is the seam for winsys.ConsoleOwnedByThisProcess (tests replace it).
var consoleOwnedByThisProcess = winsys.ConsoleOwnedByThisProcess

// cmdRestore runs restoreVerb and then holds the window open when this process owns it (see waitBeforeClose), so
// every exit path of restore leaves its message on screen.
func cmdRestore(env Env, args []string) int {
	code := restoreVerb(env, args)
	waitBeforeClose(env)
	return code
}

// waitBeforeClose prints "Press Enter to close." and waits for a line when this process owns its console. The
// self-elevated copy runs in a console of its own that closes when the process exits, so without the wait its
// "Done" or error text is never seen. A console shared with a shell (an already-elevated prompt) is left alone. The
// read stops at a newline or at EOF, so a closed stdin does not hang.
func waitBeforeClose(env Env) {
	if !consoleOwnedByThisProcess() {
		return
	}
	fmt.Fprintln(env.Stdout, "Press Enter to close.")
	if env.Stdin != nil {
		_, _ = bufio.NewReader(env.Stdin).ReadString('\n')
	}
}

// restoreVerb builds the restore.Env from config.toml, the secrets store, an rclone Tool and the production WinOps, then
// returns the code of restore.Run unchanged (22 s6.1 step 5: restore is not refused here, restore.Run self-elevates).
func restoreVerb(env Env, args []string) int {
	flags := newVerbFlags(env, "restore")
	if err := parseFlags(flags, args); err != nil {
		return ExitUsage
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "AAM Backup did not expect these arguments")
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		// A standard user cannot read Root (22 s6.1 step 5, 03 s10.1), so a non-elevated read of config.toml can fail with
		// access denied. That is not an invalid config: no Event Log 190. restore.Run takes over with Config nil and
		// self-elevates before it needs the config; the elevated copy loads it again.
		if !env.Win.IsElevated() && errors.Is(err, fs.ErrPermission) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			log := env.Log
			if log == nil {
				log = applog.Discard()
			}
			return restoreRun(ctx, restore.Env{
				In:    env.Stdin,
				Out:   env.Stdout,
				Paths: env.Paths,
				Now:   env.Now,
				Log:   log,
				Win:   restore.NewWinOps(),
			})
		}
		msg := printConfigProblems(env.Stderr, err)
		_ = env.Win.EventLog(190, "ERROR", msg)
		fmt.Fprintf(env.Stderr, "AAM Backup cannot use the settings: %s\n", msg)
		return ExitConfig
	}

	log := env.Log
	if log == nil {
		log = applog.Discard()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	return restoreRun(ctx, restore.Env{
		In:      env.Stdin,
		Out:     env.Stdout,
		Paths:   env.Paths,
		Config:  cfg,
		Secrets: secrets.Open(env.Paths.Secrets(), winsys.DPAPI{}),
		Tool:    rclone.NewTool(env.Paths.RcloneExe(), env.Now, restoreStopGrace, log).WithProxy(cfg.Network.Proxy),
		Now:     env.Now,
		Log:     log,
		Win:     restore.NewWinOps(),
	})
}
