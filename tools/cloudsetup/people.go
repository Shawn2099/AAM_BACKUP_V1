package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// People (P309): the client gives other Google accounts access to THIS cloud storage only, never to the project.
//   viewer: roles/storage.objectViewer + roles/storage.legacyBucketReader: see the backup files and download them.
//   admin:  roles/storage.admin: full control of this cloud storage (it can also delete files).
// The client's own Gmail (the signed-in account, owner of the project) is shown and never removed. The backup service
// account and the project roles that Google puts on every cloud storage are shown and never changed here.

// PeopleFile is the list of people with access, next to the key file. CLEAN UP.cmd deletes it.
const PeopleFile = "AAM Cloud people.txt"

// BrowserLink is the page where a person with access opens the backups.
func BrowserLink(bucket string) string {
	return "https://console.cloud.google.com/storage/browser/" + bucket
}

// Prices used for the rough cost (Google list prices for Mumbai, asia-south1, USD, December 2026). They change: the
// texts always point to the live price page.
const (
	PricePage          = "https://cloud.google.com/storage/pricing"
	PriceStandardGB    = 0.023 // per GB and month
	PriceColdlineGB    = 0.006
	PriceArchiveGB     = 0.0025
	PriceColdlineRead  = 0.02 // retrieval, per GB
	PriceArchiveRead   = 0.05
	PriceEgressIndiaGB = 0.12 // internet data out to India and Asia, first 1 TB a month, per GB
)

// DownloadCostLines say that downloads cost money. They are on the screen and in the people file.
func DownloadCostLines() []string {
	return []string{
		"Downloads cost money. For every download Google charges the client:",
		fmt.Sprintf("  - internet data out: about US$%.2f per GB;", PriceEgressIndiaGB),
		fmt.Sprintf("  - for old versions (Coldline) also about US$%.2f per GB, for files older than one year (Archive) about US$%.2f per GB.", PriceColdlineRead, PriceArchiveRead),
		fmt.Sprintf("  Example: downloading 100 GB of old versions costs about US$%.0f. Download only what you need.", 100*(PriceEgressIndiaGB+PriceColdlineRead)),
		"  These are Google's list prices for Mumbai (asia-south1) in December 2026, without tax. Today's prices: " + PricePage,
	}
}

// Person is one entry of the cloud storage policy, in plain words.
type Person struct {
	Member string // "user:a@b.com", "group:...", "serviceAccount:...", "projectOwner:p", ...
	Email  string // for user:, group:, serviceAccount:
	Kind   string // "viewer", "admin", "you", "backup", "project", "other"
	Roles  []string
	What   string // the plain role text
}

// Removable says whether the People menu may remove this person.
func (p Person) Removable() bool {
	return p.Kind == "viewer" || p.Kind == "admin" || p.Kind == "other-user"
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// PeopleOf turns the policy into a list, the signed-in account first.
func PeopleOf(pol Policy, account, saEmail string) []Person {
	roles := map[string][]string{}
	var order []string
	for _, b := range pol.Bindings {
		for _, m := range b.Members {
			k := strings.ToLower(m)
			if _, ok := roles[k]; !ok {
				order = append(order, m)
			}
			roles[k] = append(roles[k], b.Role)
		}
	}
	var out []Person
	out = append(out, Person{Member: "user:" + account, Email: account, Kind: "you",
		What: "the client's own Google account (signed in now): owner of the project, full control. Never removed here."})
	for _, m := range order {
		rs := roles[strings.ToLower(m)]
		sort.Strings(rs)
		kind, email, _ := strings.Cut(m, ":")
		p := Person{Member: m, Email: email, Roles: rs}
		switch {
		case (kind == "user") && strings.EqualFold(email, account):
			continue // shown first
		case kind == "serviceAccount" && strings.EqualFold(email, saEmail):
			p.Kind, p.What = "backup", "AAM Backup itself (the backup key): writes and reads the backups"
		case strings.HasPrefix(kind, "project"):
			p.Kind = "project"
			switch kind {
			case "projectOwner":
				p.What = "every owner of the project (the client's own Google account): full control"
			case "projectEditor":
				p.What = "every editor of the project: full control"
			default:
				p.What = "every viewer of the project: can see the cloud storage"
			}
		case has(rs, RolesAdmin[0]):
			p.Kind, p.What = "admin", "admin: full control of this cloud storage only (can also delete)"
		case has(rs, RolesViewer[0]):
			p.Kind, p.What = "viewer", "viewer: can see and download the backups (this cloud storage only)"
		default:
			p.Kind, p.What = "other", "other roles: "+strings.Join(rs, ", ")
			if kind == "user" || kind == "group" {
				p.Kind = "other-user"
			}
		}
		out = append(out, p)
	}
	return out
}

// ParseEmails splits a list of addresses (comma, semicolon, space or line separated), checks the shape of each and
// removes doubles. It returns the good ones and one plain line for each bad one.
func ParseEmails(s string) (good []string, bad []string) {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t' })
	seen := map[string]bool{}
	for _, e := range f {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if err := ValidMailAddress(e); err != nil {
			bad = append(bad, fmt.Sprintf("%q is not an e-mail address. Check it and add it again.", e))
			continue
		}
		k := strings.ToLower(e)
		if seen[k] {
			continue
		}
		seen[k] = true
		good = append(good, e)
	}
	return good, bad
}

// IsNotGoogleAccount says whether Google refused the member because there is no Google account with that address.
func IsNotGoogleAccount(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "does not exist") || strings.Contains(s, "is not a valid") || strings.Contains(s, "unknown user") ||
		(apiCode(err) == 400 && strings.Contains(s, "invalid argument"))
}

// PeopleMenu is menu option 2.
func (a *App) PeopleMenu(ctx context.Context) {
	a.say("PEOPLE")
	t, err := a.FindTarget(ctx)
	if err != nil {
		a.fail("Cannot find the cloud storage", err)
		return
	}
	for {
		people, ok := a.showPeople(ctx, t)
		if !ok {
			return
		}
		fmt.Fprintln(a.Out)
		n, err := a.Pr.Choose("What do you want to do?", []string{
			"Add viewers (they can see and download the backups; nothing else)",
			"Add admins (full control of this cloud storage only; they can also delete files)",
			"Remove a person",
			"Back to the main menu",
		}, 4)
		if err != nil || n == 3 {
			return
		}
		switch n {
		case 0, 1:
			role := "viewer"
			if n == 1 {
				role = "admin"
			}
			a.addPeople(ctx, t, role)
		case 2:
			a.removePerson(ctx, t, people)
		}
	}
}

// showPeople prints who has access, saves the people file and returns the list.
func (a *App) showPeople(ctx context.Context, t Target) ([]Person, bool) {
	pol, err := a.C.BucketPolicy(ctx, t.Bucket)
	if err != nil {
		a.fail("Cannot read who has access", err)
		return nil, false
	}
	people := PeopleOf(pol, a.Account, serviceAccountOf(pol, t.Project))
	a.say("\nWho has access to the cloud storage %s:", t.Bucket)
	for _, p := range people {
		name := p.Email
		if name == "" {
			name = p.Member
		}
		a.say("  %s: %s", name, p.What)
	}
	a.say("\nThey open the backups here (signed in with their own Google account): %s", BrowserLink(t.Bucket))
	for _, l := range DownloadCostLines() {
		a.say("%s", l)
	}
	if path, err := a.savePeople(t, people); err != nil {
		a.say("Could not save %s: %v", PeopleFile, err)
	} else {
		a.say("Saved: %s", path)
	}
	return people, true
}

// PeopleText is the text of "AAM Cloud people.txt".
func PeopleText(t Target, people []Person) string {
	var b strings.Builder
	w := func(f string, x ...any) { fmt.Fprintf(&b, f+"\r\n", x...) }
	w("AAM Cloud people (made %s)", madeStamp())
	w("Cloud storage: %s", t.Bucket)
	w("Project: %s", t.Project)
	w("Open the backups: %s", BrowserLink(t.Bucket))
	w("Sign in with your own Google account first. Only the people below can open it.")
	w("")
	w("Who has access:")
	for _, p := range people {
		name := p.Email
		if name == "" {
			name = p.Member
		}
		w("  %s: %s", name, p.What)
	}
	w("")
	w("Roles:")
	w("  viewer: can see and download the backups of this cloud storage. Nothing else.")
	w("  admin:  full control of this cloud storage only. Can also delete files. No right on the project or billing.")
	w("")
	for _, l := range DownloadCostLines() {
		w("%s", l)
	}
	return b.String()
}

func (a *App) savePeople(t Target, people []Person) (string, error) {
	path := filepath.Join(a.OutDir, PeopleFile)
	return path, os.WriteFile(path, []byte(PeopleText(t, people)), 0o644)
}

func (a *App) addPeople(ctx context.Context, t Target, role string) {
	a.say("Type the Google e-mail addresses. Separate them with commas, or type one on each line. An empty line ends the list.")
	var all []string
	for {
		line, err := a.Pr.Ask("  E-mail", "")
		if err != nil || strings.TrimSpace(line) == "" {
			break
		}
		all = append(all, line)
	}
	good, bad := ParseEmails(strings.Join(all, "\n"))
	for _, b := range bad {
		a.say("  %s", b)
	}
	for _, e := range good {
		a.say("  %s", a.SetRole(ctx, t, e, role))
	}
}

// SetRole gives one person the role (viewer or admin) on the cloud storage and takes the other role away. It does
// nothing when the person already has the role. It returns one plain line.
func (a *App) SetRole(ctx context.Context, t Target, email, role string) string {
	if strings.EqualFold(email, a.Account) {
		return email + ": this is the signed-in account (the owner). It keeps full control and is not changed."
	}
	add, drop := RolesViewer, RolesAdmin
	if role == "admin" {
		add, drop = RolesAdmin, RolesViewer
	}
	member := "user:" + email
	changed := false
	for _, r := range add {
		c, err := a.C.GrantBucketRole(ctx, t.Bucket, member, r)
		if err != nil {
			if IsNotGoogleAccount(err) {
				return hint(fmt.Errorf("%s is not a Google account", email), ProblemByKey("not-google-account")).Error()
			}
			return email + ": " + errText(hint(err, Classify(err)))
		}
		changed = changed || c
	}
	for _, r := range drop {
		c, err := a.C.RemoveBucketRole(ctx, t.Bucket, member, r)
		if err != nil {
			return email + ": the new role is set, but the old role could not be removed: " + errText(err)
		}
		changed = changed || c
	}
	if !changed {
		return email + ": is already " + role + ". Nothing changed."
	}
	return email + ": is now " + role + "."
}

func (a *App) removePerson(ctx context.Context, t Target, people []Person) {
	var can []Person
	var opts []string
	for _, p := range people {
		if p.Removable() {
			can = append(can, p)
			opts = append(opts, p.Email+" ("+p.Kind+")")
		}
	}
	if len(can) == 0 {
		a.say("There is nobody to remove. The client's own account, AAM Backup itself and the project roles are never removed here.")
		return
	}
	opts = append(opts, "Nobody (back)")
	n, err := a.Pr.Choose("Remove whom?", opts, len(opts))
	if err != nil || n == len(can) {
		return
	}
	p := can[n]
	ans, err := a.Pr.Ask(fmt.Sprintf("Remove %s from the cloud storage %s? (yes or no)", p.Email, t.Bucket), "no")
	if err != nil || !strings.HasPrefix(strings.ToLower(ans), "y") {
		a.say("Not removed.")
		return
	}
	a.say("  %s", a.RemovePerson(ctx, t, p))
}

// RemovePerson takes every role of the person on the cloud storage away.
func (a *App) RemovePerson(ctx context.Context, t Target, p Person) string {
	if !p.Removable() || strings.EqualFold(p.Email, a.Account) {
		return p.Email + ": is not removed here."
	}
	for _, r := range p.Roles {
		if _, err := a.C.RemoveBucketRole(ctx, t.Bucket, p.Member, r); err != nil {
			return p.Email + ": " + errText(hint(err, Classify(err)))
		}
	}
	return p.Email + ": removed. This person cannot open the cloud storage any more."
}
