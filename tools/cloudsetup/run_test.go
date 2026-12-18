package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeCloud struct {
	projects          map[string]bool
	billing           map[string]string
	services          []string
	buckets           map[string]bool
	sas               map[string]bool
	bindings          map[string]bool
	keys              int
	keyErr            error
	deleteKeyErr      error
	deletedKeys       []string
	failOn            string // method name that fails
	failN             int    // how many times it fails before working
	calls             []string
	bucketSettingsSet int
	liens             map[string]bool
	lienErr           error
}

func newFake() *fakeCloud {
	return &fakeCloud{projects: map[string]bool{}, billing: map[string]string{}, buckets: map[string]bool{}, sas: map[string]bool{}, bindings: map[string]bool{}}
}

func (f *fakeCloud) hit(m string) error {
	f.calls = append(f.calls, m)
	if f.failOn == m && f.failN != 0 {
		if f.failN > 0 {
			f.failN--
		}
		return errors.New("boom " + m)
	}
	return nil
}
func (f *fakeCloud) ListProjects(context.Context) ([]ProjectInfo, error) { return nil, nil }
func (f *fakeCloud) ListBillingAccounts(context.Context) ([]BillingAccount, error) {
	return nil, nil
}
func (f *fakeCloud) ListClosedBillingAccounts(context.Context) ([]BillingAccount, error) {
	return nil, nil
}
func (f *fakeCloud) BucketAvailable(context.Context, string) (Availability, error) {
	return BucketFree, nil
}
func (f *fakeCloud) ProjectExists(_ context.Context, id string) (bool, error) {
	return f.projects[id], f.hit("ProjectExists")
}
func (f *fakeCloud) CreateProject(_ context.Context, id, n string) error {
	if err := f.hit("CreateProject"); err != nil {
		return err
	}
	f.projects[id] = true
	return nil
}
func (f *fakeCloud) ProjectBilling(_ context.Context, p string) (string, error) {
	return f.billing[p], f.hit("ProjectBilling")
}
func (f *fakeCloud) LinkBilling(_ context.Context, p, a string) error {
	if err := f.hit("LinkBilling"); err != nil {
		return err
	}
	f.billing[p] = a
	return nil
}
func (f *fakeCloud) EnableServices(_ context.Context, p string, s []string) error {
	if err := f.hit("EnableServices"); err != nil {
		return err
	}
	f.services = s
	return nil
}
func (f *fakeCloud) EnsureBucket(_ context.Context, p string, s BucketSpec) (bool, error) {
	if err := f.hit("EnsureBucket"); err != nil {
		return false, err
	}
	f.bucketSettingsSet++
	c := !f.buckets[s.Name]
	f.buckets[s.Name] = true
	return c, nil
}
func (f *fakeCloud) EnsureServiceAccount(_ context.Context, p, n, d string) (string, bool, error) {
	if err := f.hit("EnsureServiceAccount"); err != nil {
		return "", false, err
	}
	e := SAEmail(n, p)
	c := !f.sas[e]
	f.sas[e] = true
	return e, c, nil
}
func (f *fakeCloud) GrantBucketRole(_ context.Context, b, m, r string) (bool, error) {
	if err := f.hit("GrantBucketRole"); err != nil {
		return false, err
	}
	if r != RoleObjectAdmin {
		return false, errors.New("wrong role")
	}
	k := b + "|" + m + "|" + r
	c := !f.bindings[k]
	f.bindings[k] = true
	return c, nil
}
func (f *fakeCloud) CreateKey(_ context.Context, e string) ([]byte, error) {
	f.calls = append(f.calls, "CreateKey")
	if f.keyErr != nil {
		return nil, f.keyErr
	}
	f.keys++
	return []byte(fmt.Sprintf(`{"private_key_id":"kid-%d","private_key":"SECRET-KEY-%d"}`, f.keys, f.keys)), nil
}

func (f *fakeCloud) EnsureLien(_ context.Context, p string) (bool, error) {
	f.calls = append(f.calls, "EnsureLien")
	if f.lienErr != nil {
		return false, f.lienErr
	}
	if f.liens == nil {
		f.liens = map[string]bool{}
	}
	c := !f.liens[p]
	f.liens[p] = true
	return c, nil
}

func (f *fakeCloud) DeleteKey(_ context.Context, e, id string) error {
	f.calls = append(f.calls, "DeleteKey")
	if f.deleteKeyErr != nil {
		return f.deleteKeyErr
	}
	f.deletedKeys = append(f.deletedKeys, e+"/"+id)
	return nil
}

type fakeStore struct {
	objs      map[string][]byte
	listFails int
	writeErr  error
	deleted   int
}

func (s *fakeStore) List(context.Context) error {
	if s.listFails > 0 {
		s.listFails--
		return errors.New("403 not yet")
	}
	return nil
}
func (s *fakeStore) Write(_ context.Context, n string, d []byte) (int64, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	s.objs[n] = d
	return 7, nil
}
func (s *fakeStore) Read(_ context.Context, n string) ([]byte, error) { return s.objs[n], nil }
func (s *fakeStore) Delete(_ context.Context, n string, g int64) error {
	delete(s.objs, n)
	s.deleted++
	return nil
}

type harness struct {
	f      *fakeCloud
	store  *fakeStore
	out    *bytes.Buffer
	files  map[string][]byte
	r      *Runner
	opened []string
}

func newHarness() *harness {
	h := &harness{f: newFake(), store: &fakeStore{objs: map[string][]byte{}}, out: &bytes.Buffer{}, files: map[string][]byte{}}
	h.r = &Runner{
		Cloud: h.f,
		Store: func(_ context.Context, key []byte, _, b, p string) (ObjectStore, error) {
			h.opened = append(h.opened, string(key))
			return h.store, nil
		},
		Write: func(p string, d []byte) error { h.files[p] = d; return nil },
		Out:   h.out, Sleep: func(time.Duration) {}, Retries: 3, Delay: time.Second,
		Now: func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) },
	}
	return h
}

func testPlan() Plan {
	return Plan{Firm: "Sole Copy", ProjectID: "sole-copy-aam-abc123", ProjectName: "AAM Backup Sole Copy", NewProject: true,
		BillingName: "billingAccounts/AAA-BBB", BillingDesc: "Main (AAA-BBB)", Bucket: "sole-copy-aam-backup-abc123",
		Location: "asia-south1", Ret: DefaultRetention(), SAName: "aam-backup", KeyPath: `C:\k\sole-copy-aam-key.json`}
}

func TestRunHappyPath(t *testing.T) {
	h := newHarness()
	res := h.r.Run(context.Background(), testPlan())
	if !res.OK || res.Failure != "" {
		t.Fatalf("not ok: %+v\n%s", res, h.out)
	}
	want := []string{"Project", "Billing", "Services (storage, iam)", "Cloud storage", "Service account", "Role on the cloud storage only", "Key file", "Check with the new key", "Delete protection"}
	if len(res.Steps) != len(want) {
		t.Fatalf("steps %v", res.Steps)
	}
	for i, s := range res.Steps {
		if s.Name != want[i] || !s.Passed {
			t.Errorf("step %d: %+v", i, s)
		}
	}
	if len(h.files) != 1 || h.store.deleted != 1 || len(h.store.objs) != 0 {
		t.Errorf("key file or test object wrong: files=%d deleted=%d left=%d", len(h.files), h.store.deleted, len(h.store.objs))
	}
	if !strings.Contains(h.out.String(), "list: Passed") || !strings.Contains(h.out.String(), "delete: Passed") {
		t.Errorf("check results missing:\n%s", h.out)
	}
	// Role only on the cloud storage.
	for k := range h.f.bindings {
		if !strings.HasPrefix(k, "sole-copy-aam-backup-abc123|serviceAccount:aam-backup@") {
			t.Errorf("binding %q", k)
		}
	}
	// The check used the new key.
	if len(h.opened) == 0 || !strings.Contains(h.opened[0], "SECRET-KEY-1") {
		t.Error("check did not use the new key")
	}
	// Order.
	order := strings.Join(h.f.calls, ",")
	if !strings.HasPrefix(order, "ProjectExists,CreateProject,ProjectBilling,LinkBilling,ProjectBilling,EnableServices,EnsureBucket,EnsureServiceAccount,GrantBucketRole,CreateKey") {
		t.Errorf("order: %s", order)
	}
}

func TestRunNeverPrintsKey(t *testing.T) {
	h := newHarness()
	res := h.r.Run(context.Background(), testPlan())
	if strings.Contains(h.out.String(), "SECRET-KEY") || strings.Contains(SummaryText(testPlan(), res, time.Now()), "SECRET-KEY") {
		t.Error("key material in output or summary")
	}
}

func TestRunIdempotent(t *testing.T) {
	h := newHarness()
	p := testPlan()
	if r := h.r.Run(context.Background(), p); !r.OK {
		t.Fatal("first run failed")
	}
	h.out.Reset()
	r2 := h.r.Run(context.Background(), p)
	if !r2.OK {
		t.Fatalf("re-run failed:\n%s", h.out)
	}
	if len(h.f.projects) != 1 || len(h.f.buckets) != 1 || len(h.f.sas) != 1 || len(h.f.bindings) != 1 {
		t.Errorf("duplicates: %d %d %d %d", len(h.f.projects), len(h.f.buckets), len(h.f.sas), len(h.f.bindings))
	}
	o := h.out.String()
	for _, s := range []string{"using sole-copy-aam-abc123", "already linked", "existed; settings checked", "already granted", "was already set"} {
		if !strings.Contains(o, s) {
			t.Errorf("re-run output lacks %q:\n%s", s, o)
		}
	}
	if h.f.keys != 2 {
		t.Errorf("a new key is made on every run, got %d", h.f.keys)
	}
}

func TestRunExistingProject(t *testing.T) {
	h := newHarness()
	p := testPlan()
	p.NewProject = false
	h.f.projects[p.ProjectID] = true
	if r := h.r.Run(context.Background(), p); !r.OK {
		t.Fatalf("failed:\n%s", h.out)
	}
	for _, c := range h.f.calls {
		if c == "CreateProject" {
			t.Error("created a project that exists")
		}
	}
}

func TestRunMissingExistingProjectFails(t *testing.T) {
	h := newHarness()
	p := testPlan()
	p.NewProject = false
	r := h.r.Run(context.Background(), p)
	if r.OK || len(r.Steps) != 1 || r.Failure == "" {
		t.Errorf("%+v", r)
	}
}

func TestRunStopsAtFirstFailureAndExplains(t *testing.T) {
	for _, m := range []string{"CreateProject", "LinkBilling", "EnableServices", "EnsureBucket", "EnsureServiceAccount", "GrantBucketRole"} {
		h := newHarness()
		h.f.failOn, h.f.failN = m, -1
		r := h.r.Run(context.Background(), testPlan())
		if r.OK || r.Failure == "" {
			t.Errorf("%s: should fail with an explanation: %+v", m, r)
		}
		last := r.Steps[len(r.Steps)-1]
		if last.Passed {
			t.Errorf("%s: last step passed", m)
		}
		if len(h.files) != 0 {
			t.Errorf("%s: key file written after failure", m)
		}
		if h.f.keys != 0 {
			t.Errorf("%s: key made after failure", m)
		}
	}
}

func TestRunRetriesTransientFailures(t *testing.T) {
	h := newHarness()
	h.f.failOn, h.f.failN = "EnsureBucket", 2
	if r := h.r.Run(context.Background(), testPlan()); !r.OK {
		t.Fatalf("should pass after retries:\n%s", h.out)
	}
}

func TestKeyBlockedByOrgPolicy(t *testing.T) {
	h := newHarness()
	h.f.keyErr = errors.New("googleapi: Error 400: Key creation is not allowed on this service account., failedPrecondition (constraints/iam.disableServiceAccountKeyCreation)")
	r := h.r.Run(context.Background(), testPlan())
	if r.OK || r.KeySaved {
		t.Fatal("should fail without a key")
	}
	if !strings.Contains(r.Failure, "iam.disableServiceAccountKeyCreation") || !strings.Contains(r.Failure, "Organization Policy Administrator") {
		t.Errorf("explanation: %s", r.Failure)
	}
	if !strings.Contains(r.Failure, h.f.calls[0]) && !strings.Contains(r.Failure, testPlan().Bucket) {
		t.Error("explanation should say what stays")
	}
	if len(h.files) != 0 {
		t.Error("file written")
	}
	// Everything before the key is done and kept.
	if len(h.f.buckets) != 1 || len(h.f.sas) != 1 || len(h.f.bindings) != 1 {
		t.Error("earlier work missing")
	}
	sum := SummaryText(testPlan(), r, time.Now())
	if !strings.Contains(sum, "NOT READY") {
		t.Error("summary should say not ready")
	}
}

func TestKeyFileWriteFailure(t *testing.T) {
	h := newHarness()
	h.r.Write = func(string, []byte) error { return errors.New("disk full") }
	r := h.r.Run(context.Background(), testPlan())
	if r.OK || !strings.Contains(h.out.String(), "disk full") {
		t.Errorf("%+v", r)
	}
}

func TestCheckWaitsForNewKey(t *testing.T) {
	h := newHarness()
	h.store.listFails = 2
	if r := h.r.Run(context.Background(), testPlan()); !r.OK {
		t.Fatalf("should pass after waiting:\n%s", h.out)
	}
}

func TestCheckFailureReported(t *testing.T) {
	h := newHarness()
	h.store.writeErr = errors.New("403 forbidden")
	r := h.r.Run(context.Background(), testPlan())
	if r.OK || !strings.Contains(h.out.String(), "write: 403 forbidden") {
		t.Errorf("%+v\n%s", r, h.out)
	}
	if !strings.Contains(r.Failure, "Do not install") {
		t.Error("should tell the person not to install")
	}
	if !r.KeySaved {
		t.Error("key was saved before the check")
	}
}

func TestCheckUsesPrefix(t *testing.T) {
	h := newHarness()
	p := testPlan()
	p.Prefix = "aam/main"
	var seen string
	h.r.Store = func(context.Context, []byte, string, string, string) (ObjectStore, error) {
		return &nameStore{h.store, &seen}, nil
	}
	if r := h.r.Run(context.Background(), p); !r.OK {
		t.Fatal(h.out.String())
	}
	if !strings.HasPrefix(seen, "aam/main/aam-cloudsetup-test-") {
		t.Errorf("object name %q", seen)
	}
}

type nameStore struct {
	*fakeStore
	seen *string
}

func (n *nameStore) Write(c context.Context, name string, d []byte) (int64, error) {
	*n.seen = name
	return n.fakeStore.Write(c, name, d)
}

func TestSummaryHasInstallerValues(t *testing.T) {
	p := testPlan()
	p.Prefix = "main"
	s := SummaryText(p, Result{OK: true}, time.Now())
	for _, w := range []string{p.Bucket, "main", p.KeyPath, "READY", "Cloud Storage Name"} {
		if !strings.Contains(s, w) {
			t.Errorf("summary lacks %q", w)
		}
	}
	p.Prefix = ""
	if !strings.Contains(SummaryText(p, Result{OK: true}, time.Now()), "(leave empty)") {
		t.Error("empty folder not explained")
	}
}

func TestPlanLines(t *testing.T) {
	l := strings.Join(PlanLines(testPlan()), "\n")
	for _, w := range []string{"AAM Backup Sole Copy", "roles/storage.objectAdmin", "versioning on", "soft delete off", "Coldline after 1 day", "keep 2 newer", "92 days", "365 days", "7 days", "no role on the project"} {
		if !strings.Contains(l, w) {
			t.Errorf("plan lacks %q:\n%s", w, l)
		}
	}
}

func TestIsKeyCreationBlocked(t *testing.T) {
	if !IsKeyCreationBlocked(errors.New("constraints/iam.disableServiceAccountKeyCreation")) || IsKeyCreationBlocked(errors.New("quota")) || IsKeyCreationBlocked(nil) {
		t.Error("detection wrong")
	}
}

// ---- questions ----

func scripted(input string) (*Prompter, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &Prompter{In: bufio.NewReader(strings.NewReader(input)), Out: out}, out
}

func TestGatherPlanAllDefaults(t *testing.T) {
	p, _ := scripted("Sole Copy\n" + strings.Repeat("\n", 20))
	pl, err := GatherPlan(context.Background(), p, nil, Defaults{OutDir: `C:\Users\x\Desktop`, Suffix: "abc123"})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Location != "asia-south1" || pl.Prefix != "" || pl.SAName != "aam-backup" || pl.Ret != DefaultRetention() {
		t.Errorf("%+v", pl)
	}
	if pl.Bucket != "sole-copy-aam-backup-abc123" || pl.ProjectName != "AAM Backup Sole Copy" || !pl.NewProject {
		t.Errorf("%+v", pl)
	}
	if !strings.HasSuffix(pl.KeyPath, "sole-copy-aam-key.json") || !strings.HasSuffix(pl.SummaryPath, "sole-copy-aam-setup-summary.txt") {
		t.Errorf("%q %q", pl.KeyPath, pl.SummaryPath)
	}
}

func TestGatherPlanRejectsBadThenAccepts(t *testing.T) {
	// firm empty -> asked again; bad bucket then good; bad prefix then empty.
	in := "\nSole Copy\n\n\n" + // firm (empty, good), project id default, location default
		"Bad_Name!\nmy-bucket-1\n" + // bucket
		"/bad\n\n" // prefix
	p, out := scripted(in + strings.Repeat("\n", 20))
	pl, err := GatherPlan(context.Background(), p, nil, Defaults{Suffix: "abc123"})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Bucket != "my-bucket-1" || pl.Prefix != "" {
		t.Errorf("%+v\n%s", pl, out)
	}
	if !strings.Contains(out.String(), "The firm name is empty.") || !strings.Contains(out.String(), "A cloud storage name can only have") {
		t.Errorf("no validation messages:\n%s", out)
	}
}

func TestGatherPlanEOF(t *testing.T) {
	p, _ := scripted("")
	if _, err := GatherPlan(context.Background(), p, nil, Defaults{}); err == nil {
		t.Error("expected error")
	}
}

type listCloud struct {
	fakeCloud
	projects []ProjectInfo
	accts    []BillingAccount
	taken    map[string]bool
}

func (l *listCloud) ListProjects(context.Context) ([]ProjectInfo, error) { return l.projects, nil }
func (l *listCloud) ListBillingAccounts(context.Context) ([]BillingAccount, error) {
	return l.accts, nil
}
func (l *listCloud) BucketAvailable(_ context.Context, n string) (Availability, error) {
	if l.taken[n] {
		return BucketTaken, nil
	}
	return BucketFree, nil
}

func TestGatherPlanNoBillingStops(t *testing.T) {
	p, _ := scripted("Sole Copy\n\n\n")
	_, err := GatherPlan(context.Background(), p, &listCloud{fakeCloud: *newFake()}, Defaults{})
	if err == nil || !strings.Contains(err.Error(), "console.cloud.google.com/billing") {
		t.Errorf("err: %v", err)
	}
}

func TestGatherPlanPicksExistingProjectAndBilling(t *testing.T) {
	lc := &listCloud{fakeCloud: *newFake(),
		projects: []ProjectInfo{{"proj-one-123", "One"}, {"proj-two-456", "Two"}},
		accts:    []BillingAccount{{"billingAccounts/A-B-C", "Acct A"}, {"billingAccounts/D-E-F", "Acct D"}},
		taken:    map[string]bool{"sole-copy-aam-backup-abc123": true}}
	// firm, project 3 (Two), billing 2 (Acct D), location default, bucket default (taken) then my-free-bucket, rest default
	p, out := scripted("Sole Copy\n3\n2\n\nsole-copy-aam-backup-abc123\nmy-free-bucket\n" + strings.Repeat("\n", 20))
	pl, err := GatherPlan(context.Background(), p, lc, Defaults{Suffix: "abc123"})
	if err != nil {
		t.Fatal(err)
	}
	if pl.NewProject || pl.ProjectID != "proj-two-456" || pl.BillingName != "billingAccounts/D-E-F" || pl.Bucket != "my-free-bucket" {
		t.Errorf("%+v\n%s", pl, out)
	}
	if !strings.Contains(out.String(), "used by someone else") {
		t.Error("taken name not reported")
	}
}

func TestYesTakesDefaults(t *testing.T) {
	p, _ := scripted("")
	p.Yes = true
	pl, err := GatherPlan(context.Background(), p, nil, Defaults{Firm: "Sole Copy", Suffix: "abc123"})
	if err != nil || pl.Bucket == "" {
		t.Fatalf("%v %+v", err, pl)
	}
}

func TestLienFailureIsOnlyAWarning(t *testing.T) {
	h := newHarness()
	h.f.lienErr = errors.New("HTTPError 403: Permission denied on resource project")
	res := h.r.Run(context.Background(), testPlan())
	if !res.OK {
		t.Fatalf("a missing delete protection must not make NOT READY:\n%s", h.out)
	}
	last := res.Steps[len(res.Steps)-1]
	if last.Name != "Delete protection" || last.Passed || !strings.Contains(h.out.String(), "Check and repair") {
		t.Errorf("%+v\n%s", last, h.out)
	}
}
