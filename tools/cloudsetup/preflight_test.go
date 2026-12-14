package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type tosCloud struct {
	listCloud
	tosLeft int // ListProjects fails with the Terms of Service error this many times
	billing [][]BillingAccount
	closed  []BillingAccount
	bcalls  int
}

func (c *tosCloud) ListProjects(context.Context) ([]ProjectInfo, error) {
	if c.tosLeft > 0 {
		c.tosLeft--
		return nil, errors.New("googleapi: Error 400: Callers must accept Terms of Service, failedPrecondition")
	}
	return nil, nil
}
func (c *tosCloud) ListBillingAccounts(context.Context) ([]BillingAccount, error) {
	i := c.bcalls
	if i >= len(c.billing) {
		i = len(c.billing) - 1
	}
	c.bcalls++
	return c.billing[i], nil
}
func (c *tosCloud) ListClosedBillingAccounts(context.Context) ([]BillingAccount, error) {
	return c.closed, nil
}

func guideFor(in string) (*Guide, *bytes.Buffer, *[]string) {
	p, out := scripted(in)
	var opened []string
	return &Guide{Pr: p, Out: out, Open: func(u string) error { opened = append(opened, u); return nil }, MaxPages: 3}, out, &opened
}

func TestPreflightTermsOfService(t *testing.T) {
	g, out, opened := guideFor("\n")
	c := &tosCloud{tosLeft: 1, billing: [][]BillingAccount{{{"billingAccounts/A", "Acct"}}}}
	accts, err := Preflight(context.Background(), g, c)
	if err != nil || len(accts) != 1 {
		t.Fatalf("%v %v", err, accts)
	}
	if len(*opened) != 1 || (*opened)[0] != "https://console.cloud.google.com/" {
		t.Errorf("opened %v", *opened)
	}
	if !strings.Contains(out.String(), "Terms of Service") || !strings.Contains(out.String(), "Agree and Continue") || !strings.Contains(out.String(), "Press Enter when it is done") {
		t.Errorf("one-line fix missing:\n%s", out)
	}
	if c.tosLeft != 0 {
		t.Error("did not check again")
	}
}

func TestPreflightNoBillingThenCreated(t *testing.T) {
	g, out, opened := guideFor("\n")
	c := &tosCloud{billing: [][]BillingAccount{nil, {{"billingAccounts/A", "Acct"}}}}
	accts, err := Preflight(context.Background(), g, c)
	if err != nil || len(accts) != 1 || c.bcalls != 2 {
		t.Fatalf("%v %v calls=%d\n%s", err, accts, c.bcalls, out)
	}
	if len(*opened) != 1 || (*opened)[0] != URLBillingCreate {
		t.Errorf("opened %v", *opened)
	}
}

func TestPreflightClosedBillingOpensBillingPage(t *testing.T) {
	g, _, opened := guideFor("\n")
	c := &tosCloud{billing: [][]BillingAccount{nil, {{"billingAccounts/A", "Acct"}}}, closed: []BillingAccount{{"billingAccounts/Z", "Old"}}}
	if _, err := Preflight(context.Background(), g, c); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 || (*opened)[0] != URLBilling {
		t.Errorf("opened %v", *opened)
	}
}

func TestPreflightStopWord(t *testing.T) {
	g, _, opened := guideFor("stop\n")
	c := &tosCloud{billing: [][]BillingAccount{nil}}
	_, err := Preflight(context.Background(), g, c)
	if err == nil || !strings.Contains(err.Error(), "billing") || len(*opened) != 1 {
		t.Errorf("%v %v", err, *opened)
	}
}

func TestPreflightGivesUpAfterMaxPages(t *testing.T) {
	g, _, opened := guideFor(strings.Repeat("\n", 10))
	c := &tosCloud{billing: [][]BillingAccount{nil}}
	if _, err := Preflight(context.Background(), g, c); err == nil {
		t.Error("should fail")
	}
	if len(*opened) != 3 {
		t.Errorf("opened %d pages", len(*opened))
	}
}

func TestPreflightNoGuideDoesNotHang(t *testing.T) {
	c := &tosCloud{billing: [][]BillingAccount{nil}}
	if _, err := Preflight(context.Background(), nil, c); err == nil {
		t.Error("should fail")
	}
}

// ToS found at the project step (the first change): page, Enter, retry.
func TestRunToSAtProjectCreateGuides(t *testing.T) {
	h := newHarness()
	g, out, opened := guideFor("\n")
	h.r.Guide = g
	// make the fake error a Terms of Service text
	h.r.Cloud = &tosOnCreate{fakeCloud: h.f}
	res := h.r.Run(context.Background(), testPlan())
	if !res.OK {
		t.Fatalf("%s\n%s", h.out, out)
	}
	if len(*opened) != 1 || (*opened)[0] != URLConsole {
		t.Errorf("opened %v", *opened)
	}
}

type tosOnCreate struct {
	*fakeCloud
	done bool
}

func (t *tosOnCreate) CreateProject(ctx context.Context, id, n string) error {
	if !t.done {
		t.done = true
		return errors.New("Create project: googleapi: Error 400: Callers must accept Terms of Service")
	}
	return t.fakeCloud.CreateProject(ctx, id, n)
}

func TestRunBucketTakenAsksNewName(t *testing.T) {
	h := newHarness()
	h.r.Cloud = &takenCloud{fakeCloud: h.f, takenName: testPlan().Bucket}
	h.r.Rename = func(kind, old string) (string, error) {
		if kind != "bucket" {
			t.Errorf("kind %s", kind)
		}
		return "sole-copy-new-name-1", nil
	}
	res := h.r.Run(context.Background(), testPlan())
	if !res.OK || res.Plan.Bucket != "sole-copy-new-name-1" {
		t.Fatalf("%+v\n%s", res, h.out)
	}
}

type takenCloud struct {
	*fakeCloud
	takenName string
}

func (c *takenCloud) EnsureBucket(ctx context.Context, p string, s BucketSpec) (bool, error) {
	if s.Name == c.takenName {
		return false, hint(errors.New("The cloud storage name is already used by someone else."), ProblemByKey("bucket-taken"))
	}
	return c.fakeCloud.EnsureBucket(ctx, p, s)
}

func TestRunAPINotEnabledWaitsByItself(t *testing.T) {
	h := newHarness()
	h.r.Retries = 4
	n := 0
	h.r.Cloud = &apiOff{fakeCloud: h.f, n: &n}
	res := h.r.Run(context.Background(), testPlan())
	if !res.OK || n != 3 {
		t.Fatalf("n=%d %+v\n%s", n, res, h.out)
	}
}

type apiOff struct {
	*fakeCloud
	n *int
}

func (a *apiOff) EnableServices(ctx context.Context, p string, s []string) error {
	*a.n++
	if *a.n < 3 {
		return errors.New("googleapi: Error 403: Cloud Storage API has not been used in project 123 before or it is disabled")
	}
	return a.fakeCloud.EnableServices(ctx, p, s)
}

func TestRunPermissionDeniedIsRetriedThenShowsFix(t *testing.T) {
	h := newHarness()
	h.r.Retries = 3
	sleeps := 0
	h.r.Sleep = func(time.Duration) { sleeps++ }
	h.r.Cloud = &denied{fakeCloud: h.f}
	res := h.r.Run(context.Background(), testPlan())
	if res.OK || sleeps != 2 { // a 403 right after a change can be a delay: tried 3 times first
		t.Fatalf("sleeps=%d %+v", sleeps, res)
	}
	if !strings.Contains(h.out.String(), "Fix: Wrong account") {
		t.Errorf("no fix line:\n%s", h.out)
	}
}

func TestFixLineSurvivesLongGoogleError(t *testing.T) {
	h := newHarness()
	h.r.Retries = 1
	long := "googleapi: Error 403: The caller does not have permission, forbidden\nDetails:\n" + strings.Repeat("[{\"@type\": \"type.googleapis.com/google.rpc.ErrorInfo\"}]", 40)
	h.r.Cloud = &denied{fakeCloud: h.f, msg: long}
	h.r.Run(context.Background(), testPlan())
	if len(long) < 1500 || !strings.Contains(h.out.String(), "Fix: Wrong account") {
		t.Errorf("fix cut off:\n%s", h.out)
	}
}

type denied struct {
	*fakeCloud
	msg string
}

func (d *denied) EnsureBucket(context.Context, string, BucketSpec) (bool, error) {
	if d.msg != "" {
		return false, errors.New(d.msg)
	}
	return false, errors.New("googleapi: Error 403: The caller does not have permission")
}

func TestClosedBillingDoesNotLink(t *testing.T) {
	h := newHarness()
	h.r.Cloud = &noLink{fakeCloud: h.f}
	h.r.Retries = 2
	res := h.r.Run(context.Background(), testPlan())
	if res.OK || !strings.Contains(h.out.String(), "did not link") {
		t.Errorf("%+v\n%s", res, h.out)
	}
}

type noLink struct{ *fakeCloud }

func (n *noLink) LinkBilling(context.Context, string, string) error { return nil }

func TestProblemTable(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range KnownProblems {
		if seen[p.Key] || p.Title == "" || p.Fix == "" {
			t.Errorf("bad entry %q", p.Key)
		}
		seen[p.Key] = true
		if p.Class == ClassPage && !strings.HasPrefix(p.URL, "https://") {
			t.Errorf("%s: page problem needs a URL", p.Key)
		}
		for _, m := range p.Match {
			if m != strings.ToLower(m) {
				t.Errorf("%s: match %q must be lowercase", p.Key, m)
			}
		}
		if strings.Contains(strings.ToLower(p.Title+p.Fix), "bucket") {
			t.Errorf("%s: say cloud storage, not bucket", p.Key)
		}
	}
	cases := map[string]string{
		"Callers must accept Terms of Service":                             "tos",
		"constraints/iam.disableServiceAccountKeyCreation":                 "key-blocked",
		"Error 400: Precondition: constraints/gcp.resourceLocations":       "org-policy",
		"Maximum number of keys on service account reached":                "key-limit",
		"dial tcp: lookup storage.googleapis.com: no such host":            "network",
		"Request had insufficient authentication scopes":                   "scopes",
		"googleapi: Error 403: Cloud Storage API has not been used":        "api-off",
		"Billing account for project is disabled: billing must be enabled": "billing-closed",
		"The caller does not have permission":                              "permission",
		"You have reached the limit of projects for this account":          "quota",
		"Quota exceeded for quota metric x per minute":                     "rate-limit",
		// a wrong PC clock: the key's token, and Go's or Python's TLS certificate check
		"invalid_grant: Invalid JWT: Token must be a short-lived token (60 minutes) and in a reasonable timeframe": "clock",
		"tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time":       "clock",
	}
	if ProblemByKey("no-browser") == nil || !strings.Contains(ProblemByKey("no-browser").Fix, "AAM Cloud values.txt") {
		t.Error("no-browser must say to move the key file and AAM Cloud values.txt")
	}
	if !IsClockError("x509: certificate has expired or is not yet valid") || IsClockError("connection refused") {
		t.Error("IsClockError")
	}
	for text, key := range cases {
		if p := Classify(errors.New(text)); p == nil || p.Key != key {
			t.Errorf("%q -> %v, want %s", text, p, key)
		}
	}
	if Classify(errors.New("something new")) != nil || Classify(nil) != nil {
		t.Error("unknown must be nil")
	}
	if !strings.Contains(ProblemTable(true), "<tr>") || !strings.Contains(ProblemTable(false), "|---|") {
		t.Error("table output")
	}
}
