package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"aam/internal/config"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// cleanSecretText drops a leading UTF-8 byte order mark (PowerShell 5.1 Set-Content and Out-File can add
// one, which would silently become part of a password) and the trailing line end.
func cleanSecretText(s string) string {
	return strings.TrimRight(strings.TrimPrefix(s, "\xef\xbb\xbf"), "\r\n")
}

func cmdSetSecret(env Env, args []string) int {
	fs := flag.NewFlagSet("set-secret", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	filePath := fs.String("file", "", "read secret value from file")
	rotate := fs.Bool("rotate-session-key", false, "replace the dashboard session key (signs everyone out after a restart)")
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
			fmt.Fprintf(env.Stderr, "read file: %v\n", err)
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
			fmt.Fprintf(env.Stderr, "read secret: %v\n", err)
			return ExitFail
		}
		val = []byte(raw)
	}

	st := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
	if _, err := os.Stat(env.Paths.Secrets()); os.IsNotExist(err) {
		if err := st.Create(); err != nil {
			fmt.Fprintf(env.Stderr, "create secrets.dpapi: %v\n", err)
			return ExitFail
		}
	}
	warnings, err := st.Set(name, val)
	if err != nil {
		fmt.Fprintf(env.Stderr, "set-secret failed: %v\n", err)
		return ExitFail
	}
	for _, w := range warnings {
		fmt.Fprintf(env.Stderr, "WARN: %s\n", w.Msg)
	}
	if name == secrets.NameSMTPPassword {
		refreshLastGood(env, st)
	}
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
		fmt.Fprintf(env.Stderr, "WARN: last_good_alerts.json not refreshed (the watchdog's fallback mail may use the old password): %v\n", err)
	}
}

// rotateSessionKey is `set-secret --rotate-session-key` (22 s6.5 step 5). The running service loads the key
// once at startup, so the new key applies after a restart (the message says so).
func rotateSessionKey(env Env) int {
	st := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
	if _, err := os.Stat(env.Paths.Secrets()); os.IsNotExist(err) {
		if err := st.Create(); err != nil {
			fmt.Fprintf(env.Stderr, "create secrets.dpapi: %v\n", err)
			return ExitFail
		}
	}
	if err := st.RotateSessionKey(); err != nil {
		fmt.Fprintf(env.Stderr, "set-secret failed: %v\n", err)
		return ExitFail
	}
	fmt.Fprintln(env.Stdout, "New session key saved. The running service keeps the old key until it is restarted; "+
		"after the restart everyone must sign in to the dashboard again.")
	return ExitOK
}
