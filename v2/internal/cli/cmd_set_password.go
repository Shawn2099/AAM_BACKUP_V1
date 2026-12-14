package cli

// `aam set-password admin [--name <name>]` (22 s6.6, P281). It sets the Admin's password: it makes the Admin
// when there is none, and --name gives or changes the Admin's name. The two entries must match, the password
// must pass password.CheckNew, must not be the name and must differ from the old User login (settings
// viewer_hash: the dashboard takes the role from the hash that matches). settings admin_hash is written too, so
// the session fingerprint changes (03 s10.9) and the running service needs no restart. A User's password is not
// set here: the Admin does that on the Users page. No password and no hash is printed or logged. The store is
// opened in ModeTool, so the verb never creates aam.db and never reads config.toml.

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
	setPasswordUsage = "usage: aam set-password admin [--name <name>]"
	setPasswordHelp  = "Usage: aam set-password admin [--name <name>]\n" +
		"  Sets the password of the Admin. Type the password two times at the prompt.\n" +
		"  --name  gives the Admin this name. A new Admin without --name has the name \"Admin\".\n" +
		"  The Admin makes and resets users on the Users page.\n" +
		"  This command needs administrator rights. Sessions end when a password changes."

	noUserPasswordText = "There is no User password. The Admin makes and resets users on the Users page."
	startServiceText   = "Start the AAM Backup service once, then run this command again."
)

// setPasswordArgs is the parsed command line of set-password.
type setPasswordArgs struct {
	name    string // --name, trimmed and checked; empty when not given
	viewer  bool   // the removed viewer role was asked for
	help    bool
	problem string // empty when the arguments are valid
}

// parseSetPasswordArgs reads the role and the flags in any order. The Go flag package stops at the first
// positional argument, so `admin --name x` is parsed here by hand. A password given in argv is a positional
// argument too: it is refused without being echoed.
func parseSetPasswordArgs(args []string) setPasswordArgs {
	var out setPasswordArgs
	var positional []string
	var name string
	clearFlag, nameGiven := false, false
	problem := func(s string) {
		if out.problem == "" {
			out.problem = s
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "-help" || a == "--help":
			out.help = true
		case a == "--clear" || a == "-clear":
			clearFlag = true
		case a == "--name" || a == "-name":
			nameGiven = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				name = args[i]
			} else {
				problem("--name needs a name after it")
			}
		case strings.HasPrefix(a, "--name=") || strings.HasPrefix(a, "-name="):
			nameGiven = true
			name = a[strings.Index(a, "=")+1:]
		case strings.HasPrefix(a, "-") && len(a) > 1:
			problem("unknown flag (the only flag is --name)")
		default:
			positional = append(positional, a)
		}
	}
	if out.help {
		return out
	}
	switch {
	case len(positional) == 0:
		problem("give the role: admin")
	case positional[0] == "viewer" && len(positional) == 1:
		out.viewer = true
		return out
	case len(positional) > 1:
		problem("give only the role. Type the password at the prompt, not on the command line")
	case positional[0] != "admin":
		problem("the role must be admin")
	case clearFlag:
		problem("you cannot clear the Admin password")
	}
	if nameGiven && out.problem == "" {
		checked, err := password.CheckUserName(name)
		if err != nil {
			problem(err.Error())
		}
		out.name = checked
	}
	return out
}

func cmdSetPassword(env Env, args []string) int {
	pa := parseSetPasswordArgs(args)
	if pa.help {
		fmt.Fprintln(env.Stdout, setPasswordHelp)
		return ExitOK
	}
	if pa.viewer {
		fmt.Fprintln(env.Stderr, noUserPasswordText)
		return ExitUsage
	}
	if pa.problem != "" {
		fmt.Fprintf(env.Stderr, "%s\n%s\n", setPasswordUsage, pa.problem)
		return ExitUsage
	}

	ctx := context.Background()
	db, code := openUsersDB(ctx, env)
	if db == nil {
		return code
	}
	defer func() { _ = db.Close() }()

	log := env.Log
	if log == nil {
		log = applog.Discard()
	}
	actor := store.Actor{Kind: store.ActorCLI, Name: env.Win.CurrentUser()}
	failed := func(err error) int {
		log.Error("password_save_failed", applog.KeyEvent, "password_save_failed", "which", "admin",
			"actor", "cli:"+actor.Name, "err", err.Error())
		fmt.Fprintf(env.Stderr, "set-password did not work: %v\n", err)
		return ExitFail
	}

	// The name the password belongs to: --name, else the Admin's, else the name of a new Admin.
	name := pa.name
	if name == "" {
		admin, err := db.ActiveAdmin(ctx)
		switch {
		case err == nil:
			name = admin.Name
		case errors.Is(err, store.ErrNotFound):
			name = store.DefaultAdminName
		default:
			return failed(err)
		}
	}

	newPW, err := readNewPassword(env)
	if err != nil {
		fmt.Fprintf(env.Stderr, "set-password: %v\n", err)
		return ExitFail
	}
	err = password.CheckNew(newPW)
	if err == nil {
		err = password.CheckNotName(newPW, name)
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "set-password: AAM Backup does not accept the password: %v\n", err)
		return ExitFail
	}
	viewerHash, _, err := db.GetSetting(ctx, store.KeyViewerHash)
	if err != nil {
		return failed(err)
	}
	if viewerHash != "" {
		same, err := password.Verify(viewerHash, newPW)
		if err != nil {
			return failed(err)
		}
		if same {
			fmt.Fprintln(env.Stderr, "set-password: the Admin password must not be the same as the old shared User password")
			return ExitFail
		}
	}
	h, err := password.Hash(newPW, rand.Reader)
	if err != nil {
		return failed(err)
	}
	var admin store.User
	err = db.Write(ctx, func(tx *store.Tx) error {
		var err error
		admin, err = tx.SaveAdmin(ctx, pa.name, h, actor)
		return err
	})
	if errors.Is(err, store.ErrNameTaken) {
		fmt.Fprintln(env.Stderr, "set-password: a user has this name. Use a different name.")
		return ExitFail
	}
	if err != nil {
		return failed(err)
	}

	// No restart is needed. The stored hash changed, so the session fingerprint changed too.
	log.Info("password set", applog.KeyEvent, applog.EvPasswordSet, "which", "admin", "actor", "cli:"+actor.Name)
	fmt.Fprintf(env.Stdout, "Password saved.\nThe name of the Admin is %s.\n", admin.Name)
	return ExitOK
}

// openUsersDB opens the database for the verbs that read or change users. On failure it prints why and returns
// a nil database with the exit code.
func openUsersDB(ctx context.Context, env Env) (*store.DB, int) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: env.Paths.Root, Now: env.Now})
	switch {
	case err == nil:
		return db, ExitOK
	case errors.Is(err, store.ErrReaderVersion):
		return nil, dbNewer(env, err)
	case errors.Is(err, store.ErrNotMigrated):
		fmt.Fprintln(env.Stderr, startServiceText)
	default:
		fmt.Fprintf(env.Stderr, "AAM Backup cannot open the database: %v\n", err)
	}
	return nil, ExitFail
}

// readNewPassword asks for the new password and its repeat. On the console the input is hidden (winsys.ReadHidden);
// on any other stdin the two lines are read as they are. Prompts go to stderr. The returned value keeps its
// spaces and loses only the line end. The error text never contains a password.
func readNewPassword(env Env) (string, error) {
	var read func(prompt string) (string, error)
	isTTY := false
	if f, ok := env.Stdin.(*os.File); ok && f == os.Stdin {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			isTTY = true
		}
	}
	if isTTY {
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
		return "", errors.New("the second password was not entered")
	}
	if first != second {
		return "", errors.New("the two passwords are not the same")
	}
	return first, nil
}
