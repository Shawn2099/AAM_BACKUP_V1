package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// App is one signed-in run of the tool with its menu.
type App struct {
	Pr      *Prompter
	Out     io.Writer
	C       *GcloudCloud
	Guide   *Guide
	Account string // the signed-in Google account (the client's own Gmail)
	OutDir  string // the kit folder: key file, values file, people file
	Now     func() time.Time
	Sleep   func(time.Duration)
	Store   StoreFactory
	Write   FileWriter
	Retries int
	Delay   time.Duration
	NoMail  bool
	Firm    string // default answer for the firm name
	Suffix  string // random part of the suggested names (fixed in tests)
	// Mail runs the Gmail app password step (nil in tests: skipped).
	Mail func() MailResult
	// target is the client's project and cloud storage, found once per run.
	target *Target
}

// Target is the client's project and cloud storage.
type Target struct {
	Project string
	Bucket  string
}

func (a *App) say(f string, x ...any) { fmt.Fprintf(a.Out, f+"\n", x...) }

// MenuItems are the choices after the sign-in.
var MenuItems = []string{
	"Set up a new client (project, billing, cloud storage, backup key, e-mail)",
	"People: who can see or manage the backups",
	"Backup key: test the key file, list the keys, make a new key",
	"Check and repair the cloud storage (settings, space used, rough cost)",
	"Budget alert: an e-mail when the monthly cost reaches an amount",
	"Sign out and clean up",
}

// Menu shows the menu until the person chooses Sign out, or the input ends.
func (a *App) Menu(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		fmt.Fprintln(a.Out)
		n, err := a.Pr.Choose(fmt.Sprintf("Signed in as %s. What do you want to do?", a.Account), MenuItems, len(MenuItems))
		if err != nil {
			return
		}
		fmt.Fprintln(a.Out)
		switch n {
		case 0:
			a.Setup(ctx)
		case 1:
			a.PeopleMenu(ctx)
		case 2:
			a.KeysMenu(ctx)
		case 3:
			a.CheckRepair(ctx)
		case 4:
			a.Budget(ctx)
		default:
			return
		}
	}
}

// fail says an error with its fix line from the problem table.
func (a *App) fail(what string, err error) {
	if p := Classify(err); p != nil {
		err = hint(err, p)
	}
	a.say("  %s: %s", what, errText(err))
}

// ---- finding the client's project and cloud storage ----

// isOurProject says whether a project looks like one that AAM Cloud Setup made: our label, or the ID pattern.
func isOurProject(p gProject) bool {
	return p.Labels[LabelKey] == LabelValue || strings.Contains(p.ProjectID, "-aam-") || strings.HasPrefix(p.Name, "AAM Backup")
}

// isOurBucket says whether a cloud storage looks like ours: our label, or the name pattern.
func isOurBucket(b BucketInfo) bool {
	return b.Labels[LabelKey] == LabelValue || strings.Contains(b.Name, "-aam-backup-") || strings.Contains(b.Name, "aam-backup")
}

// FindTarget finds the client's project and cloud storage: our label or our name pattern. It asks only when there is
// more than one, and asks for the names when there is none.
func (a *App) FindTarget(ctx context.Context) (Target, error) {
	if a.target != nil {
		return *a.target, nil
	}
	a.say("Looking for the AAM Backup cloud storage of %s ...", a.Account)
	ps, err := a.C.listProjects(ctx)
	if err != nil {
		return Target{}, err
	}
	var found []Target
	for _, p := range ps {
		if !isOurProject(p) {
			continue
		}
		bs, err := a.C.BucketsOf(ctx, p.ProjectID)
		if err != nil {
			a.say("  The cloud storages of the project %s cannot be listed: %s", p.ProjectID, errText(err))
			continue
		}
		var ours []BucketInfo
		for _, b := range bs {
			if isOurBucket(b) {
				ours = append(ours, b)
			}
		}
		if len(ours) == 0 && len(bs) == 1 {
			ours = bs // an old setup with its own name: the only cloud storage of an AAM project
		}
		for _, b := range ours {
			found = append(found, Target{Project: p.ProjectID, Bucket: b.Name})
		}
	}
	var t Target
	switch len(found) {
	case 0:
		a.say("  No AAM Backup cloud storage found by its label or name. Type the names (from AAM Cloud values.txt or the setup summary).")
		proj, err := a.Pr.AskValid("Project ID", "", ValidateProjectID)
		if err != nil {
			return Target{}, err
		}
		b, err := a.Pr.AskValid("Cloud storage name", "", ValidateBucket)
		if err != nil {
			return Target{}, err
		}
		t = Target{proj, b}
	case 1:
		t = found[0]
		a.say("  Found: cloud storage %s in the project %s.", t.Bucket, t.Project)
	default:
		var opts []string
		for _, f := range found {
			opts = append(opts, f.Bucket+"  (project "+f.Project+")")
		}
		n, err := a.Pr.Choose("More than one AAM Backup cloud storage was found. Which one?", opts, 1)
		if err != nil {
			return Target{}, err
		}
		t = found[n]
	}
	a.target = &t
	return t, nil
}

// serviceAccountOf returns the backup service account of the cloud storage: the service account with objectAdmin in
// the policy, else aam-backup@<project>.
func serviceAccountOf(pol Policy, project string) string {
	for _, b := range pol.Bindings {
		if b.Role != RoleObjectAdmin {
			continue
		}
		for _, m := range b.Members {
			if strings.HasPrefix(m, "serviceAccount:") {
				return strings.TrimPrefix(m, "serviceAccount:")
			}
		}
	}
	return SAEmail("aam-backup", project)
}

// ---- 1. set up a new client ----

// Setup is menu option 1: the same result as AAM Cloud Setup 1.0, made with gcloud.
func (a *App) Setup(ctx context.Context) bool {
	a.say("SET UP A NEW CLIENT")
	probe := func(dir string) error { return ProbeOutputDir(dir, a.Write) }
	plan, err := GatherPlan(ctx, a.Pr, a.C, Defaults{Firm: a.Firm, OutDir: a.OutDir, Guide: a.Guide, ProbeDir: probe, Suffix: a.Suffix})
	if err != nil {
		a.say("\n%s", err.Error())
		return false
	}
	a.say("\nPlan:")
	for _, l := range PlanLines(plan) {
		a.say("  %s", l)
	}
	if !a.Pr.Yes {
		ans, err := a.Pr.Ask("\nStart now? (yes or no)", "yes")
		if err != nil || !strings.HasPrefix(strings.ToLower(ans), "y") {
			a.say("Stopped. Nothing was changed.")
			return false
		}
	}
	if err := os.MkdirAll(filepath.Dir(plan.KeyPath), 0o755); err != nil {
		a.say("Cannot use the folder for the key file: %v", err)
		return false
	}
	a.say("\nWorking:")
	r := &Runner{Cloud: a.C, Store: a.Store, Write: a.Write, Out: a.Out,
		Sleep: a.Sleep, Retries: a.Retries, Delay: a.Delay, Now: a.Now, Guide: a.Guide}
	r.Rename = func(kind, old string) (string, error) {
		sugg, valid, label := SuggestBucket(plan.Firm, RandSuffix(6)), ValidateBucket, "New cloud storage name"
		if kind == "project" {
			sugg, valid, label = SuggestProjectID(plan.Firm, RandSuffix(6)), ValidateProjectID, "New project ID"
		}
		return a.Pr.AskValid(label, sugg, valid)
	}
	res := r.Run(ctx, plan)
	plan = res.Plan
	fmt.Fprintln(a.Out)
	if !res.OK {
		if err := SaveSummary(plan, res, a.Now()); err != nil {
			a.say("Could not save the summary file: %v", err)
		}
		a.say("NOT READY.\n%s", res.Failure)
		a.say("\nSummary (no secrets): %s", plan.SummaryPath)
		return false
	}
	a.target = &Target{Project: plan.ProjectID, Bucket: plan.Bucket}
	a.say("READY. Type these values in the AAM Backup installer:")
	fmt.Fprint(a.Out, strings.ReplaceAll(InstallerValues(plan), "\r\n", "\n"))
	inKit := SameFolder(filepath.Dir(plan.KeyPath), exeDir())
	a.say("\n%s", KeySavedLine(plan.KeyPath, inKit))
	if vp, err := SaveValues(plan, MailResult{}); err != nil {
		a.say("Could not save the values file: %v", err)
	} else {
		a.say("The installer fills its boxes from: %s (no secrets in it)", vp)
	}
	if err := SaveSummary(plan, res, a.Now()); err != nil {
		a.say("Could not save the summary file: %v", err)
	}
	if !a.NoMail && !a.Pr.Yes && a.Mail != nil {
		res.Mail = a.Mail()
	}
	if err := SaveSummary(plan, res, a.Now()); err != nil {
		a.say("Could not save the summary file: %v", err)
	}
	if _, err := SaveValues(plan, res.Mail); err != nil {
		a.say("Could not save the values file: %v", err)
	}
	a.say("\nSummary (no secrets): %s", plan.SummaryPath)
	a.say("Values for the installer (no secrets): %s", filepath.Join(filepath.Dir(plan.KeyPath), CloudValuesFile))
	fmt.Fprintln(a.Out)
	for _, l := range FinalLines(plan.KeyPath, inKit, res.Mail.Copied) {
		a.say("%s", l)
	}
	if !a.Pr.Yes {
		ans, err := a.Pr.Ask("\nAdd people who may see or manage the backups now? (yes or no)", "no")
		if err == nil && strings.HasPrefix(strings.ToLower(ans), "y") {
			a.PeopleMenu(ctx)
		}
	}
	// The clipboard wait is the last step: the installer runs during it, and nothing is asked after it.
	if res.Mail.Copied {
		WaitAndClearClipboard(ctx, a.Pr, a.Out, res.Mail.copyAgain, ClearOurClipboard)
	}
	return true
}

// errStopped is returned when the person stops a step.
var errStopped = errors.New("stopped")
