package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"aam/internal/secrets"
	"aam/internal/winsys"
)

func cmdSetSecret(env Env, args []string) int {
	fs := flag.NewFlagSet("set-secret", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	filePath := fs.String("file", "", "read secret value from file")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(env.Stderr, "usage: aam set-secret <smtp_password|gcs_key_json|nas_password> [--file path]")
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
		val = b
	} else {
		var raw string
		var err error
		if env.Stdin != nil && env.Stdin != os.Stdin {
			b, rerr := io.ReadAll(env.Stdin)
			err = rerr
			raw = strings.TrimRight(string(b), "\r\n")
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
	fmt.Fprintf(env.Stdout, "Secret %s updated.\n", name)
	return ExitOK
}
