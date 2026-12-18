// AAM Cloud Setup prepares and manages a client's Google Cloud for AAM Backup.
// It is a support tool, separate from the product. It does its Google work with Google's own command line tool,
// gcloud, which the support kit carries (P309). AAM Backup itself does not use gcloud.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

var version = "2.0"

func main() { os.Exit(run(os.Args[1:])) }

// browserEnv marks the run of AAMCloudSetup.exe that gcloud starts as its browser (see openForGcloud).
const browserEnv = "AAM_CLOUDSETUP_BROWSER"

func run(args []string) int {
	// gcloud auth login starts "BROWSER <address>". BROWSER is this program, so the sign-in page opens in the private
	// window (Chrome Incognito, then Edge InPrivate).
	if os.Getenv(browserEnv) == "1" && len(args) == 1 && strings.HasPrefix(args[0], "https://") {
		return openForGcloud(args[0])
	}
	fs := flag.NewFlagSet("AAMCloudSetup", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "only print the setup plan; no sign-in, no changes")
	yes := fs.Bool("yes", false, "set up a new client with every default, without the menu (no e-mail step)")
	firm := fs.String("firm", "", "firm name (default for the first question)")
	outDir := fs.String("out", "", "folder for the key file, the summary, AAM Cloud values.txt, AAM Cloud people.txt and the log (default: the folder of this program)")
	noMail := fs.Bool("no-mail", false, "skip the Gmail app password step")
	problems := fs.Bool("problems", false, "print the table of known problems and their fixes, then stop")
	asHTML := fs.Bool("html", false, "with -problems: print HTML table rows")
	check := fs.Bool("check", false, "check the gcloud zip of the kit against the built-in pin and say whether the Google tools are prepared on this PC (no sign-in, no network, no unpack), then stop: exit 0 = good, 1 = a problem")
	gdir := fs.String("gcloud", "", "use this UNPACKED gcloud folder (tests; default: the kit's gcloud zip, prepared on this PC)")
	toolsDir := fs.String("tools-dir", "", "the folder for the prepared Google tools (default: %LOCALAPPDATA%\\AAMCloudSetup, or %SystemDrive%\\AAMgcloud when that path is too long)")
	prepare := fs.Bool("prepare-google-tools", false, "prepare the Google tools on this PC now (check the zip, unpack it if needed, gcloud version), then stop. No sign-in.")
	remove := fs.Bool("remove-google-tools", false, "delete the prepared Google tools from this PC, then stop (CLEAN UP.cmd does this). AAM Cloud Setup prepares them again next time.")
	cleanSignIns := fs.Bool("clean-sign-ins", false, "cancel and delete the Google sign-ins that an AAM Cloud Setup window left on this PC (it was closed with X, or the PC was turned off), then stop (CLEAN UP.cmd does this first). Windows that still run are not touched.")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *check {
		return CheckKit(NewTools(exeDir(), *toolsDir, nil, nil), *gdir, os.Stdout)
	}
	if *cleanSignIns {
		return CleanSignIns(NewTools(exeDir(), *toolsDir, nil, nil), os.Stdout)
	}
	if *remove {
		lines, err := NewTools(exeDir(), *toolsDir, nil, nil).Remove()
		for _, l := range lines {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Println("The Google tools could not be removed: " + errText(err))
			return 1
		}
		return 0
	}
	if *prepare {
		ctx, stop := stopContext()
		defer stop()
		root, release, err := NewTools(exeDir(), *toolsDir, os.Stdout, nil).Prepare(ctx)
		if err != nil {
			fmt.Println("The Google tools could not be prepared: " + errText(err))
			return 1
		}
		release()
		fmt.Println("Google tools: OK in " + root)
		return 0
	}
	if *problems {
		fmt.Print(ProblemTable(*asHTML))
		return 0
	}
	ctx, stop := stopContext()
	defer stop()

	out := os.Stdout
	fmt.Fprintf(out, "AAM Cloud Setup %s (Google Cloud CLI %s)\n\n", version, GcloudPin().Version)
	if *dry {
		fmt.Fprint(out, "DRY RUN: nothing is changed and you do not sign in.\n\n")
	}
	od := *outDir
	if od == "" {
		// The kit folder: the key file and the values file go next to the installer, so that it finds them.
		if d := exeDir(); d != "" {
			od = d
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

	if *dry {
		plan, err := GatherPlan(ctx, pr, nil, Defaults{Firm: *firm, OutDir: od})
		if err != nil {
			fmt.Fprintln(out, "\n"+err.Error())
			return 1
		}
		fmt.Fprintln(out, "\nPlan:")
		for _, l := range PlanLines(plan) {
			fmt.Fprintln(out, "  "+l)
		}
		fmt.Fprintln(out, "\nDry run ended. Nothing was changed.")
		return 0
	}

	// The sign-in needs a private window of Chrome or Edge. Without them it would open in the default browser: on Windows
	// Server 2016 that is Internet Explorer, where the Google sign-in fails in confusing ways. Say so at once, before
	// the Google tools are prepared.
	browser, berr := FindBrowser()
	if berr != nil {
		fmt.Fprintln(out, errText(hint(berr, ProblemByKey("no-browser"))))
		return 1
	}

	// The key file is saved with a user-only ACL. Check the folder now, before the sign-in and before anything is made in
	// Google, so that a read-only folder or a FAT pen drive is found at the start.
	checked, err := CheckOutputFolder(pr, od, DefaultFallbackFolder(), WriteSecretFile)
	if err != nil {
		fmt.Fprintln(out, err.Error())
		return 1
	}
	od = checked

	log, err := OpenLog(od)
	if err != nil {
		fmt.Fprintf(out, "The log file cannot be written in %s (%v). The tool goes on without it.\n", od, err)
		log = nil
	}
	defer log.Close()
	// The Google tools: the kit's gcloud zip, checked against the pin and unpacked on this PC the first time (P310).
	var root string
	if *gdir != "" {
		if root, err = FindGcloud(*gdir); err != nil {
			fmt.Fprintln(out, err.Error())
			return 2
		}
	} else {
		r, release, err := NewTools(exeDir(), *toolsDir, out, log).Prepare(ctx)
		if err != nil {
			fmt.Fprintln(out, "The Google tools could not be prepared: "+errText(err))
			return 1
		}
		defer release() // the tools are in use until the end: no other window deletes them meanwhile
		root = r
		defer fmt.Fprintf(out, "\nThe Google tools stay in %s for the next run. CLEAN UP.cmd removes them.\n", root)
	}
	log.Printf("AAM Cloud Setup %s started, gcloud %s in %s", version, GcloudVersionFile(root), root)
	for _, l := range CleanStaleSessions(func(cfg string) *Gcloud { return NewGcloud(root, cfg, log) }, log, "") {
		fmt.Fprintln(out, l)
	}

	sess, err := NewSession(root, log)
	if err != nil {
		fmt.Fprintln(out, err.Error())
		return 1
	}
	code := signedIn(ctx, sess, browser, pr, out, od, *firm, *yes, *noMail)
	// Clean up: also after an error and after Ctrl+C (ctx is cancelled, the defers still run).
	fmt.Fprintln(out, "\nSigning out and cleaning up ...")
	for _, l := range sess.Close() {
		fmt.Fprintln(out, "  "+l)
	}
	return code
}

// signedIn signs in and runs the menu. The caller cleans up.
func signedIn(ctx context.Context, sess *Session, b *Browser, pr *Prompter, out io.Writer, od, firm string, yes, noMail bool) int {
	// Ctrl+C, or a closed console window (SIGTERM: Windows gives a few seconds only): clean up at once and end. The main
	// flow may be waiting for an answer on the console, so it cannot be trusted to get there.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			lines := sess.Close()
			fmt.Fprintln(out, "\nStopped. Signing out and cleaning up:")
			for _, l := range lines {
				fmt.Fprintln(out, "  "+l)
			}
			ClearOurClipboard()
			os.Exit(1)
		}
	}()
	open := b.Open
	if self, err := os.Executable(); err == nil {
		if bw := browserForGcloud(self, sess.Dir, copyExe); bw != "" {
			sess.G.Browser = bw
			sess.G.ExtraEnv = append(sess.G.ExtraEnv, browserEnv+"=1")
		}
	}
	sess.G.Console = out
	guide := &Guide{Pr: pr, Out: out, Open: open, MaxPages: 6}

	fmt.Fprintln(out, "Sign in now with the CLIENT's Google account (the client's own Gmail) in the browser window.")
	fmt.Fprintln(out, "Google asks to allow \"Google Cloud SDK\": press Allow. If no window opens, copy the address below into a private window.")
	if err := sess.Login(ctx); err != nil {
		fmt.Fprintf(out, "Sign-in failed: %s\n", errText(hint(err, signInProblem(err))))
		return 1
	}
	fmt.Fprintf(out, "\nSigned in as %s.\n", sess.Account)
	sess.G.Console = nil

	app := &App{Pr: pr, Out: out, C: &GcloudCloud{G: sess.G, Lien: &LienAPI{G: sess.G}}, Guide: guide, Account: sess.Account,
		OutDir: od, Now: time.Now, Sleep: time.Sleep, Store: NewKeyStore(sess.G), Write: WriteSecretFile,
		Retries: 12, Delay: 5 * time.Second, NoMail: noMail, Firm: firm}
	app.Mail = func() MailResult {
		return RunMailStep(MailDeps{Pr: pr, G: guide, Out: out, Dial: DialSMTP, Clip: CopySecret, Now: time.Now})
	}
	if yes {
		if !app.Setup(ctx) {
			return 1
		}
		return 0
	}
	app.Menu(ctx)
	return 0
}

// stopContext is cancelled by Ctrl+C and by closing the console window (X, SIGTERM on Windows). For a closed window it
// first sets WindowClosing: Windows ends the program a few seconds later, so the clean up must be short.
func stopContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case s := <-ch:
			if s == syscall.SIGTERM {
				WindowClosing.Store(true)
			}
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() { signal.Stop(ch); cancel() }
}

// signInProblem is the known problem of a failed sign-in: the known table first, else "signin-failed".
func signInProblem(err error) *Problem {
	if p := Classify(err); p != nil {
		return p
	}
	return ProblemByKey("signin-failed")
}

// openForGcloud opens the sign-in page for gcloud in the private window and ends at once.
func openForGcloud(url string) int {
	b, err := FindBrowser()
	if err != nil {
		return 1
	}
	if err := b.Open(url); err != nil {
		return 1
	}
	return 0
}
