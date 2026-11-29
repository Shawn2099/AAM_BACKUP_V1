package cli

// `aam set-password admin|viewer [--clear]` (22 s6.6). It sets the admin or the viewer dashboard password, or
// clears the viewer password. It is the same rule set as the dashboard handler (web/h_password.go): the two
// entries must match, the password must pass password.CheckNew, and it must differ from the other role's
// password. Every change changes the session fingerprint (03 s10.9), so the running service needs no restart.
// No password and no hash is printed or logged. The store is opened in ModeTool, so the verb never creates
// aam.db and never reads config.toml.

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"aam/internal/applog"
	"aam/internal/password"
	"aam/internal/store"
	"aam/internal/winsys"
)

const (
	setPasswordUsage = "usage: aam set-password admin|viewer [--clear]"
	setPasswordHelp  = "Usage: aam set-password admin|viewer [--clear]\n" +
		"  Sets the admin or the viewer dashboard password. The password is typed at the prompt, twice.\n" +
		"  --clear  removes the viewer password. Only the viewer password can be cleared.\n" +
		"  Needs administrator rights. Sessions end when a password changes."
)

// setPasswordArgs is the parsed command line of set-password.
type setPasswordArgs struct {
	role    string
	clear   bool
	help    bool
	problem string // empty when the arguments are valid
}

// parseSetPasswordArgs reads the role and the flags in any order. The Go flag package stops at the first
// positional argument, so `viewer --clear` is parsed here by hand. A password given in argv is a positional
// argument too: it is refused without being echoed.
func parseSetPasswordArgs(args []string) setPasswordArgs {
	var out setPasswordArgs
	var positional []string
	for _, a := range args {
		switch a {
		case "-h", "-help", "--help":
			out.help = true
		case "--clear", "-clear":
			out.clear = true
		default:
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				if out.problem == "" {
					out.problem = "unknown flag (the only flag is --clear)"
				}
				continue
			}
			positional = append(positional, a)
		}
	}
	if out.help {
		return out
	}
	switch {
	case len(positional) == 0:
		out.problem = "the role is required: admin or viewer"
	case len(positional) > 1:
		out.problem = "give only the role; the password is typed at the prompt, not on the command line"
	case positional[0] != "admin" && positional[0] != "viewer":
		out.problem = "the role must be admin or viewer"
	default:
		out.role = positional[0]
	}
	if out.problem == "" && out.clear && out.role == "admin" {
		out.problem = "the admin password cannot be cleared; only the viewer password can be"
	}
	return out
}

// setPasswordKeys maps the role to its settings key and the key of the other role.
func setPasswordKeys(role string) (key, other string) {
	if role == "admin" {
		return store.KeyAdminHash, store.KeyViewerHash
	}
	return store.KeyViewerHash, store.KeyAdminHash
}

func cmdSetPassword(env Env, args []string) int {
	pa := parseSetPasswordArgs(args)
	if pa.help {
		fmt.Fprintln(env.Stdout, setPasswordHelp)
		return ExitOK
	}
	if pa.problem != "" {
		fmt.Fprintf(env.Stderr, "%s\n%s\n", setPasswordUsage, pa.problem)
		return ExitUsage
	}

	ctx := context.Background()
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: env.Paths.Root, Now: env.Now})
	if err != nil {
		if errors.Is(err, store.ErrReaderVersion) {
			return dbNewer(env, err)
		}
		fmt.Fprintf(env.Stderr, "store error: %v\n", err)
		return ExitFail
	}
	defer func() { _ = db.Close() }()

	log := applog.Discard()
	if l, closer, lerr := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "aam", Now: env.Now}); lerr == nil {
		log = l
		defer func() { _ = closer.Close() }()
	}
	actor := "cli:" + env.Win.CurrentUser()
	key, other := setPasswordKeys(pa.role)

	// Step 2: clearing the viewer password stores an empty hash. No prompt is read.
	if pa.clear {
		if err := db.SetSetting(ctx, key, ""); err != nil {
			log.Error("password_save_failed", applog.KeyEvent, "password_save_failed", "which", pa.role, "actor", actor, "err", err.Error())
			fmt.Fprintf(env.Stderr, "set-password failed: %v\n", err)
			return ExitFail
		}
		log.Info("password set", applog.KeyEvent, applog.EvPasswordSet, "which", pa.role, "actor", actor)
		fmt.Fprintln(env.Stdout, "Viewer password removed.")
		return ExitOK
	}

	// Step 3: the two entries must match, pass CheckNew and differ from the other role's password.
	newPW, err := readNewPassword(env)
	if err != nil {
		fmt.Fprintf(env.Stderr, "set-password: %v\n", err)
		return ExitFail
	}
	if err := password.CheckNew(newPW); err != nil {
		fmt.Fprintf(env.Stderr, "set-password: the password is not accepted: %v\n", err)
		return ExitFail
	}
	otherHash, _, err := db.GetSetting(ctx, other)
	if err != nil {
		log.Error("password_save_failed", applog.KeyEvent, "password_save_failed", "which", pa.role, "actor", actor, "err", err.Error())
		fmt.Fprintf(env.Stderr, "set-password failed: %v\n", err)
		return ExitFail
	}
	if otherHash != "" {
		same, err := password.Verify(otherHash, newPW)
		if err != nil {
			log.Error("password_save_failed", applog.KeyEvent, "password_save_failed", "which", pa.role, "actor", actor, "err", err.Error())
			fmt.Fprintf(env.Stderr, "set-password failed: %v\n", err)
			return ExitFail
		}
		if same {
			fmt.Fprintln(env.Stderr, "set-password: the admin and viewer passwords must be different")
			return ExitFail
		}
	}
	h, err := password.Hash(newPW, rand.Reader)
	if err != nil {
		log.Error("password_save_failed", applog.KeyEvent, "password_save_failed", "which", pa.role, "actor", actor, "err", err.Error())
		fmt.Fprintf(env.Stderr, "set-password failed: %v\n", err)
		return ExitFail
	}
	if err := db.SetSetting(ctx, key, h); err != nil {
		log.Error("password_save_failed", applog.KeyEvent, "password_save_failed", "which", pa.role, "actor", actor, "err", err.Error())
		fmt.Fprintf(env.Stderr, "set-password failed: %v\n", err)
		return ExitFail
	}

	// Step 4: no restart is needed. The stored hash changed, so the session fingerprint changed too.
	log.Info("password set", applog.KeyEvent, applog.EvPasswordSet, "which", pa.role, "actor", actor)
	fmt.Fprintln(env.Stdout, "Password saved.")
	return ExitOK
}

// readNewPassword asks for the new password and its repeat. On the console the input is hidden (winsys.ReadHidden);
// on any other stdin the two lines are read as they are. Prompts go to stderr. The returned value keeps its
// spaces and loses only the line end. The error text never contains a password.
func readNewPassword(env Env) (string, error) {
	var read func(prompt string) (string, error)
	if f, ok := env.Stdin.(*os.File); ok && f == os.Stdin {
		read = func(prompt string) (string, error) {
			return winsys.ReadHidden(prompt, os.Stdin, env.Stderr)
		}
	} else {
		br := bufio.NewReader(env.Stdin)
		read = func(prompt string) (string, error) {
			fmt.Fprint(env.Stderr, prompt)
			line, err := br.ReadString('\n')
			if err != nil && (err != io.EOF || line == "") {
				return "", err
			}
			fmt.Fprintln(env.Stderr)
			return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
		}
	}

	first, err := read("New password: ")
	if err != nil {
		return "", errors.New("no password was entered")
	}
	second, err := read("Repeat: ")
	if err != nil {
		return "", errors.New("the repeat was not entered")
	}
	if first != second {
		return "", errors.New("the two passwords differ")
	}
	return first, nil
}
