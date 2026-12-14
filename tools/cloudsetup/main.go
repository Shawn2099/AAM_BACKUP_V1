// AAM Cloud Setup prepares a client's Google Cloud for AAM Backup.
// It is a support tool, separate from the product. It uses the Google Cloud
// client libraries; AAM Backup itself does not (P297).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

var version = "1.0"

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	fs := flag.NewFlagSet("AAMCloudSetup", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "only print the plan; no sign-in, no changes")
	clientFile := fs.String("oauth-client", "", "path of oauth_client.json (default: next to the program)")
	clientID := fs.String("client-id", "", "OAuth client ID (instead of the file)")
	clientSecret := fs.String("client-secret", "", "OAuth client secret (instead of the file)")
	yes := fs.Bool("yes", false, "use every default without asking")
	firm := fs.String("firm", "", "firm name (default for the first question)")
	outDir := fs.String("out", "", "folder for the key file and the summary (default: Desktop)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	out := os.Stdout
	fmt.Fprintf(out, "AAM Cloud Setup %s\n\n", version)
	if *dry {
		fmt.Fprint(out, "DRY RUN: nothing is changed and you do not sign in.\n\n")
	}
	od := *outDir
	if od == "" {
		home, _ := os.UserHomeDir()
		od = filepath.Join(home, "Desktop")
	}
	pr := NewPrompter(os.Stdin, out)
	pr.Yes = *yes

	var cloud Cloud
	var gc *GoogleCloud
	if !*dry {
		id, sec := *clientID, *clientSecret
		if id == "" {
			path := *clientFile
			if path == "" {
				exe, _ := os.Executable()
				path = filepath.Join(filepath.Dir(exe), "oauth_client.json")
			}
			var err error
			if id, sec, err = LoadOAuthClient(path); err != nil {
				fmt.Fprintf(out, "I cannot read the OAuth client: %v\nPut oauth_client.json next to the program, or use -oauth-client / -client-id and -client-secret.\nSee docs/handover/CLOUD_SETUP_TOOL.md.\n", err)
				return 2
			}
		}
		ts, err := SignIn(ctx, id, sec, func(f string, a ...any) { fmt.Fprintf(out, f+"\n", a...) }, OpenBrowser)
		if err != nil {
			fmt.Fprintf(out, "Sign-in failed: %v\n", err)
			return 1
		}
		fmt.Fprint(out, "Signed in.\n\n")
		if gc, err = NewGoogleCloud(ctx, ts); err != nil {
			fmt.Fprintf(out, "Cannot start the Google clients: %v\n", err)
			return 1
		}
		cloud = gc
	}

	plan, err := GatherPlan(ctx, pr, cloud, Defaults{Firm: *firm, OutDir: od})
	if err != nil {
		fmt.Fprintln(out, "\n"+err.Error())
		return 1
	}
	fmt.Fprintln(out, "\nPlan:")
	for _, l := range PlanLines(plan) {
		fmt.Fprintln(out, "  "+l)
	}
	if *dry {
		fmt.Fprintln(out, "\nDry run ended. Nothing was changed.")
		return 0
	}
	if !*yes {
		a, err := pr.Ask("\nStart now? (yes or no)", "yes")
		if err != nil || !strings.HasPrefix(strings.ToLower(a), "y") {
			fmt.Fprintln(out, "Stopped. Nothing was changed.")
			return 1
		}
	}
	if err := os.MkdirAll(filepath.Dir(plan.KeyPath), 0o755); err != nil {
		fmt.Fprintf(out, "Cannot use the folder for the key file: %v\n", err)
		return 1
	}

	fmt.Fprintln(out, "\nWorking:")
	r := &Runner{Cloud: cloud, Store: NewStoreWithKey, Write: WriteSecretFile, Out: out,
		Sleep: time.Sleep, Retries: 12, Delay: 5 * time.Second, Now: time.Now}
	res := r.Run(ctx, plan)
	if err := SaveSummary(plan, res, time.Now()); err != nil {
		fmt.Fprintf(out, "Could not save the summary file: %v\n", err)
	}
	fmt.Fprintln(out)
	if !res.OK {
		fmt.Fprintln(out, "NOT READY.\n"+res.Failure)
		fmt.Fprintf(out, "\nSummary (no secrets): %s\n", plan.SummaryPath)
		return 1
	}
	fmt.Fprintln(out, "READY. Type these values in the AAM Backup installer:")
	fmt.Fprint(out, strings.ReplaceAll(InstallerValues(plan), "\r\n", "\n"))
	fmt.Fprintf(out, "\nThe key file is secret. Copy it to the main server for the install, keep a copy on the support pen drive, and delete other copies.\nSummary (no secrets): %s\n", plan.SummaryPath)
	return 0
}
