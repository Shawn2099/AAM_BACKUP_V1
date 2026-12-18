package main

// A FAKE gcloud for the tests. The test binary runs itself as gcloud when AAM_FAKE_GCLOUD_DIR is set (TestMain). It
// keeps a small Google in <dir>/state.json, writes every call (arguments and the environment that matters) to
// <dir>/calls.jsonl, answers with JSON like gcloud, and fails with gcloud-like error texts when a test asks for it.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakeEnv = "AAM_FAKE_GCLOUD_DIR"

func TestMain(m *testing.M) {
	if d := os.Getenv(fakeEnv); d != "" {
		os.Exit(fakeGcloud(d, os.Args[1:]))
	}
	if os.Getenv("AAM_TEST_HOLD_LOCK") != "" { // a process that holds the tools lock until it is killed (tools_test.go)
		holdLockForTest()
	}
	if os.Getenv("AAM_TEST_SLEEP") != "" { // a process that runs until it is killed (stale-session test)
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fProj struct {
	Name     string            `json:"name"`
	Number   string            `json:"number"`
	Labels   map[string]string `json:"labels"`
	Billing  string            `json:"billing"`
	Services []string          `json:"services"`
}

type fBucket struct {
	Project    string              `json:"project"`
	Location   string              `json:"location"`
	Versioning bool                `json:"versioning"`
	Rules      []Rule              `json:"rules"`
	SoftDelete string              `json:"softDelete"`
	UBLA       bool                `json:"ubla"`
	PAP        bool                `json:"pap"`
	Labels     map[string]string   `json:"labels"`
	Bindings   map[string][]string `json:"bindings"` // role -> members
	Objects    map[string]string   `json:"objects"`
	Bytes      int64               `json:"bytes"`
	AllBytes   int64               `json:"allBytes"`
}

type fBudget struct {
	Name, Display, Account, Amount string
	Thresholds                     []string
	Projects                       []string
}

type fFail struct {
	Match  string `json:"match"`  // part of the joined arguments
	Stderr string `json:"stderr"` // what gcloud prints
	Times  int    `json:"times"`  // -1 = always
}

type fState struct {
	Account     string              `json:"account"`
	Projects    map[string]*fProj   `json:"projects"`
	Billing     []gBilling          `json:"billing"`
	Buckets     map[string]*fBucket `json:"buckets"`
	Foreign     []string            `json:"foreign"` // cloud storage names of someone else
	SAs         map[string]bool     `json:"sas"`
	Keys        map[string][]string `json:"keys"`
	KeyN        int                 `json:"keyN"`
	Budgets     []fBudget           `json:"budgets"`
	Fail        []*fFail            `json:"fail"`
	NotAccounts []string            `json:"notAccounts"`
}

type fCall struct {
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
}

// The environment variables that the calls record.
var fakeEnvSeen = []string{"CLOUDSDK_CONFIG", "CLOUDSDK_CORE_DISABLE_PROMPTS", "CLOUDSDK_CORE_DISABLE_USAGE_REPORTING",
	"CLOUDSDK_SURVEY_DISABLE_PROMPTS", "CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK", "BROWSER", "AAM_CLOUDSETUP_BROWSER",
	"CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE", "PYTHONHOME", "PYTHONPATH", "GOOGLE_APPLICATION_CREDENTIALS",
	"CLOUDSDK_CORE_PROJECT", "TEMP", "PYTHONPYCACHEPREFIX"}

func fakeGcloud(dir string, args []string) int {
	st := &fState{}
	if b, err := os.ReadFile(filepath.Join(dir, "state.json")); err == nil {
		_ = json.Unmarshal(b, st)
	}
	call := fCall{Args: args, Env: map[string]string{}}
	for _, k := range fakeEnvSeen {
		if v, ok := os.LookupEnv(k); ok {
			call.Env[k] = v
		}
	}
	if f, err := os.OpenFile(filepath.Join(dir, "calls.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		b, _ := json.Marshal(call)
		f.Write(append(b, '\n'))
		f.Close()
	}
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	code := st.handle(args, out)
	b, _ := json.MarshalIndent(st, "", " ")
	_ = os.WriteFile(filepath.Join(dir, "state.json"), b, 0o600)
	return code
}

func (st *fState) handle(args []string, out *bufio.Writer) int {
	joined := strings.Join(args, " ")
	for _, f := range st.Fail {
		if f.Times != 0 && strings.Contains(joined, f.Match) {
			if f.Times > 0 {
				f.Times--
			}
			fmt.Fprintln(os.Stderr, f.Stderr)
			return 1
		}
	}
	var pos []string
	flags := map[string][]string{}
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			k, v, ok := strings.Cut(a[2:], "=")
			if !ok {
				v = "true"
			}
			flags[k] = append(flags[k], v)
		} else {
			pos = append(pos, a)
		}
	}
	flag := func(k string) string {
		if v := flags[k]; len(v) > 0 {
			return v[len(v)-1]
		}
		return ""
	}
	cmd := strings.Join(pos, " ")
	at := func(prefix string) bool { return strings.HasPrefix(cmd+" ", prefix+" ") }
	arg := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}
	fail := func(f string, a ...any) int { fmt.Fprintf(os.Stderr, f+"\n", a...); return 1 }
	js := func(v any) int {
		b, _ := json.MarshalIndent(v, "", "  ")
		out.Write(b)
		out.WriteString("\n")
		return 0
	}
	cfg := os.Getenv("CLOUDSDK_CONFIG")
	creds := filepath.Join(cfg, "credentials.db")
	signedIn := fileExists(creds)
	if st.Projects == nil {
		st.Projects = map[string]*fProj{}
	}
	if st.Buckets == nil {
		st.Buckets = map[string]*fBucket{}
	}
	if st.SAs == nil {
		st.SAs = map[string]bool{}
	}
	if st.Keys == nil {
		st.Keys = map[string][]string{}
	}
	needAuth := !(at("version") || at("auth login") || at("auth revoke") || at("config"))
	keyFile := os.Getenv("CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE")
	if needAuth && !signedIn && keyFile == "" {
		return fail("ERROR: (gcloud) You do not currently have an active account selected.\nPlease run:\n\n  $ gcloud auth login")
	}
	bucketOf := func(u string) (string, string) {
		u = strings.TrimPrefix(u, "gs://")
		b, o, _ := strings.Cut(u, "/")
		return b, o
	}
	// The storage object commands work with the key file only (they prove that the check does not use the sign-in).
	keyOK := func(bucket string) int {
		if keyFile == "" {
			return fail("ERROR: (gcloud.storage) the fake wants the key file for object commands")
		}
		info, _, err := ReadKeyFile(keyFile)
		if err != nil {
			return fail("ERROR: (gcloud.storage) HTTPError 401: Invalid Credentials")
		}
		valid := false
		for _, k := range st.Keys[info.ClientEmail] {
			valid = valid || k == info.KeyID
		}
		b := st.Buckets[bucket]
		if !valid || b == nil || !has(b.Bindings[RoleObjectAdmin], "serviceAccount:"+info.ClientEmail) {
			return fail("ERROR: (gcloud.storage) HTTPError 403: %s does not have storage.objects.list access to the Google Cloud Storage bucket.", info.ClientEmail)
		}
		return 0
	}
	descBucket := func(name string) (*fBucket, int) {
		for _, f := range st.Foreign {
			if f == name {
				return nil, fail("ERROR: (gcloud.storage.buckets.describe) HTTPError 403: %s does not have storage.buckets.get access to the Google Cloud Storage bucket. Permission 'storage.buckets.get' denied on resource (or it may not exist).", st.Account)
			}
		}
		b := st.Buckets[name]
		if b == nil {
			return nil, fail("ERROR: (gcloud.storage.buckets.describe) gs://%s not found: 404.", name)
		}
		return b, 0
	}
	applyBucket := func(b *fBucket) int {
		if v := flag("lifecycle-file"); v != "" {
			raw, err := os.ReadFile(v)
			if err != nil {
				return fail("ERROR: cannot read lifecycle file %s", v)
			}
			var lc struct{ Rule []Rule }
			if err := json.Unmarshal(raw, &lc); err != nil || len(lc.Rule) == 0 {
				return fail("ERROR: bad lifecycle file")
			}
			b.Rules = lc.Rule
		}
		if flag("versioning") == "true" {
			b.Versioning = true
		}
		if v := flag("soft-delete-duration"); v != "" {
			b.SoftDelete = v
		}
		if flag("uniform-bucket-level-access") == "true" {
			b.UBLA = true
		}
		if flag("public-access-prevention") == "true" {
			b.PAP = true
		}
		for _, l := range append(flags["labels"], flags["update-labels"]...) {
			k, v, _ := strings.Cut(l, "=")
			if b.Labels == nil {
				b.Labels = map[string]string{}
			}
			b.Labels[k] = v
		}
		return 0
	}
	rawBucket := func(name string, b *fBucket) map[string]any {
		pap := "inherited"
		if b.PAP {
			pap = "enforced"
		}
		return map[string]any{"name": name, "location": strings.ToUpper(b.Location), "labels": b.Labels,
			"versioning": map[string]any{"enabled": b.Versioning}, "lifecycle": map[string]any{"rule": b.Rules},
			"softDeletePolicy": map[string]any{"retentionDurationSeconds": b.SoftDelete},
			"iamConfiguration": map[string]any{"uniformBucketLevelAccess": map[string]any{"enabled": b.UBLA}, "publicAccessPrevention": pap}}
	}
	projJSON := func(id string, p *fProj) map[string]any {
		return map[string]any{"projectId": id, "name": p.Name, "projectNumber": p.Number, "lifecycleState": "ACTIVE", "labels": p.Labels}
	}

	switch {
	case at("version"):
		return js(map[string]string{"Google Cloud SDK": "595.0.0", "core": "2026.12.04"})
	case at("config get account"):
		if signedIn {
			fmt.Fprintln(out, st.Account)
		}
		return 0
	case at("auth login"):
		fmt.Fprintf(os.Stderr, "Your browser has been opened to visit:\n\n    https://accounts.google.com/o/oauth2/auth?client_id=32555940559&state=xyz\n\n")
		_ = os.MkdirAll(cfg, 0o700)
		_ = os.WriteFile(creds, []byte("fake credentials of "+st.Account), 0o600)
		fmt.Fprintf(os.Stderr, "You are now logged in as [%s].\n", st.Account)
		return 0
	case at("auth revoke"):
		if !signedIn {
			return fail("ERROR: (gcloud.auth.revoke) No credentials available to revoke.")
		}
		_ = os.Remove(creds)
		fmt.Fprintf(out, "Revoked credentials:\n - %s\n", st.Account)
		return 0
	case at("auth print-access-token"):
		fmt.Fprintln(out, "ya29.FAKE-ACCESS-TOKEN-0123456789abcdef")
		return 0
	case at("projects list"):
		var l []map[string]any
		ids := make([]string, 0, len(st.Projects))
		for id := range st.Projects {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			l = append(l, projJSON(id, st.Projects[id]))
		}
		return js(l)
	case at("projects describe"):
		p := st.Projects[arg(2)]
		if p == nil {
			return fail("ERROR: (gcloud.projects.describe) [%s] does not have permission to access projects instance [%s] (or it may not exist): The caller does not have permission. This command is authenticated as %s which is the active account specified by the [core/account] property.", st.Account, arg(2), st.Account)
		}
		if flag("format") == "value(projectNumber)" {
			fmt.Fprintln(out, p.Number)
			return 0
		}
		return js(projJSON(arg(2), p))
	case at("projects create"):
		if st.Projects[arg(2)] != nil {
			return fail("ERROR: (gcloud.projects.create) Project creation failed. The project ID you specified is already in use by another project. Please try an alternative ID.")
		}
		labels := map[string]string{}
		for _, l := range flags["labels"] {
			k, v, _ := strings.Cut(l, "=")
			labels[k] = v
		}
		st.Projects[arg(2)] = &fProj{Name: flag("name"), Number: fmt.Sprint(100000 + len(st.Projects)), Labels: labels}
		fmt.Fprintf(os.Stderr, "Create in progress for [https://cloudresourcemanager.googleapis.com/v1/projects/%s].\n", arg(2))
		return 0
	case at("billing accounts list"):
		var l []gBilling
		for _, b := range st.Billing {
			if flag("filter") == fmt.Sprintf("open=%v", b.Open) {
				l = append(l, b)
			}
		}
		return js(l)
	case at("billing accounts describe"):
		for _, b := range st.Billing {
			if billingID(b.Name) == arg(3) {
				return js(b)
			}
		}
		return fail("ERROR: (gcloud.billing.accounts.describe) NOT_FOUND: billing account not found")
	case at("billing projects describe"):
		p := st.Projects[arg(3)]
		if p == nil {
			return fail("ERROR: (gcloud.billing.projects.describe) PERMISSION_DENIED: The caller does not have permission")
		}
		return js(map[string]any{"billingAccountName": p.Billing, "billingEnabled": p.Billing != "", "projectId": arg(3)})
	case at("billing projects link"):
		p := st.Projects[arg(3)]
		if p == nil {
			return fail("ERROR: (gcloud.billing.projects.link) PERMISSION_DENIED")
		}
		p.Billing = "billingAccounts/" + flag("billing-account")
		return js(map[string]any{"billingAccountName": p.Billing, "billingEnabled": true})
	case at("services enable"):
		p := st.Projects[flag("project")]
		if p == nil {
			return fail("ERROR: (gcloud.services.enable) PERMISSION_DENIED: Permission denied to enable service")
		}
		for _, s := range pos[2:] {
			if !has(p.Services, s) {
				p.Services = append(p.Services, s)
			}
		}
		return 0
	case at("storage buckets describe"):
		name, _ := bucketOf(arg(3))
		b, c := descBucket(name)
		if c != 0 {
			return c
		}
		if flag("format") == "value(name)" {
			fmt.Fprintln(out, name)
			return 0
		}
		return js(rawBucket(name, b))
	case at("storage buckets create"):
		name, _ := bucketOf(arg(3))
		for _, f := range st.Foreign {
			if f == name {
				return fail("ERROR: (gcloud.storage.buckets.create) HTTPError 409: The requested bucket name is not available. The bucket namespace is shared by all users of the system. Please select a different name and try again.")
			}
		}
		if st.Buckets[name] != nil {
			return fail("ERROR: (gcloud.storage.buckets.create) HTTPError 409: Your previous request to create the named bucket succeeded and you already own it.")
		}
		p := st.Projects[flag("project")]
		if p == nil || !has(p.Services, "storage.googleapis.com") {
			return fail("ERROR: (gcloud.storage.buckets.create) HTTPError 403: Cloud Storage JSON API has not been used in project before or it is disabled.")
		}
		b := &fBucket{Project: flag("project"), Location: flag("location"), SoftDelete: "604800",
			Bindings: map[string][]string{"roles/storage.legacyBucketOwner": {"projectEditor:" + flag("project"), "projectOwner:" + flag("project")},
				"roles/storage.legacyBucketReader": {"projectViewer:" + flag("project")}}}
		if c := applyBucket(b); c != 0 {
			return c
		}
		st.Buckets[name] = b
		fmt.Fprintf(os.Stderr, "Creating gs://%s/...\n", name)
		return 0
	case at("storage buckets update"):
		name, _ := bucketOf(arg(3))
		b, c := descBucket(name)
		if c != 0 {
			return c
		}
		return applyBucket(b)
	case at("storage buckets list"):
		var l []map[string]any
		names := make([]string, 0)
		for n, b := range st.Buckets {
			if b.Project == flag("project") {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			l = append(l, rawBucket(n, st.Buckets[n]))
		}
		return js(l)
	case at("storage buckets get-iam-policy"):
		name, _ := bucketOf(arg(3))
		b, c := descBucket(name)
		if c != 0 {
			return c
		}
		var bs []Binding
		roles := make([]string, 0)
		for r := range b.Bindings {
			roles = append(roles, r)
		}
		sort.Strings(roles)
		for _, r := range roles {
			if len(b.Bindings[r]) > 0 {
				bs = append(bs, Binding{Role: r, Members: b.Bindings[r]})
			}
		}
		return js(map[string]any{"bindings": bs, "etag": "CAE="})
	case at("storage buckets add-iam-policy-binding"):
		name, _ := bucketOf(arg(3))
		b, c := descBucket(name)
		if c != 0 {
			return c
		}
		m := flag("member")
		for _, na := range st.NotAccounts {
			if "user:"+na == m {
				return fail("ERROR: (gcloud.storage.buckets.add-iam-policy-binding) HTTPError 400: Invalid argument: User %s does not exist.", na)
			}
		}
		if !has(b.Bindings[flag("role")], m) {
			b.Bindings[flag("role")] = append(b.Bindings[flag("role")], m)
		}
		return 0
	case at("storage buckets remove-iam-policy-binding"):
		name, _ := bucketOf(arg(3))
		b, c := descBucket(name)
		if c != 0 {
			return c
		}
		r, m := flag("role"), flag("member")
		if !has(b.Bindings[r], m) {
			return fail("ERROR: (gcloud.storage.buckets.remove-iam-policy-binding) Policy binding with the specified principal, role, and condition not found!")
		}
		var keep []string
		for _, x := range b.Bindings[r] {
			if x != m {
				keep = append(keep, x)
			}
		}
		b.Bindings[r] = keep
		return 0
	case at("iam service-accounts describe"):
		if !st.SAs[arg(3)] {
			return fail("ERROR: (gcloud.iam.service-accounts.describe) NOT_FOUND: Unknown service account")
		}
		fmt.Fprintln(out, arg(3))
		return 0
	case at("iam service-accounts create"):
		e := SAEmail(arg(3), flag("project"))
		if st.SAs[e] {
			return fail("ERROR: (gcloud.iam.service-accounts.create) Resource in projects [%s] is the subject of a conflict: Service account %s already exists within project projects/%s.", flag("project"), arg(3), flag("project"))
		}
		st.SAs[e] = true
		fmt.Fprintf(os.Stderr, "Created service account [%s].\n", arg(3))
		return 0
	case at("iam service-accounts keys create"):
		sa := flag("iam-account")
		if !st.SAs[sa] {
			return fail("ERROR: (gcloud.iam.service-accounts.keys.create) NOT_FOUND: Unknown service account")
		}
		if arg(4) != "-" {
			return fail("ERROR: the fake only writes keys to stdout")
		}
		st.KeyN++
		id := fmt.Sprintf("fakekey%04d", st.KeyN)
		st.Keys[sa] = append(st.Keys[sa], id)
		proj := strings.TrimSuffix(sa[strings.Index(sa, "@")+1:], ".iam.gserviceaccount.com")
		return js(map[string]string{"type": "service_account", "project_id": proj, "private_key_id": id,
			"private_key": "-----BEGIN PRIVATE KEY-----\nFAKESECRETKEYMATERIAL" + id + "\n-----END PRIVATE KEY-----\n", "client_email": sa})
	case at("iam service-accounts keys list"):
		var l []map[string]string
		for _, k := range st.Keys[flag("iam-account")] {
			l = append(l, map[string]string{"name": "projects/p/serviceAccounts/" + flag("iam-account") + "/keys/" + k,
				"validAfterTime": "2026-12-14T10:00:00Z", "validBeforeTime": "9999-12-31T23:59:59Z", "keyType": "USER_MANAGED"})
		}
		return js(l)
	case at("iam service-accounts keys delete"):
		sa := flag("iam-account")
		var keep []string
		found := false
		for _, k := range st.Keys[sa] {
			if k == arg(4) {
				found = true
				continue
			}
			keep = append(keep, k)
		}
		if !found {
			return fail("ERROR: (gcloud.iam.service-accounts.keys.delete) NOT_FOUND: Unknown key")
		}
		st.Keys[sa] = keep
		return 0
	case at("storage objects list"):
		b, _ := bucketOf(arg(3))
		return keyOK(b)
	case at("storage cp"):
		b, o := bucketOf(arg(3))
		if c := keyOK(b); c != 0 {
			return c
		}
		data, err := os.ReadFile(arg(2))
		if err != nil {
			return fail("ERROR: no local file")
		}
		if st.Buckets[b].Objects == nil {
			st.Buckets[b].Objects = map[string]string{}
		}
		st.Buckets[b].Objects[o] = string(data)
		return 0
	case at("storage cat"):
		b, o := bucketOf(arg(2))
		if c := keyOK(b); c != 0 {
			return c
		}
		out.WriteString(st.Buckets[b].Objects[o])
		return 0
	case at("storage rm"):
		b, o := bucketOf(arg(2))
		if c := keyOK(b); c != 0 {
			return c
		}
		if flag("all-versions") != "true" {
			return fail("ERROR: the fake wants --all-versions")
		}
		delete(st.Buckets[b].Objects, o)
		return 0
	case at("storage du"):
		name, _ := bucketOf(arg(2))
		b, c := descBucket(name)
		if c != 0 {
			return c
		}
		n := b.Bytes
		if flag("all-versions") == "true" {
			n = b.AllBytes
		}
		fmt.Fprintf(out, "%d  gs://%s\n", n, name)
		return 0
	case at("billing budgets list"):
		var l []map[string]any
		for _, b := range st.Budgets {
			if b.Account == flag("billing-account") {
				num := strings.TrimRight(b.Amount, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
				l = append(l, map[string]any{"name": b.Name, "displayName": b.Display,
					"amount": map[string]any{"specifiedAmount": map[string]any{"currencyCode": b.Amount[len(num):], "units": num}}})
			}
		}
		return js(l)
	case at("billing budgets create"):
		b := fBudget{Name: fmt.Sprintf("billingAccounts/%s/budgets/bud%d", flag("billing-account"), len(st.Budgets)+1),
			Display: flag("display-name"), Account: flag("billing-account"), Amount: flag("budget-amount"),
			Thresholds: flags["threshold-rule"], Projects: flags["filter-projects"]}
		st.Budgets = append(st.Budgets, b)
		return 0
	case at("billing budgets update"):
		for i := range st.Budgets {
			if strings.HasSuffix(st.Budgets[i].Name, "/"+arg(3)) {
				st.Budgets[i].Amount = flag("budget-amount")
				if flag("clear-threshold-rules") == "true" {
					st.Budgets[i].Thresholds = nil
				}
				st.Budgets[i].Thresholds = append(st.Budgets[i].Thresholds, flags["add-threshold-rule"]...)
				return 0
			}
		}
		return fail("ERROR: (gcloud.billing.budgets.update) NOT_FOUND: budget")
	}
	return fail("ERROR: (gcloud) the fake does not know: %s", joined)
}

// ---- test helpers ----

type fakeG struct {
	t    *testing.T
	dir  string
	G    *Gcloud
	log  *strings.Builder
	lien *fakeLienServer
}

// newFakeG makes a fake Google with a signed-in account and a billing account. The configuration folder is a new temp
// folder (like a real session).
func newFakeG(t *testing.T) *fakeG {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(t.TempDir(), "aam-gcloud-test")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeG{t: t, dir: dir, log: &strings.Builder{}}
	f.G = &Gcloud{Exe: exe, Root: dir, Config: cfg, Log: NewLog(&lockedWriter{w: f.log}), ExtraEnv: []string{fakeEnv + "=" + dir}}
	f.setState(func(s *fState) {
		s.Account = "client.owner@gmail.com"
		s.Billing = []gBilling{{Name: "billingAccounts/AAAAAA-BBBBBB-CCCCCC", DisplayName: "My Billing Account", Open: true, CurrencyCode: "INR"}}
	})
	return f
}

type lockedWriter struct {
	mu sync.Mutex
	w  *strings.Builder
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (f *fakeG) state() *fState {
	st := &fState{}
	b, err := os.ReadFile(filepath.Join(f.dir, "state.json"))
	if err == nil {
		if err := json.Unmarshal(b, st); err != nil {
			f.t.Fatal(err)
		}
	}
	return st
}

func (f *fakeG) setState(change func(*fState)) {
	st := f.state()
	change(st)
	b, _ := json.MarshalIndent(st, "", " ")
	if err := os.WriteFile(filepath.Join(f.dir, "state.json"), b, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeG) failOn(match, stderr string, times int) {
	f.setState(func(s *fState) { s.Fail = append(s.Fail, &fFail{Match: match, Stderr: stderr, Times: times}) })
}

// signIn writes the fake credentials, as gcloud auth login does.
func (f *fakeG) signIn() {
	_ = os.MkdirAll(f.G.Config, 0o700)
	if err := os.WriteFile(filepath.Join(f.G.Config, "credentials.db"), []byte("x"), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeG) calls() []fCall {
	b, _ := os.ReadFile(filepath.Join(f.dir, "calls.jsonl"))
	var out []fCall
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var c fCall
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// cmds returns the calls as command lines.
func (f *fakeG) cmds() []string {
	var out []string
	for _, c := range f.calls() {
		out = append(out, strings.Join(c.Args, " "))
	}
	return out
}

func (f *fakeG) resetCalls() { _ = os.Remove(filepath.Join(f.dir, "calls.jsonl")) }

// ---- a fake Resource Manager lien API ----

type fakeLienServer struct {
	mu    sync.Mutex
	liens []Lien
	auth  []string
	srv   *httptest.Server
	n     int
	fail  int // answer 403 this many times
}

func newLienServer(t *testing.T) *fakeLienServer {
	s := &fakeLienServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		if s.fail > 0 {
			s.fail--
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":403,"message":"Permission 'resourcemanager.projects.updateLiens' denied","status":"PERMISSION_DENIED"}}`)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/liens":
			var l []Lien
			for _, x := range s.liens {
				if x.Parent == r.URL.Query().Get("parent") {
					l = append(l, x)
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"liens": l})
		case r.Method == http.MethodPost && r.URL.Path == "/liens":
			var x Lien
			json.NewDecoder(r.Body).Decode(&x)
			s.n++
			x.Name = fmt.Sprintf("liens/p%d", s.n)
			s.liens = append(s.liens, x)
			json.NewEncoder(w).Encode(x)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/liens/"):
			var keep []Lien
			for _, x := range s.liens {
				if "/"+x.Name != r.URL.Path {
					keep = append(keep, x)
				}
			}
			s.liens = keep
			fmt.Fprint(w, "{}")
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (f *fakeG) cloud() *GcloudCloud {
	if f.lien == nil {
		f.lien = newLienServer(f.t)
	}
	return &GcloudCloud{G: f.G, Lien: &LienAPI{G: f.G, Base: f.lien.srv.URL + "/"}}
}
