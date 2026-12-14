package main

import (
	"errors"
	"fmt"
	"html"
	"strings"
)

// Class says what the tool does with a known error.
type Class int

const (
	ClassWait   Class = iota // Google needs time: wait and try again by itself
	ClassPage                // a person must do something in a Google page: open it, wait for Enter, try again
	ClassRename              // the name is taken: ask for a new name
	ClassFatal               // stop and print the fix
)

// Problem is one known error with its plain fix. The table KnownProblems is
// the one source for the tool and for the problem table in START HERE.html
// (AAMCloudSetup.exe -problems).
type Problem struct {
	Key   string
	Class Class
	Title string   // what the person sees happen
	Fix   string   // one plain line: what to do
	URL   string   // page to open in the private window (ClassPage)
	Match []string // lowercase pieces of the error text; any one matches
	Code  int      // HTTP code, used when no text matches (0 = not used)
	Kind  string   // for ClassRename: "bucket" or "project"
}

const (
	URLConsole       = "https://console.cloud.google.com/"
	URLBillingCreate = "https://console.cloud.google.com/billing/create"
	URLBilling       = "https://console.cloud.google.com/billing"
	URLServiceAccts  = "https://console.cloud.google.com/iam-admin/serviceaccounts"
	URL2SV           = "https://myaccount.google.com/signinoptions/two-step-verification"
	URLAppPasswords  = "https://myaccount.google.com/apppasswords"
	URLAddSession    = "https://accounts.google.com/AddSession?continue="
)

// KnownProblems is ordered: the first match wins.
var KnownProblems = []Problem{
	{Key: "tos", Class: ClassPage, URL: URLConsole,
		Title: "Google Cloud Terms of Service not accepted (a new account cannot make its first project)",
		Fix:   "In the window: tick the box for the Terms of Service, choose the country India, press Agree and Continue.",
		Match: []string{"terms of service", "tos_not_accepted", "must accept the terms", "accept the terms"}},
	{Key: "billing-none", Class: ClassPage, URL: URLBillingCreate,
		Title: "No billing account",
		Fix:   "In the window: choose the country India, add the client's card, press Start Billing.",
		Match: []string{"no_billing_account"}},
	{Key: "billing-closed", Class: ClassPage, URL: URLBilling,
		Title: "Billing account closed, or not linked to the project",
		Fix:   "In the window: open the billing account, press Reopen account (or make a new one), then link the project to it.",
		Match: []string{"billing account is closed", "billing account has been closed", "closed billing", "billing is disabled", "billingnotenabled", "billing_disabled", "billing must be enabled", "billing to be enabled", "billing account for the project is not enabled", "requires billing"}},
	{Key: "billing-role", Class: ClassFatal,
		Title: "No right to use the billing account",
		Fix:   "Sign in as the owner of the billing account, or ask the owner to add the role Billing Account User. Then run the tool again.",
		Match: []string{"billing.resourceassociations", "billing account user"}},
	{Key: "scopes", Class: ClassFatal,
		Title: "Not every permission box was ticked at sign-in",
		Fix:   "Run the tool again and press Allow on the Google permission screen. Leave every box ticked.",
		Match: []string{"insufficient authentication scopes", "access_token_scope_insufficient", "did not consent", "required scope"}},
	{Key: "signin-failed", Class: ClassFatal,
		Title: "The sign-in did not finish (the window was closed, Cancel was pressed, or the time ran out)",
		Fix:   "Run the tool again. Sign in with the client's Google account and press Allow. If no window opens, copy the address that the tool shows into a private window.",
		Match: []string{"access_denied", "localservertimeout", "timed out waiting", "web authentication", "authorization code"}},
	{Key: "key-limit", Class: ClassPage, URL: URLServiceAccts,
		Title: "The service account already has 10 keys",
		Fix:   "In the window: open the service account aam-backup, open the tab Keys, delete the old keys, then press Enter here.",
		Match: []string{"maximum number of keys", "key limit"}},
	{Key: "key-blocked", Class: ClassFatal,
		Title: "The Google organization blocks service account keys",
		Fix:   "Ask the Google administrator to set \"Disable service account key creation\" to Not enforced for this project. Then run the tool again: it only makes the key.",
		Match: []string{"disableserviceaccountkeycreation", "key creation is not allowed"}},
	{Key: "org-policy", Class: ClassFatal,
		Title: "An organization policy of the client's Google Workspace blocks this step",
		Fix:   "Ask the Google administrator of the organization to allow it for this project, or use a personal Gmail account. Then run the tool again.",
		Match: []string{"organization policy", "constraints/"}},
	{Key: "bucket-taken", Class: ClassRename, Kind: "bucket",
		Title: "The cloud storage name is taken by someone else",
		Fix:   "The tool asks for another name. Type a new name, or press Enter to use the suggestion.",
		Match: nil}, // returned by cloud_gcloud.go with the hint already attached
	{Key: "project-taken", Class: ClassRename, Kind: "project",
		Title: "The project ID is taken by someone else",
		Fix:   "The tool asks for another ID. Type a new ID, or press Enter to use the suggestion.",
		Match: nil}, // returned by cloud_gcloud.go with the hint already attached
	{Key: "api-off", Class: ClassWait,
		Title: "A Google service is not turned on yet (API not enabled)",
		Fix:   "Nothing to do: the tool waits and tries again by itself (up to 1 minute). If it still fails, run the tool again: Set up turns the services on again.",
		Match: []string{"has not been used in project", "api has not been used", "accessnotconfigured", "service_disabled", "it is disabled", "enable it by visiting"}},
	{Key: "rate-limit", Class: ClassWait,
		Title: "Google says too many calls per minute (rate limit)",
		Fix:   "Nothing to do: the tool waits a little and tries again by itself.",
		Match: []string{"ratelimitexceeded", "rate limit", "per minute", "too many requests", "resource_exhausted"}},
	{Key: "quota", Class: ClassFatal,
		Title: "This Google account reached a Google limit (too many projects, or a quota)",
		Fix:   "Run the tool again and choose \"Use the existing project\". Or ask the client which old project can be deleted.",
		Match: []string{"project quota", "too many projects", "projects quota", "limit of projects", "maximum number of projects", "allotted"}},
	{Key: "deleted", Class: ClassFatal,
		Title: "The project is shut down (pending deletion)",
		Fix:   "Run the tool again and make a new project with a new ID.",
		Match: []string{"pending deletion", "delete_requested", "has been deleted"}},
	// Before signin-expired: a wrong clock makes Google answer "invalid_grant" too (the key test), and the fix is the clock.
	{Key: "clock", Class: ClassFatal,
		Title: "The clock of this PC is wrong (Google refuses the time of the sign-in or of the key)",
		Fix:   "Set the date, the time and the time zone of this PC right (Settings, Time and language, Date and time: Set time automatically; or ask the IT person), then run the tool again.",
		Match: ClockErrorTexts},
	{Key: "signin-expired", Class: ClassFatal, Code: 401,
		Title: "The sign-in is not valid any more",
		Fix:   "Choose Sign out, close the private window and run the tool again.",
		Match: []string{"invalid_grant", "invalid credentials", "unauthenticated", "reauthentication", "token has been expired or revoked", "run: $ gcloud auth login", "gcloud auth login` to obtain"}},
	{Key: "network", Class: ClassWait,
		Title: "No internet, or Google cannot be reached",
		Fix:   "Check the internet on this PC. The tool tries again by itself. If it keeps failing, a firewall or proxy blocks googleapis.com on port 443: run AAM Cloud Setup on another PC with open internet, then copy BOTH the key file and AAM Cloud values.txt into the kit folder on the main server.",
		Match: []string{"no such host", "dial tcp", "connection refused", "connection reset", "i/o timeout", "tls handshake", "unexpected eof", "context deadline exceeded", "unavailable", "backenderror", "internal error"}},
	{Key: "not-google-account", Class: ClassFatal,
		Title: "The e-mail address is not a Google account (People)",
		Fix:   "Ask the person for the address of their Google account (for example their Gmail), or ask them to make a Google account with this address at https://accounts.google.com/signup. Then add them again.",
		Match: nil}, // returned by people.go with the hint already attached
	{Key: "no-browser", Class: ClassFatal,
		Title: "Google Chrome or Microsoft Edge is not on this PC (AAM Cloud Setup stops at the start)",
		Fix:   "Install Google Chrome or Microsoft Edge on this PC (or ask the IT person), then run the tool again. Or run AAM Cloud Setup on another Windows 10 or 11 PC that has Chrome or Edge, then copy BOTH the key file and AAM Cloud values.txt into the kit folder on the main server.",
		Match: nil}, // returned by main.go with the hint already attached
	{Key: "gcloud-zip-missing", Class: ClassFatal,
		Title: "The Google tools file (the gcloud zip in the kit folder gcloud) is not there",
		Fix:   "Copy the WHOLE support kit folder again from the office (with its gcloud folder), then run 0 - CHECK THIS KIT.cmd.",
		Match: nil}, // returned by tools.go with the hint already attached
	{Key: "gcloud-zip-wrong", Class: ClassFatal,
		Title: "The Google tools file (the gcloud zip) is changed or broken",
		Fix:   "Delete this kit folder. Extract the kit again from the original zip, or copy it again from the office. Then run 0 - CHECK THIS KIT.cmd.",
		Match: nil}, // returned by tools.go with the hint already attached
	{Key: "tools-space", Class: ClassFatal,
		Title: "Too little free disk space to prepare the Google tools (about 1 GB is needed)",
		Fix:   "Make at least 1 GB free on the drive named above (empty the Recycle Bin, delete old files in the temp folder), then run the tool again.",
		Match: nil}, // returned by tools.go with the hint already attached
	{Key: "tools-busy", Class: ClassFatal,
		Title: "Another AAM Cloud Setup window uses the Google tools",
		Fix:   "Finish or close the other AAM Cloud Setup window, then run the tool again.",
		Match: nil}, // returned by tools.go with the hint already attached
	{Key: "tools-folder", Class: ClassFatal,
		Title: "No folder for the Google tools on this PC (the path of the user folder is too long, and the folder AAMgcloud on drive C: cannot be made)",
		Fix:   "Close the tool. Right-click 1 - Run AAM Cloud Setup.cmd and choose Run as administrator: then the tool can make the folder AAMgcloud on drive C:.",
		Match: nil}, // returned by tools.go with the hint already attached
	{Key: "tools-unpack", Class: ClassFatal,
		Title: "The Google tools could not be prepared on this PC (an antivirus program or a locked file)",
		Fix:   "Wait one minute and run the tool again: it starts the preparation again from the beginning. If it repeats, restart the PC, or allow AAMCloudSetup.exe in the antivirus program, and run the tool again.",
		Match: nil}, // returned by tools.go with the hint already attached
	{Key: "permission", Class: ClassFatal, Code: 403,
		Title: "This Google account does not have the right (permission denied)",
		Fix:   "Wrong account. Choose Sign out, close the private window, run the tool again and sign in with the client's own Gmail (the one that owns the project and the billing account).",
		Match: []string{"permission denied", "does not have permission", "the caller does not have", "forbidden"}},
}

// ClockErrorTexts are pieces of the errors that a wrong PC clock gives: Google refuses the time in the key's sign-in
// token (JWT, "iat" and "exp"), and a TLS certificate looks not yet valid or expired (Python's OpenSSL, Go's x509).
var ClockErrorTexts = []string{"invalid jwt", "reasonable timeframe", "iat and exp", "certificate is not yet valid", "is not yet valid", "certificate has expired"}

// IsClockError says whether an error text looks like a wrong PC clock.
func IsClockError(s string) bool {
	s = strings.ToLower(s)
	for _, m := range ClockErrorTexts {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// ProblemByKey returns the table entry with this key.
func ProblemByKey(k string) *Problem {
	for i := range KnownProblems {
		if KnownProblems[i].Key == k {
			return &KnownProblems[i]
		}
	}
	panic("unknown problem key " + k)
}

// Classify finds the known problem for an error, or nil.
func Classify(err error) *Problem {
	if err == nil {
		return nil
	}
	var h *HintedError
	if errors.As(err, &h) {
		return h.P
	}
	s := strings.ToLower(errMessage(err))
	for i := range KnownProblems {
		p := &KnownProblems[i]
		for _, m := range p.Match {
			if strings.Contains(s, m) {
				return p
			}
		}
	}
	for i := range KnownProblems {
		p := &KnownProblems[i]
		if p.Code != 0 && p.Code == apiCode(err) {
			return p
		}
	}
	return nil
}

// errMessage is the error text without the gcloud command line: a command line (a project ID, a cloud storage name,
// "gcloud auth login" itself) must not decide which problem it is.
func errMessage(err error) string {
	s := err.Error()
	var ge *GcloudError
	if errors.As(err, &ge) {
		s = strings.Replace(s, ge.Cmd+": ", "", 1)
	}
	return s
}

// HintedError carries the plain fix with the error.
type HintedError struct {
	Err error
	P   *Problem
}

func (h *HintedError) Error() string { return errText(h.Err) + "\n    Fix: " + h.P.Fix }
func (h *HintedError) Unwrap() error { return h.Err }

func hint(err error, p *Problem) error {
	if err == nil || p == nil {
		return err
	}
	var h *HintedError
	if errors.As(err, &h) {
		return err
	}
	return &HintedError{err, p}
}

// ProblemTable prints the table of known problems as markdown or as HTML rows.
func ProblemTable(asHTML bool) string {
	var b strings.Builder
	act := func(p Problem) string {
		switch p.Class {
		case ClassWait:
			return "Waits and tries again by itself"
		case ClassPage:
			return "Opens " + p.URL + " in the private window, waits for Enter, checks again"
		case ClassRename:
			return "Asks for a new name"
		}
		return "Stops and prints the fix"
	}
	if asHTML {
		b.WriteString("<table>\n<tr><th>What happens</th><th>What the tool does</th><th>What to do</th></tr>\n")
		for _, p := range KnownProblems {
			fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td><td>%s</td></tr>\n", html.EscapeString(p.Title), html.EscapeString(act(p)), html.EscapeString(p.Fix))
		}
		b.WriteString("</table>\n")
		return b.String()
	}
	b.WriteString("| What happens | What the tool does | What to do |\n|---|---|---|\n")
	for _, p := range KnownProblems {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", p.Title, act(p), p.Fix)
	}
	return b.String()
}
