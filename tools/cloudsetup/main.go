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

	"golang.org/x/term"
)

var version = "1.0"

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	fs := flag.NewFlagSet("AAMCloudSetup", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "only print the plan; no sign-in, no changes")
	clientFile := fs.String("oauth-client", "", "path of an oauth_client.json that replaces the client built into the program")
	clientID := fs.String("client-id", "", "OAuth client ID (instead of the file)")
	clientSecret := fs.String("client-secret", "", "OAuth client secret (instead of the file)")
	yes := fs.Bool("yes", false, "use every default without asking (no e-mail step)")
	firm := fs.String("firm", "", "firm name (default for the first question)")
	outDir := fs.String("out", "", "folder for the key file, the summary and AAM Cloud values.txt (default: the folder of this program)")
	noMail := fs.Bool("no-mail", false, "skip the Gmail app password step")
	problems := fs.Bool("problems", false, "print the table of known problems and their fixes, then stop")
	asHTML := fs.Bool("html", false, "with -problems: print HTML table rows")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *problems {
		fmt.Print(ProblemTable(*asHTML))
		return 0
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
		// The kit folder: the key file and the values file go next to the installer, so that it finds them.
		if exe, err := os.Executable(); err == nil {
			od = filepath.Dir(exe)
		} else {
			home, _ := os.UserHomeDir()
			od = filepath.Join(home, "Desktop")
		}
	}
	defer ClearOurClipboard() // on every way out: the app password must not stay on the clipboard
	pr := NewPrompter(os.Stdin, out)
	pr.Yes = *yes
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		pr.ReadSecret = func() (string, error) { b, err := term.ReadPassword(fd); return string(b), err }
	}

	if !*dry {
		// The key file is saved with a user-only ACL. Check the folder now, before the sign-in and before anything is made in
		// Google, so that a read-only folder or a FAT pen drive is found at the start.
		checked, err := CheckOutputFolder(pr, od, DefaultFallbackFolder(), WriteSecretFile)
		if err != nil {
			fmt.Fprintln(out, err.Error())
			return 1
		}
		od = checked
	}

	var cloud Cloud
	var gc *GoogleCloud
	var guide *Guide
	var browser *Browser
	if !*dry {
		var err error
		if browser, err = FindBrowser(); err != nil {
			fmt.Fprintln(out, err.Error())
			return 2
		}
		exe, _ := os.Executable()
		id, sec, src, err := ResolveOAuthClient(*clientID, *clientSecret, *clientFile, filepath.Dir(exe))
		if err != nil {
			fmt.Fprintln(out, noClientHelp(err))
			return 2
		}
		_ = src
		ts, err := SignIn(ctx, id, sec, func(f string, a ...any) { fmt.Fprintf(out, f+"\n", a...) }, browser.Open)
		if err != nil {
			fmt.Fprintf(out, "Sign-in failed: %v\nIf Google showed \"Access blocked\", see the problem table in START HERE.html.\n", err)
			return 1
		}
		fmt.Fprint(out, "Signed in.\n\n")
		if gc, err = NewGoogleCloud(ctx, ts); err != nil {
			fmt.Fprintf(out, "Cannot start the Google clients: %v\n", err)
			return 1
		}
		cloud = gc
		guide = &Guide{Pr: pr, Out: out, Open: browser.Open, MaxPages: 6}
	}

	var probeDir func(string) error
	if !*dry {
		probeDir = func(dir string) error { return ProbeOutputDir(dir, WriteSecretFile) }
	}
	plan, err := GatherPlan(ctx, pr, cloud, Defaults{Firm: *firm, OutDir: od, Guide: guide, ProbeDir: probeDir})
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
		Sleep: time.Sleep, Retries: 12, Delay: 5 * time.Second, Now: time.Now, Guide: guide}
	r.Rename = func(kind, old string) (string, error) {
		sugg := SuggestBucket(plan.Firm, RandSuffix(6))
		valid := ValidateBucket
		label := "New cloud storage name"
		if kind == "project" {
			sugg, valid, label = SuggestProjectID(plan.Firm, RandSuffix(6)), ValidateProjectID, "New project ID"
		}
		return pr.AskValid(label, sugg, valid)
	}
	res := r.Run(ctx, plan)
	plan = res.Plan
	fmt.Fprintln(out)
	if !res.OK {
		if err := SaveSummary(plan, res, time.Now()); err != nil {
			fmt.Fprintf(out, "Could not save the summary file: %v\n", err)
		}
		fmt.Fprintln(out, "NOT READY.\n"+res.Failure)
		fmt.Fprintf(out, "\nSummary (no secrets): %s\n", plan.SummaryPath)
		return 1
	}
	fmt.Fprintln(out, "READY. Type these values in the AAM Backup installer:")
	fmt.Fprint(out, strings.ReplaceAll(InstallerValues(plan), "\r\n", "\n"))
	fmt.Fprintf(out, "\nThe key file is secret. It is saved in this folder (%s), next to the installer. Keep a copy on the support pen drive and delete other copies.\n", filepath.Dir(plan.KeyPath))
	if vp, err := SaveValues(plan, MailResult{}); err != nil {
		fmt.Fprintf(out, "Could not save the values file: %v\n", err)
	} else {
		fmt.Fprintf(out, "The installer fills its boxes from: %s (no secrets in it)\n", vp)
	}
	if err := SaveSummary(plan, res, time.Now()); err != nil { // saved now, and again after the e-mail step
		fmt.Fprintf(out, "Could not save the summary file: %v\n", err)
	}

	if !*noMail && !*yes {
		res.Mail = RunMailStep(MailDeps{Pr: pr, G: guide, Out: out, Dial: DialSMTP, Clip: CopySecret, Now: time.Now})
	}
	if err := SaveSummary(plan, res, time.Now()); err != nil {
		fmt.Fprintf(out, "Could not save the summary file: %v\n", err)
	}
	if _, err := SaveValues(plan, res.Mail); err != nil {
		fmt.Fprintf(out, "Could not save the values file: %v\n", err)
	}
	fmt.Fprintf(out, "\nSummary (no secrets): %s\n", plan.SummaryPath)
	fmt.Fprintf(out, "Values for the installer (no secrets): %s\n", filepath.Join(filepath.Dir(plan.KeyPath), CloudValuesFile))
	fmt.Fprintln(out, "\nNow run the installer from this folder: 3 - Install AAM Backup.cmd. It fills the boxes from the values file.")
	fmt.Fprintln(out, "Close the private browser window now: the client is then signed out of this PC.")
	fmt.Fprintln(out, "After the install, clean up: run CLEAN UP.cmd in the kit folder. It deletes AAM NAS values.txt, AAM Cloud values.txt, the key file and NAS Prepare.log. Keep one copy of the key file on the support pen drive. The clipboard is cleared below.")
	if res.Mail.Copied {
		WaitAndClearClipboard(ctx, pr, out, ClearOurClipboard)
	}
	return 0
}
