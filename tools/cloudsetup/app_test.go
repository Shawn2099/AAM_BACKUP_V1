package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests run the menu actions against the FAKE gcloud (fakegcloud_test.go): the real exec layer, the real
// environment, the real log; only gcloud itself is fake.

const (
	tFirm    = "Sole Copy"
	tProject = "sole-copy-aam-abc123"
	tBucket  = "sole-copy-aam-backup-abc123"
	tSA      = "aam-backup@sole-copy-aam-abc123.iam.gserviceaccount.com"
)

type appH struct {
	f   *fakeG
	app *App
	out *bytes.Buffer
	dir string
}

func newApp(t *testing.T, input string) *appH {
	t.Helper()
	f := newFakeG(t)
	f.signIn()
	out := &bytes.Buffer{}
	pr, _ := scripted(input)
	pr.Out = out
	dir := t.TempDir()
	a := &App{Pr: pr, Out: out, C: f.cloud(), Account: "client.owner@gmail.com", OutDir: dir,
		Now: func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }, Sleep: func(time.Duration) {},
		Store: NewKeyStore(f.G), Write: func(p string, d []byte) error { return os.WriteFile(p, d, 0o600) },
		Retries: 2, Delay: time.Millisecond, NoMail: true, Firm: tFirm, Suffix: "abc123"}
	a.Guide = &Guide{Pr: pr, Out: out}
	return &appH{f: f, app: a, out: out, dir: dir}
}

// setupDone makes the client as option 1 does, with -yes answers.
func (h *appH) setupDone(t *testing.T) {
	t.Helper()
	h.app.Pr.Yes = true
	if !h.app.Setup(context.Background()) {
		t.Fatalf("setup failed:\n%s\n%s", h.out, h.f.log)
	}
	h.app.Pr.Yes = false
}

func countPrefix(cmds []string, prefix string) int {
	n := 0
	for _, c := range cmds {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func findCmd(t *testing.T, cmds []string, prefix string) string {
	t.Helper()
	for _, c := range cmds {
		if strings.HasPrefix(c, prefix) {
			return c
		}
	}
	t.Fatalf("no command %q in:\n%s", prefix, strings.Join(cmds, "\n"))
	return ""
}

func TestSetupIssuesTheRightGcloudCommands(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	cmds := h.f.cmds()
	want := map[string][]string{
		"projects create " + tProject:                                         {"--name=AAM Backup Sole Copy", "--labels=aam=backup"},
		"billing projects link " + tProject:                                   {"--billing-account=AAAAAA-BBBBBB-CCCCCC"},
		"services enable":                                                     {"storage.googleapis.com", "iam.googleapis.com", "--project=" + tProject},
		"storage buckets create gs://" + tBucket:                              {"--project=" + tProject, "--location=asia-south1", "--default-storage-class=STANDARD", "--uniform-bucket-level-access", "--public-access-prevention", "--soft-delete-duration=0", "--lifecycle-file=", "--labels=aam=backup"},
		"storage buckets update gs://" + tBucket:                              {"--versioning", "--lifecycle-file=", "--soft-delete-duration=0", "--uniform-bucket-level-access", "--public-access-prevention", "--update-labels=aam=backup"},
		"iam service-accounts create aam-backup":                              {"--display-name=AAM Backup", "--project=" + tProject},
		"storage buckets add-iam-policy-binding gs://" + tBucket:              {"--member=serviceAccount:" + tSA, "--role=roles/storage.objectAdmin"},
		"iam service-accounts keys create - ":                                 {"--iam-account=" + tSA, "--key-file-type=json"},
		"storage objects list gs://" + tBucket:                                {"--limit=1"},
		"storage cp ":                                                         {"gs://" + tBucket + "/aam-cloudsetup-test-"},
		"storage cat gs://" + tBucket + "/aam-cloudsetup-test-":               {},
		"storage rm --all-versions gs://" + tBucket + "/aam-cloudsetup-test-": {},
	}
	for prefix, flags := range want {
		c := findCmd(t, cmds, prefix)
		for _, fl := range flags {
			if !strings.Contains(c, fl) {
				t.Errorf("%q lacks %q", c, fl)
			}
		}
	}
	// No role on the project: no project IAM command at all.
	for _, c := range cmds {
		if strings.HasPrefix(c, "projects add-iam-policy-binding") || strings.HasPrefix(c, "projects set-iam-policy") {
			t.Errorf("a project role was set: %s", c)
		}
	}
	// The key check runs with the key file, not with the sign-in.
	for _, c := range h.f.calls() {
		j := strings.Join(c.Args, " ")
		if strings.HasPrefix(j, "storage cp") || strings.HasPrefix(j, "storage objects list") || strings.HasPrefix(j, "storage cat") || strings.HasPrefix(j, "storage rm") {
			if !strings.HasSuffix(c.Env["CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE"], "sole-copy-aam-key.json") {
				t.Errorf("%s ran without the key file: %v", j, c.Env)
			}
		} else if c.Env["CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE"] != "" {
			t.Errorf("%s ran with the key file", j)
		}
	}
	st := h.f.state()
	b := st.Buckets[tBucket]
	if b == nil || !b.Versioning || b.SoftDelete != "0" || !b.UBLA || !b.PAP || !SameRules(b.Rules, BuildLifecycle(DefaultRetention())) || b.Location != "asia-south1" {
		t.Errorf("cloud storage settings: %+v", b)
	}
	if len(b.Objects) != 0 {
		t.Errorf("the test file was left: %v", b.Objects)
	}
	// Delete protection: one lien, on the project number, with the token from gcloud.
	if len(h.f.lien.liens) != 1 || h.f.lien.liens[0].Parent != "projects/"+st.Projects[tProject].Number || h.f.lien.liens[0].Restrictions[0] != "resourcemanager.projects.delete" {
		t.Errorf("liens: %+v", h.f.lien.liens)
	}
	if h.f.lien.auth[0] != "Bearer ya29.FAKE-ACCESS-TOKEN-0123456789abcdef" {
		t.Errorf("auth %q", h.f.lien.auth[0])
	}
	// Files: the key (secret), the values file with the installer labels, the summary.
	key, err := os.ReadFile(filepath.Join(h.dir, "sole-copy-aam-key.json"))
	if err != nil || !strings.Contains(string(key), "FAKESECRETKEYMATERIAL") {
		t.Fatalf("key file: %v", err)
	}
	vals, err := os.ReadFile(filepath.Join(h.dir, CloudValuesFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"Firm Name: Sole Copy\r\n", "Cloud Storage Name: " + tBucket + "\r\n", "Folder In The Cloud Storage: \r\n", "Cloud Key File: sole-copy-aam-key.json\r\n"} {
		if !strings.Contains(string(vals), l) {
			t.Errorf("values file lacks %q:\n%s", l, vals)
		}
	}
	if !strings.Contains(h.out.String(), "READY.") {
		t.Errorf("output:\n%s", h.out)
	}
}

func TestSetupRerunIsIdempotent(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	h.f.resetCalls()
	h.out.Reset()
	h.setupDone(t)
	cmds := h.f.cmds()
	for _, p := range []string{"projects create", "billing projects link", "storage buckets create", "iam service-accounts create", "storage buckets add-iam-policy-binding"} {
		if n := countPrefix(cmds, p); n != 0 {
			t.Errorf("re-run did %q %d time(s)", p, n)
		}
	}
	if n := countPrefix(cmds, "storage buckets update"); n != 1 {
		t.Errorf("re-run should set the settings again once, got %d", n)
	}
	if len(h.f.lien.liens) != 1 {
		t.Errorf("re-run made another lien: %d", len(h.f.lien.liens))
	}
	if n := len(h.f.state().Keys[tSA]); n != 2 {
		t.Errorf("a re-run makes one new key (as before), keys: %d", n)
	}
	for _, w := range []string{"using " + tProject, "already linked", "existed; settings checked", "already granted", "was already set"} {
		if !strings.Contains(h.out.String(), w) {
			t.Errorf("re-run output lacks %q", w)
		}
	}
}

func TestEnvironmentIsIsolated(t *testing.T) {
	t.Setenv("PYTHONHOME", `C:\evil`)
	t.Setenv("PYTHONPATH", `C:\evil`)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", `C:\evil.json`)
	t.Setenv("CLOUDSDK_CORE_PROJECT", "someone-else")
	t.Setenv("CLOUDSDK_CONFIG", `C:\Users\x\AppData\Roaming\gcloud`)
	h := newApp(t, "")
	if _, err := h.app.C.ListProjects(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := h.f.calls()[0]
	for _, k := range []string{"PYTHONHOME", "PYTHONPATH", "GOOGLE_APPLICATION_CREDENTIALS", "CLOUDSDK_CORE_PROJECT"} {
		if _, ok := c.Env[k]; ok {
			t.Errorf("%s reached gcloud", k)
		}
	}
	want := map[string]string{"CLOUDSDK_CONFIG": h.f.G.Config, "CLOUDSDK_CORE_DISABLE_PROMPTS": "1", "CLOUDSDK_CORE_DISABLE_USAGE_REPORTING": "true",
		"CLOUDSDK_SURVEY_DISABLE_PROMPTS": "true", "CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK": "true",
		"TEMP": filepath.Join(h.f.G.Config, "tmp"), "PYTHONPYCACHEPREFIX": filepath.Join(h.f.G.Config, "pycache")}
	for k, v := range want {
		if c.Env[k] != v {
			t.Errorf("%s = %q, want %q", k, c.Env[k], v)
		}
	}
}

func TestErrorsMapToProblems(t *testing.T) {
	cases := []struct {
		match, stderr, key string
		do                 func(*GcloudCloud) error
	}{
		{"projects list", "ERROR: (gcloud.projects.list) FAILED_PRECONDITION: Callers must accept Terms of Service", "tos",
			func(c *GcloudCloud) error { _, err := c.ListProjects(context.Background()); return err }},
		{"billing projects link", "ERROR: (gcloud.billing.projects.link) User [a@b.c] does not have permission to access billing account [X]: The caller does not have permission. Required: billing.resourceAssociations.create", "billing-role",
			func(c *GcloudCloud) error { return c.LinkBilling(context.Background(), "p", "billingAccounts/X") }},
		{"services enable", "ERROR: (gcloud.services.enable) FAILED_PRECONDITION: Billing account for project '1' is not found. Billing must be enabled for activation of service(s)", "billing-closed",
			func(c *GcloudCloud) error { return c.EnableServices(context.Background(), "p", RequiredServices) }},
		{"storage buckets create", "ERROR: (gcloud.storage.buckets.create) HTTPError 403: Cloud Storage JSON API has not been used in project 1 before or it is disabled. Enable it by visiting https://console.developers.google.com/apis", "api-off",
			func(c *GcloudCloud) error {
				_, err := c.EnsureBucket(context.Background(), "p", BucketSpec{"b-aam-backup-x", "asia-south1", DefaultRetention()})
				return err
			}},
		{"keys create", "ERROR: (gcloud.iam.service-accounts.keys.create) FAILED_PRECONDITION: Key creation is not allowed on this service account. constraints/iam.disableServiceAccountKeyCreation", "key-blocked",
			func(c *GcloudCloud) error { _, err := c.CreateKey(context.Background(), tSA); return err }},
		{"keys create", "ERROR: (gcloud.iam.service-accounts.keys.create) FAILED_PRECONDITION: Precondition check failed. The maximum number of keys has been reached", "key-limit",
			func(c *GcloudCloud) error { _, err := c.CreateKey(context.Background(), tSA); return err }},
		{"projects list", "ERROR: (gcloud.projects.list) There was a problem refreshing your current auth tokens: ('invalid_grant: Token has been expired or revoked.')", "signin-expired",
			func(c *GcloudCloud) error { _, err := c.ListProjects(context.Background()); return err }},
		// A wrong PC clock: Google refuses the key's token. The fix is the clock, not "sign out and run again".
		{"projects list", "ERROR: (gcloud.projects.list) There was a problem refreshing your current auth tokens: ('invalid_grant: Invalid JWT: Token must be a short-lived token (60 minutes) and in a reasonable timeframe. Check your iat and exp values in the JWT claim.', {'error': 'invalid_grant'})", "clock",
			func(c *GcloudCloud) error { _, err := c.ListProjects(context.Background()); return err }},
		{"projects list", "ERROR: gcloud crashed (SSLError): HTTPSConnectionPool(host='oauth2.googleapis.com', port=443): Max retries exceeded (Caused by SSLError(SSLCertVerificationError(1, '[SSL: CERTIFICATE_VERIFY_FAILED] certificate verify failed: certificate is not yet valid (_ssl.c:1032)')))", "clock",
			func(c *GcloudCloud) error { _, err := c.ListProjects(context.Background()); return err }},
		{"projects list", "ERROR: gcloud crashed (ConnectionError): HTTPSConnectionPool(host='cloudresourcemanager.googleapis.com', port=443): Max retries exceeded (Caused by NewConnectionError: [Errno 11001] getaddrinfo failed / no such host)", "network",
			func(c *GcloudCloud) error { _, err := c.ListProjects(context.Background()); return err }},
		{"projects list", "ERROR: (gcloud.projects.list) RESOURCE_EXHAUSTED: Quota exceeded: rateLimitExceeded", "rate-limit",
			func(c *GcloudCloud) error { _, err := c.ListProjects(context.Background()); return err }},
	}
	for _, tc := range cases {
		f := newFakeG(t)
		f.signIn()
		f.setState(func(s *fState) {
			s.SAs = map[string]bool{tSA: true}
			s.Projects = map[string]*fProj{"p": {Number: "1", Services: []string{"storage.googleapis.com"}}}
		})
		f.failOn(tc.match, tc.stderr, -1)
		err := tc.do(f.cloud())
		if err == nil {
			t.Errorf("%s: no error", tc.key)
			continue
		}
		p := Classify(err)
		if tc.key == "key-blocked" {
			if err != ErrKeyBlocked {
				t.Errorf("key-blocked: %v", err)
			}
			continue
		}
		if p == nil || p.Key != tc.key {
			t.Errorf("%s: classified as %v (%v)", tc.key, p, err)
		}
	}
}

func TestNamesTakenMapToRename(t *testing.T) {
	f := newFakeG(t)
	f.signIn()
	f.setState(func(s *fState) {
		s.Projects = map[string]*fProj{"taken-proj-123": {Number: "9"}, "p": {Number: "1", Services: []string{"storage.googleapis.com"}}}
		s.Foreign = []string{"someone-elses-bucket"}
	})
	c := f.cloud()
	if p := Classify(c.CreateProject(context.Background(), "taken-proj-123", "x")); p == nil || p.Key != "project-taken" {
		t.Errorf("project: %v", p)
	}
	_, err := c.EnsureBucket(context.Background(), "p", BucketSpec{"someone-elses-bucket", "asia-south1", DefaultRetention()})
	if p := Classify(err); p == nil || p.Key != "bucket-taken" {
		t.Errorf("bucket: %v %v", p, err)
	}
	if a, err := c.BucketAvailable(context.Background(), "someone-elses-bucket"); a != BucketTaken || err != nil {
		t.Errorf("available: %v %v", a, err)
	}
	if a, err := c.BucketAvailable(context.Background(), "free-name-1"); a != BucketFree || err != nil {
		t.Errorf("free: %v %v", a, err)
	}
	// The command line never decides the problem: a project ID with "unavailable" in it is not a network problem.
	if p := Classify(&GcloudError{Cmd: "gcloud projects describe unavailable-aam-1", Stderr: "ERROR: something odd"}); p != nil {
		t.Errorf("classified by the command line: %v", p.Key)
	}
}

func TestNoSecretReachesTheLogOrScreen(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	// a new key and the lien API (access token) once more
	h.app.Pr, _ = scripted("yes\n")
	h.app.Pr.Out = h.out
	h.app.NewKey(context.Background(), Target{tProject, tBucket}, tSA)
	if _, err := h.app.C.Lien.Protected(context.Background(), tProject); err != nil {
		t.Fatal(err)
	}
	h.f.failOn("projects list", "ERROR: token ya29.LEAKED-TOKEN-xyz and refresh 1//0gLEAKEDREFRESHTOKEN and -----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----", 1)
	_, _ = h.app.C.ListProjects(context.Background())
	all := h.f.log.String() + h.out.String()
	for _, s := range []string{"FAKESECRETKEYMATERIAL", "ya29.", "1//0g", "BEGIN PRIVATE KEY", "LEAKED"} {
		if strings.Contains(all, s) {
			t.Errorf("secret %q in the log or on the screen", s)
		}
	}
	for _, s := range []string{"OK     gcloud iam service-accounts keys create - --iam-account=" + tSA, "OK     gcloud auth print-access-token", "Resource Manager API, token from gcloud", "FAILED gcloud projects list"} {
		if !strings.Contains(h.f.log.String(), s) {
			t.Errorf("log lacks %q:\n%s", s, h.f.log)
		}
	}
}

func TestSessionCleanupAlwaysRevokesAndDeletes(t *testing.T) {
	for _, mode := range []string{"normal", "after an error", "login failed"} {
		t.Run(mode, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMP", tmp)
			t.Setenv("TEMP", tmp)
			f := newFakeG(t)
			s, err := NewSession(f.dir, f.G.Log)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(s.Dir, filepath.Join(tmp, SessionPrefix)) {
				t.Fatalf("config folder %s not in the temp folder", s.Dir)
			}
			s.G.Exe, s.G.Prefix, s.G.ExtraEnv = f.G.Exe, nil, f.G.ExtraEnv
			if mode == "login failed" {
				f.failOn("auth login", "ERROR: (gcloud.auth.login) There was a problem with web authentication. access_denied", -1)
			}
			lerr := s.Login(context.Background())
			if mode == "login failed" {
				if lerr == nil || signInProblem(lerr).Key != "signin-failed" {
					t.Fatalf("login error %v", lerr)
				}
			} else if lerr != nil || s.Account != "client.owner@gmail.com" {
				t.Fatalf("login: %v %q", lerr, s.Account)
			}
			if mode == "after an error" {
				f.failOn("projects list", "ERROR: (gcloud.projects.list) boom", -1)
				c := &GcloudCloud{G: s.G}
				if _, err := c.ListProjects(context.Background()); err == nil {
					t.Fatal("no error")
				}
			}
			lines := s.Close()
			revoked := countPrefix(f.cmds(), "auth revoke --all")
			if mode == "login failed" {
				if revoked != 0 {
					t.Error("revoke without a sign-in")
				}
			} else if revoked != 1 {
				t.Errorf("revoke calls: %d", revoked)
			}
			if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
				t.Errorf("config folder still there: %v", err)
			}
			if !strings.Contains(strings.Join(lines, " "), "Nothing of the sign-in stays on this PC") {
				t.Errorf("%v", lines)
			}
			if len(s.Close()) != len(lines) || countPrefix(f.cmds(), "auth revoke") != revoked {
				t.Error("a second Close did something again")
			}
		})
	}
}

func TestStaleSessionsAreCleanedAtStart(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	f := newFakeG(t)
	stale := filepath.Join(tmp, SessionPrefix+"12345")
	os.MkdirAll(stale, 0o700)
	os.WriteFile(filepath.Join(stale, "credentials.db"), []byte("x"), 0o600)
	other := filepath.Join(tmp, "not-ours")
	os.MkdirAll(other, 0o700)
	// A folder of a run that still runs (another window): kept. A folder whose run has ended: cleaned.
	live := exec.Command(os.Args[0], "-test.run=^$")
	live.Env = append(os.Environ(), "AAM_TEST_SLEEP=1")
	if err := live.Start(); err != nil {
		t.Fatal(err)
	}
	defer live.Process.Kill()
	busy := filepath.Join(tmp, SessionPrefix+"busy")
	os.MkdirAll(busy, 0o700)
	os.WriteFile(filepath.Join(busy, ownerFile), []byte(strconv.Itoa(live.Process.Pid)), 0o600)
	ended := exec.Command(os.Args[0], "-test.run=^$")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(stale, ownerFile), []byte(strconv.Itoa(ended.ProcessState.Pid())), 0o600)
	// The owner lock decides when it is there: a folder whose lock nobody holds is from a killed run, even when its
	// process id is now used by another running program (process ids are used again).
	reused := filepath.Join(tmp, SessionPrefix+"reused")
	os.MkdirAll(reused, 0o700)
	os.WriteFile(filepath.Join(reused, "credentials.db"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(reused, ownerFile), []byte(strconv.Itoa(live.Process.Pid)), 0o600)
	os.WriteFile(filepath.Join(reused, ownerLock), nil, 0o600)
	// A folder whose owner lock is held (a window that runs now): kept, whatever its process id file says.
	held := filepath.Join(tmp, SessionPrefix+"held")
	os.MkdirAll(held, 0o700)
	hl, ok, err := tryLockFile(filepath.Join(held, ownerLock), true)
	if err != nil || !ok {
		t.Fatal("lock", err)
	}
	defer hl.Unlock()
	lines := CleanStaleSessions(func(cfg string) *Gcloud {
		return &Gcloud{Exe: f.G.Exe, Root: f.dir, Config: cfg, Log: f.G.Log, ExtraEnv: f.G.ExtraEnv}
	}, f.G.Log, "")
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale folder still there")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a folder that is not ours was touched")
	}
	if _, err := os.Stat(busy); err != nil {
		t.Errorf("the folder of a run that still runs was cleaned")
	}
	if _, err := os.Stat(held); err != nil {
		t.Errorf("the folder of a run that holds its owner lock was cleaned")
	}
	if _, err := os.Stat(reused); !os.IsNotExist(err) {
		t.Errorf("a folder of a killed run whose process id is used again was not cleaned")
	}
	calls := f.calls()
	var cfgs []string
	for _, c := range calls {
		if strings.Join(c.Args, " ") != "auth revoke --all" {
			t.Errorf("call %v", c.Args)
		}
		cfgs = append(cfgs, filepath.Base(c.Env["CLOUDSDK_CONFIG"]))
	}
	sort.Strings(cfgs)
	if strings.Join(cfgs, ",") != SessionPrefix+"12345,"+SessionPrefix+"reused" {
		t.Errorf("revoked in %v", cfgs)
	}
	if !strings.Contains(strings.Join(lines, " "), "An earlier run left") {
		t.Errorf("%v", lines)
	}
}

// CLEAN UP.cmd runs AAMCloudSetup.exe -clean-sign-ins: a sign-in left by a window that was closed with X is deleted
// even when the Google tools are not on this PC (then it cannot be cancelled at Google, and the line says so). A folder
// of a window that still runs is kept. A session folder of this program holds its owner lock until Close.
func TestCleanSignInsWithoutTools(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	tl := &Tools{Pin: GcloudPin(), Bases: []string{filepath.Join(tmp, "no-tools")}}
	var out strings.Builder
	if code := CleanSignIns(tl, &out); code != 0 || !strings.Contains(out.String(), "No sign-in of AAM Cloud Setup is left") {
		t.Errorf("empty: %d %s", code, out.String())
	}
	left := filepath.Join(tmp, SessionPrefix+"left")
	os.MkdirAll(left, 0o700)
	os.WriteFile(filepath.Join(left, "credentials.db"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(left, ownerLock), nil, 0o600)
	s, err := NewSession(filepath.Join(tmp, "root"), nil) // a window that runs now
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	code := CleanSignIns(tl, &out)
	o := out.String()
	if code != 0 || !strings.Contains(o, "An earlier run left") || !strings.Contains(o, "myaccount.google.com/permissions") || !strings.Contains(o, "Nothing of the sign-in stays") {
		t.Errorf("%d %s", code, o)
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Error("the left sign-in is still there")
	}
	if _, err := os.Stat(s.Dir); err != nil {
		t.Error("the folder of the running window was deleted")
	}
	out.Reset()
	if code := CleanSignIns(tl, &out); code != 0 || !strings.Contains(out.String(), "1 AAM Cloud Setup window(s) still run") {
		t.Errorf("running: %d %s", code, out.String())
	}
	s.owner.Unlock() // as Close does before the delete; then the folder is free to clean
	out.Reset()
	if code := CleanSignIns(tl, &out); code != 0 {
		t.Errorf("after: %d %s", code, out.String())
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Error("a folder without a holder was not cleaned")
	}
}

// A closed console window (X) leaves only about 5 seconds: the revoke then has a short limit, so the folder with the
// sign-in is deleted in time.
func TestRevokeLimitShortWhenWindowCloses(t *testing.T) {
	if revokeLimit() != RevokeLimit {
		t.Error("normal limit")
	}
	WindowClosing.Store(true)
	defer WindowClosing.Store(false)
	if l := revokeLimit(); l > 3*time.Second {
		t.Errorf("limit %v when the window closes", l)
	}
}

func TestPeopleAddChangeRemove(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	h.f.setState(func(s *fState) { s.NotAccounts = []string{"nobody@example.com"} })
	h.f.resetCalls()
	ctx := context.Background()
	tg := Target{tProject, tBucket}
	// viewers: one good, one double, one bad shape, one not a Google account
	h.app.Pr, _ = scripted("ca.firm@gmail.com, CA.Firm@gmail.com\nnot-an-address\nnobody@example.com\n\n")
	h.app.Pr.Out = h.out
	h.app.addPeople(ctx, tg, "viewer")
	o := h.out.String()
	if !strings.Contains(o, "ca.firm@gmail.com: is now viewer.") || !strings.Contains(o, `"not-an-address" is not an e-mail address`) || !strings.Contains(o, "nobody@example.com is not a Google account") || !strings.Contains(o, "accounts.google.com/signup") {
		t.Errorf("output:\n%s", o)
	}
	cmds := h.f.cmds()
	findCmd(t, cmds, "storage buckets add-iam-policy-binding gs://"+tBucket+" --member=user:ca.firm@gmail.com --role=roles/storage.objectViewer")
	findCmd(t, cmds, "storage buckets add-iam-policy-binding gs://"+tBucket+" --member=user:ca.firm@gmail.com --role=roles/storage.legacyBucketReader")
	// again: nothing changes
	if l := h.app.SetRole(ctx, tg, "ca.firm@gmail.com", "viewer"); !strings.Contains(l, "already viewer") {
		t.Error(l)
	}
	// make admin: storage.admin added, the viewer roles removed
	if l := h.app.SetRole(ctx, tg, "ca.firm@gmail.com", "admin"); !strings.Contains(l, "is now admin") {
		t.Error(l)
	}
	b := h.f.state().Buckets[tBucket]
	if !has(b.Bindings["roles/storage.admin"], "user:ca.firm@gmail.com") || has(b.Bindings["roles/storage.objectViewer"], "user:ca.firm@gmail.com") || has(b.Bindings["roles/storage.legacyBucketReader"], "user:ca.firm@gmail.com") {
		t.Errorf("bindings %v", b.Bindings)
	}
	// the owner is never changed or removed
	if l := h.app.SetRole(ctx, tg, "Client.Owner@gmail.com", "viewer"); !strings.Contains(l, "is not changed") {
		t.Error(l)
	}
	pol, _ := h.app.C.BucketPolicy(ctx, tBucket)
	people := PeopleOf(pol, h.app.Account, tSA)
	if people[0].Kind != "you" || people[0].Removable() {
		t.Errorf("first person %+v", people[0])
	}
	kinds := map[string]string{}
	for _, p := range people {
		kinds[p.Member] = p.Kind
	}
	if kinds["serviceAccount:"+tSA] != "backup" || kinds["projectOwner:"+tProject] != "project" || kinds["user:ca.firm@gmail.com"] != "admin" {
		t.Errorf("kinds %v", kinds)
	}
	// remove with the menu: choose the person, confirm
	h.out.Reset()
	h.app.Pr, _ = scripted("1\nyes\n")
	h.app.Pr.Out = h.out
	h.app.removePerson(ctx, tg, people)
	if !strings.Contains(h.out.String(), "ca.firm@gmail.com: removed") {
		t.Errorf("%s", h.out)
	}
	b = h.f.state().Buckets[tBucket]
	if has(b.Bindings["roles/storage.admin"], "user:ca.firm@gmail.com") || !has(b.Bindings[RoleObjectAdmin], "serviceAccount:"+tSA) || !has(b.Bindings["roles/storage.legacyBucketOwner"], "projectOwner:"+tProject) {
		t.Errorf("after remove %v", b.Bindings)
	}
	// nothing on the project
	for _, c := range h.f.cmds() {
		if strings.HasPrefix(c, "projects ") {
			t.Errorf("project command in People: %s", c)
		}
	}
}

func TestPeopleFileAndMenu(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	// menu: add viewers (1), one address, end, then back (4)
	h.app.Pr, _ = scripted("1\nca.firm@gmail.com\n\n4\n")
	h.app.Pr.Out = h.out
	h.app.PeopleMenu(context.Background())
	txt, err := os.ReadFile(filepath.Join(h.dir, PeopleFile))
	if err != nil {
		t.Fatal(err)
	}
	s := string(txt)
	for _, w := range []string{"Cloud storage: " + tBucket, "https://console.cloud.google.com/storage/browser/" + tBucket, "ca.firm@gmail.com: viewer", "client.owner@gmail.com: the client's own Google account", "Downloads cost money", "internet data out", "Coldline", PricePage} {
		if !strings.Contains(s, w) {
			t.Errorf("people file lacks %q:\n%s", w, s)
		}
	}
	if strings.Contains(strings.ToLower(s), "bucket") {
		t.Error("the people file says bucket (P302)")
	}
	if !strings.Contains(h.out.String(), "Downloads cost money") {
		t.Error("cost not said on the screen")
	}
}

func TestNewKeyTestsBeforeRemovingOldKeys(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	ctx := context.Background()
	tg := Target{tProject, tBucket}
	old := h.f.state().Keys[tSA]
	// "no" changes nothing
	h.app.Pr, _ = scripted("no\n")
	h.app.Pr.Out = h.out
	if h.app.NewKey(ctx, tg, tSA) || len(h.f.state().Keys[tSA]) != 1 {
		t.Fatal("changed without yes")
	}
	// the test of the new key fails: the old key stays
	h.f.failOn("storage cp", "ERROR: (gcloud.storage.cp) HTTPError 403: no access", -1)
	h.app.Pr, _ = scripted("yes\n")
	h.app.Pr.Out = h.out
	if h.app.NewKey(ctx, tg, tSA) {
		t.Fatal("passed with a failing test")
	}
	if ks := h.f.state().Keys[tSA]; len(ks) != 2 || ks[0] != old[0] {
		t.Errorf("old key removed after a failed test: %v", ks)
	}
	if !strings.Contains(h.out.String(), "old keys are NOT removed") {
		t.Errorf("%s", h.out)
	}
	h.f.setState(func(s *fState) { s.Fail = nil })
	// works: one key left, the new one, in the file
	h.app.Pr, _ = scripted("yes\n")
	h.app.Pr.Out = h.out
	if !h.app.NewKey(ctx, tg, tSA) {
		t.Fatalf("new key failed:\n%s", h.out)
	}
	ks := h.f.state().Keys[tSA]
	info, _, err := ReadKeyFile(filepath.Join(h.dir, "sole-copy-aam-key.json"))
	if err != nil || len(ks) != 1 || ks[0] != info.KeyID {
		t.Errorf("keys %v, file %v %v", ks, info.KeyID, err)
	}
	if !strings.Contains(h.out.String(), "Upload Key") {
		t.Error("does not say how to give AAM Backup the new key")
	}
	// list and test
	h.out.Reset()
	h.app.listKeys(ctx, tSA)
	if !strings.Contains(h.out.String(), info.KeyID+"  made") || !strings.Contains(h.out.String(), "the key file in this folder") {
		t.Errorf("%s", h.out)
	}
	h.app.Pr, _ = scripted("\n")
	h.app.Pr.Out = h.out
	h.app.testKey(ctx, tg)
	if !strings.Contains(h.out.String(), "The key works") {
		t.Errorf("%s", h.out)
	}
}

func TestKeySaveFailureDeletesTheNewKey(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	n := len(h.f.state().Keys[tSA])
	h.app.Pr, _ = scripted("yes\n")
	h.app.Pr.Out = h.out
	calls := 0
	h.app.Write = func(p string, d []byte) error {
		calls++
		if calls == 1 { // the probe passes, the key file fails
			return os.WriteFile(p, d, 0o600)
		}
		return os.ErrPermission
	}
	if h.app.NewKey(context.Background(), Target{tProject, tBucket}, tSA) {
		t.Fatal("passed")
	}
	if len(h.f.state().Keys[tSA]) != n || !strings.Contains(h.out.String(), "deleted in Google again") {
		t.Errorf("keys %v\n%s", h.f.state().Keys[tSA], h.out)
	}
}

func TestCheckAndRepair(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	h.f.setState(func(s *fState) {
		b := s.Buckets[tBucket]
		b.Versioning, b.SoftDelete, b.PAP = false, "604800", false
		b.Rules = b.Rules[:2]
		b.Bytes, b.AllBytes = 100*GiB, 150*GiB
		b.Bindings[RoleObjectAdmin] = nil
	})
	h.f.lien.liens = nil
	h.f.resetCalls()
	// check, then choose 1 (Repair)
	h.app.Pr, _ = scripted("1\n")
	h.app.Pr.Out = h.out
	h.app.CheckRepair(context.Background())
	o := h.out.String()
	for _, w := range []string{"DIFFERENT Versioning: off", "DIFFERENT Soft delete: on", "DIFFERENT Public access: NOT blocked", "DIFFERENT Lifecycle: DIFFERENT from ours", "has NO right", "Delete protection of the project: OFF",
		"current files 100.00 GB, old versions 50.00 GB", "about US$2.60 a month", "Repair done."} {
		if !strings.Contains(o, w) {
			t.Errorf("output lacks %q:\n%s", w, o)
		}
	}
	b := h.f.state().Buckets[tBucket]
	if !b.Versioning || b.SoftDelete != "0" || !b.PAP || !SameRules(b.Rules, BuildLifecycle(DefaultRetention())) || !has(b.Bindings[RoleObjectAdmin], "serviceAccount:"+tSA) || len(h.f.lien.liens) != 1 {
		t.Errorf("not repaired: %+v liens %d", b, len(h.f.lien.liens))
	}
	cmds := h.f.cmds()
	findCmd(t, cmds, "storage du gs://"+tBucket+" --summarize --all-versions")
	findCmd(t, cmds, "storage buckets describe gs://"+tBucket+" --raw")
	// a second check finds nothing to repair
	h.out.Reset()
	h.app.Pr, _ = scripted("3\n")
	h.app.Pr.Out = h.out
	h.app.CheckRepair(context.Background())
	if strings.Contains(h.out.String(), "DIFFERENT") {
		t.Errorf("still different:\n%s", h.out)
	}
}

func TestRemoveProtectionNeedsTheProjectID(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	h.app.Pr, _ = scripted("wrong-id\n")
	h.app.Pr.Out = h.out
	if h.app.RemoveProtection(context.Background(), Target{tProject, tBucket}) || len(h.f.lien.liens) != 1 {
		t.Fatal("removed without the right ID")
	}
	h.app.Pr, _ = scripted(tProject + "\n")
	h.app.Pr.Out = h.out
	if !h.app.RemoveProtection(context.Background(), Target{tProject, tBucket}) || len(h.f.lien.liens) != 0 {
		t.Fatalf("not removed:\n%s", h.out)
	}
}

func TestBudgetCreateThenUpdate(t *testing.T) {
	h := newApp(t, "")
	h.setupDone(t)
	h.f.resetCalls()
	h.app.Pr, _ = scripted("2000\n")
	h.app.Pr.Out = h.out
	h.app.Budget(context.Background())
	cmds := h.f.cmds()
	findCmd(t, cmds, "services enable billingbudgets.googleapis.com --project="+tProject)
	c := findCmd(t, cmds, "billing budgets create")
	for _, w := range []string{"--billing-account=AAAAAA-BBBBBB-CCCCCC", "--display-name=AAM Backup " + tProject, "--budget-amount=2000INR", "--filter-projects=projects/" + tProject,
		"--threshold-rule=percent=0.5", "--threshold-rule=percent=0.9", "--threshold-rule=percent=1.0", "--billing-project=" + tProject} {
		if !strings.Contains(c, w) {
			t.Errorf("%q lacks %q", c, w)
		}
	}
	// again: the same budget is updated, not a second one
	h.app.Pr, _ = scripted("3000\n")
	h.app.Pr.Out = h.out
	h.app.Budget(context.Background())
	st := h.f.state()
	if len(st.Budgets) != 1 || st.Budgets[0].Amount != "3000INR" || len(st.Budgets[0].Thresholds) != 3 {
		t.Errorf("budgets %+v", st.Budgets)
	}
	if !strings.Contains(h.out.String(), "already there: 2000 INR") {
		t.Errorf("%s", h.out)
	}
	findCmd(t, h.f.cmds(), "billing budgets update bud1 --billing-account=AAAAAA-BBBBBB-CCCCCC --budget-amount=3000INR")
}

func TestFindTargetByLabelOrPattern(t *testing.T) {
	h := newApp(t, "")
	h.f.setState(func(s *fState) {
		s.Projects = map[string]*fProj{
			"old-client-aam-x1": {Number: "1"},                                             // pattern
			"labelled":          {Number: "2", Labels: map[string]string{"aam": "backup"}}, // label
			"someone-unrelated": {Number: "3"},
		}
		s.Buckets = map[string]*fBucket{
			"old-name-of-bucket":   {Project: "old-client-aam-x1"},
			"lab-aam-backup-z9":    {Project: "labelled"},
			"unrelated-aam-backup": {Project: "someone-unrelated"},
		}
	})
	h.app.Pr, _ = scripted("2\n")
	h.app.Pr.Out = h.out
	tg, err := h.app.FindTarget(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "More than one") || strings.Contains(h.out.String(), "unrelated") {
		t.Errorf("%s", h.out)
	}
	if tg != (Target{"old-client-aam-x1", "old-name-of-bucket"}) {
		t.Errorf("%+v", tg)
	}
	// asked once per run
	if tg2, _ := h.app.FindTarget(context.Background()); tg2 != tg || countPrefix(h.f.cmds(), "projects list") != 1 {
		t.Error("searched again")
	}
}

func TestMenuSignOutEnds(t *testing.T) {
	h := newApp(t, "6\n")
	h.app.Menu(context.Background())
	if !strings.Contains(h.out.String(), "Signed in as client.owner@gmail.com") || len(h.f.cmds()) != 0 {
		t.Errorf("%s %v", h.out, h.f.cmds())
	}
	for _, m := range MenuItems {
		if strings.Contains(strings.ToLower(m), "bucket") {
			t.Errorf("menu says bucket: %s", m)
		}
	}
}

// No client-facing text of the new code says "bucket" (P302). Only comments, flags and API names may.
func TestNoBucketWordInTexts(t *testing.T) {
	re := regexp.MustCompile(`"[^"\n]*"`)
	for _, f := range []string{"app.go", "people.go", "keys.go", "repair.go", "budget.go", "session.go", "main.go", "gcloudpin.go", "problems.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range re.FindAllString(string(b), -1) {
			low := strings.ToLower(s)
			if low == `"bucket"` || low == `"bucket-taken"` { // keys of the problem table, not texts
				continue
			}
			if strings.Contains(low, "bucket") && !strings.Contains(low, "--") && !strings.Contains(low, "roles/") && !strings.Contains(low, "storage.buckets") && !strings.Contains(low, "aam-backup") {
				t.Errorf("%s: %s", f, s)
			}
		}
	}
}

// The people question comes before the clipboard wait: the installer runs during the wait, so the wait is the
// last step, and C at the wait copies the app password again (P312, review of the hand-over docs).
func TestSetupClipboardWaitIsTheLastStep(t *testing.T) {
	h := newApp(t, strings.Repeat("\n", 60))
	h.app.NoMail = false
	copies := 0
	h.app.Mail = func() MailResult {
		return MailResult{Asked: true, Account: "s@gmail.com", TestTo: "s@gmail.com", Passed: true, Copied: true,
			copyAgain: func() error { copies++; return nil }}
	}
	if !h.app.Setup(context.Background()) {
		t.Fatalf("setup failed:\n%s\n%s", h.out, h.f.log)
	}
	o := h.out.String()
	people, wait := strings.Index(o, "Add people who may see"), strings.Index(o, ClipKeysLine)
	if people < 0 || wait < 0 || people > wait {
		t.Errorf("people question at %d, clipboard wait at %d: the wait must be last:\n%s", people, wait, o)
	}
	if strings.Contains(o[wait:], "(yes or no)") {
		t.Errorf("a question after the clipboard wait:\n%s", o[wait:])
	}
	if !strings.Contains(o, "The clipboard is cleared below.") || !strings.HasSuffix(strings.TrimSpace(o), ClipClearLine) {
		t.Errorf("clipboard lines:\n%s", o)
	}
}
