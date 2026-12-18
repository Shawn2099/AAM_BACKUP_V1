package main

import (
	"context"
	"fmt"
	"strings"
)

// Check and repair (menu option 4): compare the cloud storage with our rules, show space used and a rough monthly
// cost, and put our rules back on request.

// CheckLine is one line of the check.
type CheckLine struct {
	What, Have string
	OK         bool
}

// Report is the result of the check.
type Report struct {
	Lines            []CheckLine
	Location         string
	NeedsRepair      bool
	SA               string
	SAExists, SARole bool
	Protected        bool
	CurrentBytes     int64
	AllBytes         int64
	SpaceKnown       bool
}

// BucketLines compares the cloud storage with our settings.
func BucketLines(b BucketInfo) []CheckLine {
	onOff := func(v bool) string {
		if v {
			return "on"
		}
		return "off"
	}
	lc := "same as ours (docs/gcs_lifecycle.json)"
	lcOK := SameRules(b.Rules(), BuildLifecycle(DefaultRetention()))
	if !lcOK {
		var have []string
		for _, r := range b.Rules() {
			have = append(have, RuleText(r))
		}
		if len(have) == 0 {
			have = []string{"no rules"}
		}
		lc = "DIFFERENT from ours: " + strings.Join(have, "; ")
	}
	pub := "blocked"
	if !b.PublicBlocked() {
		pub = "NOT blocked"
	}
	return []CheckLine{
		{"Location", b.Location, strings.EqualFold(b.Location, "asia-south1")},
		{"Versioning", onOff(b.VersioningOn()), b.VersioningOn()},
		{"Soft delete", onOff(!b.SoftDeleteOff()), b.SoftDeleteOff()},
		{"Public access", pub, b.PublicBlocked()},
		{"Uniform access", onOff(b.UniformOn()), b.UniformOn()},
		{"Lifecycle", lc, lcOK},
	}
}

// GiB is the unit of the Google price list ("GB" there is 2^30 bytes).
const GiB = 1 << 30

// MonthlyCost is the rough monthly storage cost in US dollars: current versions at the Standard price, old versions at
// the Coldline price (our lifecycle moves them to Coldline after one day). Files in Archive cost less, so the real cost
// is the same or lower. Downloads, operations and tax are not in it.
func MonthlyCost(current, all int64) float64 {
	old := all - current
	if old < 0 {
		old = 0
	}
	return float64(current)/GiB*PriceStandardGB + float64(old)/GiB*PriceColdlineGB
}

func gb(n int64) string { return fmt.Sprintf("%.2f GB", float64(n)/GiB) }

// Check gathers the report. It changes nothing.
func (a *App) Check(ctx context.Context, t Target) (Report, error) {
	var r Report
	b, err := a.C.DescribeBucket(ctx, t.Bucket)
	if err != nil {
		return r, err
	}
	r.Location = strings.ToLower(b.Location)
	r.Lines = BucketLines(b)
	pol, err := a.C.BucketPolicy(ctx, t.Bucket)
	if err != nil {
		return r, err
	}
	r.SA = serviceAccountOf(pol, t.Project)
	r.SARole = pol.Has("serviceAccount:"+r.SA, RoleObjectAdmin)
	if ok, err := a.C.ServiceAccountExists(ctx, t.Project, r.SA); err == nil {
		r.SAExists = ok
	} else {
		return r, err
	}
	saText := RoleObjectAdmin + " on this cloud storage"
	switch {
	case !r.SAExists:
		saText = "MISSING (make it with option 1, Set up, with the same names)"
	case !r.SARole:
		saText = "has NO right on this cloud storage"
	}
	r.Lines = append(r.Lines, CheckLine{"Backup service account " + r.SA, saText, r.SAExists && r.SARole})
	if a.C.Lien != nil {
		p, err := a.C.Lien.Protected(ctx, t.Project)
		switch {
		case err != nil:
			r.Lines = append(r.Lines, CheckLine{"Delete protection of the project", "cannot be read: " + errText(err), false})
		case p:
			r.Protected = true
			r.Lines = append(r.Lines, CheckLine{"Delete protection of the project", "on", true})
		default:
			r.Lines = append(r.Lines, CheckLine{"Delete protection of the project", "OFF", false})
		}
	}
	people := PeopleOf(pol, a.Account, r.SA)
	var names []string
	for _, p := range people {
		if p.Kind == "viewer" || p.Kind == "admin" || p.Kind == "other-user" {
			names = append(names, p.Email+" ("+p.Kind+")")
		}
	}
	pl := "only the client and AAM Backup"
	if len(names) > 0 {
		pl = "the client, AAM Backup and " + strings.Join(names, ", ")
	}
	r.Lines = append(r.Lines, CheckLine{"People", pl, true})
	for _, l := range r.Lines {
		if !l.OK && l.What != "Location" && !strings.HasPrefix(l.What, "People") {
			r.NeedsRepair = true
		}
	}
	a.say("  Space used: counting the files (this can take some minutes for a big cloud storage) ...")
	cur, all, err := a.C.SpaceUsed(ctx, t.Bucket)
	if err != nil {
		a.say("  Space used cannot be read: %s", errText(err))
	} else {
		r.CurrentBytes, r.AllBytes, r.SpaceKnown = cur, all, true
	}
	return r, nil
}

// CheckRepair is menu option 4.
func (a *App) CheckRepair(ctx context.Context) {
	a.say("CHECK AND REPAIR")
	t, err := a.FindTarget(ctx)
	if err != nil {
		a.fail("Cannot find the cloud storage", err)
		return
	}
	r, err := a.Check(ctx, t)
	if err != nil {
		a.fail("The check failed", err)
		return
	}
	a.say("\nCloud storage %s (project %s):", t.Bucket, t.Project)
	for _, l := range r.Lines {
		mark := "OK"
		if !l.OK {
			mark = "DIFFERENT"
		}
		a.say("  %-9s %s: %s", mark, l.What, l.Have)
	}
	if r.SpaceKnown {
		a.say("  Space used: current files %s, old versions %s, all together %s.", gb(r.CurrentBytes), gb(r.AllBytes-r.CurrentBytes), gb(r.AllBytes))
		a.say("  Rough cost: about US$%.2f a month for the storage.", MonthlyCost(r.CurrentBytes, r.AllBytes))
		a.say("    Assumed: current files at US$%.3f per GB a month (Standard), old versions at US$%.4f (Coldline),", PriceStandardGB, PriceColdlineGB)
		a.say("    Google's list prices for Mumbai (asia-south1), December 2026, without tax. Files older than a year are in")
		a.say("    Archive and cost less. Downloads cost extra (see People). Today's prices: %s", PricePage)
	}
	fmt.Fprintln(a.Out)
	opts := []string{"Repair: put our rules back", "Remove the delete protection (ONLY for a test project that you will delete)", "Back to the main menu"}
	def := 3
	if r.NeedsRepair {
		a.say("Something is different from our rules. Repair puts them back.")
		def = 1
	}
	n, err := a.Pr.Choose("What do you want to do?", opts, def)
	if err != nil {
		return
	}
	switch n {
	case 0:
		a.Repair(ctx, t, r)
	case 1:
		a.RemoveProtection(ctx, t)
	}
}

// Repair puts our rules back: the cloud storage settings, the role of the backup service account, the delete
// protection. It makes no key and adds no person.
func (a *App) Repair(ctx context.Context, t Target, r Report) bool {
	ok := true
	loc := r.Location
	if loc == "" {
		loc = "asia-south1"
	}
	a.say("  Cloud storage settings ...")
	if _, err := a.C.EnsureBucket(ctx, t.Project, BucketSpec{Name: t.Bucket, Location: loc, Ret: DefaultRetention()}); err != nil {
		a.fail("    Failed", err)
		ok = false
	} else {
		a.say("    Passed: versioning on, soft delete off, public access blocked, uniform access, our lifecycle.")
	}
	if r.SAExists {
		a.say("  Right of the backup service account ...")
		if changed, err := a.C.GrantBucketRole(ctx, t.Bucket, "serviceAccount:"+r.SA, RoleObjectAdmin); err != nil {
			a.fail("    Failed", err)
			ok = false
		} else if changed {
			a.say("    Passed: %s given again.", RoleObjectAdmin)
		} else {
			a.say("    Passed: it was correct.")
		}
	} else {
		a.say("  The backup service account %s is missing. Repair does not make keys: run option 1, Set up a new client, with the same project and cloud storage names.", r.SA)
		ok = false
	}
	a.say("  Delete protection of the project ...")
	if made, err := a.C.EnsureLien(ctx, t.Project); err != nil {
		a.fail("    Failed", err)
		ok = false
	} else if made {
		a.say("    Passed: set.")
	} else {
		a.say("    Passed: it was set.")
	}
	if ok {
		a.say("Repair done.")
	} else {
		a.say("Repair is not complete. Read the lines above.")
	}
	return ok
}

// RemoveProtection removes our lien, for a test project only. The person must type the project ID.
func (a *App) RemoveProtection(ctx context.Context, t Target) bool {
	if a.C.Lien == nil {
		return false
	}
	a.say("This removes the delete protection of the project %s.", t.Project)
	a.say("Do this ONLY for a test project that you are going to delete. A real client's project must keep it.")
	ans, err := a.Pr.Ask("Type the project ID to confirm (or press Enter to stop)", "")
	if err != nil || ans != t.Project {
		a.say("Not removed.")
		return false
	}
	n, err := a.C.Lien.RemoveOurs(ctx, t.Project)
	if err != nil {
		a.fail("The delete protection was not removed", err)
		return false
	}
	if n == 0 {
		a.say("There was no delete protection made by AAM Cloud Setup. Another lien may still block the deletion.")
		return false
	}
	a.say("The delete protection is removed. The project can now be deleted in the Google Cloud console.")
	return true
}
