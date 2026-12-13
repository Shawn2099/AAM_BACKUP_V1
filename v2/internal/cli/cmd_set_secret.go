package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// cleanSecretText drops a leading UTF-8 byte order mark (PowerShell 5.1 Set-Content and Out-File can add
// one, which would silently become part of a password) and the trailing line end.
func cleanSecretText(s string) string {
	return strings.TrimRight(strings.TrimPrefix(s, "\xef\xbb\xbf"), "\r\n")
}

func cmdSetSecret(env Env, args []string) int {
	fs := newVerbFlags(env, "set-secret")
	filePath := fs.String("file", "", "read the secret value from a file")
	rotate := fs.Bool("rotate-session-key", false, "make a new dashboard session key (after a restart, all users log in again)")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if *rotate {
		// 22 s6.5 step 1: exactly one of <name> or --rotate-session-key; the rotate form takes no value.
		if fs.NArg() != 0 || *filePath != "" {
			fmt.Fprintln(env.Stderr, "usage: aam set-secret --rotate-session-key")
			return ExitUsage
		}
		return rotateSessionKey(env)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(env.Stderr, "usage: aam set-secret <smtp_password|gcs_key_json|nas_password> [--file path] | --rotate-session-key")
		return ExitUsage
	}
	name := fs.Arg(0)

	var val []byte
	if *filePath != "" {
		b, err := os.ReadFile(*filePath)
		if err != nil {
			fmt.Fprintf(env.Stderr, "AAM Backup could not read the file: %v\n", err)
			return ExitFail
		}
		val = []byte(cleanSecretText(string(b)))
	} else {
		var raw string
		var err error
		if env.Stdin != nil && env.Stdin != os.Stdin {
			b, rerr := io.ReadAll(env.Stdin)
			err = rerr
			raw = cleanSecretText(string(b))
		} else {
			raw, err = winsys.ReadHidden("Enter secret value: ", os.Stdin, env.Stderr)
		}
		if err != nil {
			fmt.Fprintf(env.Stderr, "AAM Backup could not read the secret: %v\n", err)
			return ExitFail
		}
		val = []byte(raw)
	}

	st := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
	if _, err := os.Stat(env.Paths.Secrets()); os.IsNotExist(err) {
		if err := st.Create(); err != nil {
			fmt.Fprintf(env.Stderr, "AAM Backup could not create secrets.dpapi: %v\n", err)
			return ExitFail
		}
	}
	warnings, err := st.Set(name, val)
	if err != nil {
		fmt.Fprintf(env.Stderr, "set-secret did not work: %v\n", err)
		return ExitFail
	}
	for _, w := range warnings {
		fmt.Fprintf(env.Stderr, "WARN: %s\n", w.Msg)
	}
	if name == secrets.NameSMTPPassword {
		refreshLastGood(env, st)
	}
	logSecretSet(env, name)
	fmt.Fprintf(env.Stdout, "Secret %s updated.\n", name)
	return ExitOK
}

// refreshLastGood rewrites last_good_alerts.json after an SMTP password change, so the watchdog's fallback mail
// does not keep the old password (R4-9). Best effort: a failure is a warning, the secret itself is saved.
func refreshLastGood(env Env, st *secrets.Store) {
	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err == nil {
		n := notify.New(notify.Deps{
			Paths:   env.Paths,
			Secrets: st.Snapshot,
			Protect: winsys.Protect,
		})
		err = n.WriteLastGood(cfg)
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "WARN: AAM Backup did not update last_good_alerts.json. The watchdog can use the old password in its fallback email: %v\n", err)
	}
}

// rotateSessionKey is `set-secret --rotate-session-key` (22 s6.5 step 5). The running service loads the key
// once at startup, so the new key applies after a restart (the message says so).
func rotateSessionKey(env Env) int {
	st := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
	if _, err := os.Stat(env.Paths.Secrets()); os.IsNotExist(err) {
		if err := st.Create(); err != nil {
			fmt.Fprintf(env.Stderr, "AAM Backup could not create secrets.dpapi: %v\n", err)
			return ExitFail
		}
	}
	if err := st.RotateSessionKey(); err != nil {
		fmt.Fprintf(env.Stderr, "set-secret did not work: %v\n", err)
		return ExitFail
	}
	logSecretSet(env, "session_key (rotated)")
	fmt.Fprintln(env.Stdout, "New session key saved. AAM Backup uses the old key until you restart it. "+
		"After the restart, all users must log in to the dashboard again.")
	return ExitOK
}

// logSecretSet records a secret change made at the server (F10): one app-log line and, when the database opens, one
// audit row, as the dashboard does. Only the secret's name is written, never its value.
func logSecretSet(env Env, name string) {
	user := "cli"
	if env.Win != nil {
		user = env.Win.CurrentUser()
	}
	if env.Log != nil {
		env.Log.Info("secret_set", applog.KeyFileOnly, true, "event", "secret_set", "name", name, "actor", "cli:"+user)
	}
	ctx := context.Background()
	// Silent when there is no database yet (a secret may be set before the first start): the log line stays.
	db, _, oerr := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: env.Paths.Root, Now: env.Now})
	if oerr != nil || db == nil {
		return
	}
	defer func() { _ = db.Close() }()
	actor := store.Actor{Kind: store.ActorCLI, Name: user}
	if err := db.AppendAudit(ctx, actor.Event("secret.set", name, nil)); err != nil && env.Log != nil {
		env.Log.Warn("secret_set audit not written", "event", "secret_set", "name", name, "err", err.Error())
	}
}
