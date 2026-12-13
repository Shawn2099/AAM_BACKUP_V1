package cli

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"

	"aam/internal/applog"
	"aam/internal/doctor"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/support"
	"aam/internal/winsys"
)

// supportBuild is the seam for support.Build (24 s3); tests replace it with a recorder. Same idea as restoreRun.
var supportBuild = support.Build

// supportNamesWarning is printed on every run that includes client file and folder names (24 s6 step 3.9).
// L7: config.toml is in every bundle, so both warnings name the e-mail addresses of the settings.
const supportNamesWarning = "Send this bundle only to support. It can contain the names of client files and folders. It contains the email addresses from the settings."

// supportAddressesWarning is printed with --no-filenames: the names are left out, the settings (with their e-mail
// addresses) are not.
const supportAddressesWarning = "Send this bundle only to support. It contains the email addresses from the settings."

// supportBundleUsage is the usage text of `aam support-bundle` (22 s6.1, 24 s6 step 3.9).
const supportBundleUsage = "Usage: aam support-bundle [--out DIR] [--no-filenames]"

// cmdSupportBundle implements `aam support-bundle [--out DIR] [--no-filenames]` (22 s6, 24). Elevation is checked by
// Run before this. The verb does not load config.toml (22 s6.1 table) and opens aam.db only in store.ModeTool through
// support.Env.Store, so it never creates, restores or moves a database. Exit 0 prints the zip path, exit 1 a build
// error, exit 2 a usage error (support.Build is not called).
func cmdSupportBundle(env Env, args []string) int {
	fs := flag.NewFlagSet("support-bundle", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	outDir := fs.String("out", "", "folder for the zip file (default: Root\\support)")
	noNames := fs.Bool("no-filenames", false, "do not put the names of client files and folders in the bundle")
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(env.Stdout, supportBundleUsage)
			return ExitOK
		}
		fmt.Fprintf(env.Stderr, "%v\n%s\n", err, supportBundleUsage)
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "unexpected argument %q\n%s\n", fs.Arg(0), supportBundleUsage)
		return ExitUsage
	}

	logger := env.Log
	if logger == nil {
		logger = applog.Discard()
	}

	doc := newLiveDoctorOps(env.Paths, env.Now)
	doc.log = logger
	seam := support.Env{
		Paths:         env.Paths,
		Now:           env.Now,
		Doctor:        func(ctx context.Context) []doctor.Check { return doc.checks(ctx, true) },
		Secrets:       func() (map[string]string, error) { return supportSecrets(env.Paths) },
		Store:         func(ctx context.Context) (*store.DB, error) { return supportStore(ctx, env) },
		RcloneVersion: doc.rcloneVersion,
		EventLog:      winsys.ReadEventLog,
		Log:           logger,
	}

	path, err := supportBuild(context.Background(), seam, support.Options{OutDir: *outDir, NoFileNames: *noNames})
	if err != nil {
		fmt.Fprintf(env.Stderr, "The support bundle did not work: %v\n", err)
		return ExitFail
	}
	fmt.Fprintf(env.Stdout, "Support bundle written: %s\n", path)
	if !*noNames {
		fmt.Fprintln(env.Stdout, supportNamesWarning)
	} else {
		fmt.Fprintln(env.Stdout, supportAddressesWarning)
	}
	return ExitOK
}

// supportStore opens aam.db for the support bundle in store.ModeTool: quick check only, no auto-restore, no
// migration, never created (24 s3, s6 step 0). A failure is returned to support.Build, which notes it in the manifest.
func supportStore(ctx context.Context, env Env) (*store.DB, error) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: env.Paths.Root, Now: env.Now})
	if err != nil {
		if db != nil {
			_ = db.Close()
		}
		return nil, err
	}
	return db, nil
}

// supportSecrets returns the secret values the bundle scrubs and lists (24 s6 steps 2 and 3.5). A missing
// secrets.dpapi means every secret is not set, not unreadable, so it returns empty values and no error. Any other
// read failure is returned and support.Build marks secrets.txt as unreadable.
func supportSecrets(p paths.Paths) (map[string]string, error) {
	s, err := secrets.Open(p.Secrets(), winsys.DPAPI{}).Snapshot()
	if err != nil {
		if errors.Is(err, secrets.ErrNotFound) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	out := map[string]string{
		secrets.NameSMTPPassword: s.SMTPPassword,
		secrets.NameGCSKeyJSON:   s.GCSKeyJSON,
		secrets.NameNASPassword:  s.NASPassword,
	}
	if len(s.SessionKey) > 0 {
		out["session_key"] = base64.StdEncoding.EncodeToString(s.SessionKey)
	}
	return out, nil
}
