package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// GcloudCloud is the real Cloud: every Google step is a gcloud command (P309). The only steps that are not gcloud
// commands are the project liens (delete protection, lien.go): gcloud has them only in "gcloud alpha", and the kit's
// gcloud has no alpha component.
type GcloudCloud struct {
	G    *Gcloud
	Lien *LienAPI
}

// Our label on the project and on the cloud storage. Options 2 to 5 of the menu find the client's cloud storage by it.
const (
	LabelKey   = "aam"
	LabelValue = "backup"
	ourLabel   = LabelKey + "=" + LabelValue
)

func (c *GcloudCloud) run(ctx context.Context, args ...string) ([]byte, error) {
	return c.G.Run(ctx, args, RunOpt{})
}

func (c *GcloudCloud) runJSON(ctx context.Context, v any, args ...string) error {
	out, err := c.run(ctx, append(args, "--format=json")...)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(out))) == 0 {
		return nil
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("%s: gcloud gave an answer that the tool cannot read: %v", DisplayCmd(args), err)
	}
	return nil
}

// ---- error helpers ----

var httpCodeRe = regexp.MustCompile(`(?i)(?:HTTPError |Error |code[=:] ?|: )(\d{3})\b`)

// apiCode finds the HTTP status in a gcloud error ("HTTPError 403: ...", "... not found: 404."). 0 = none.
func apiCode(err error) int {
	if err == nil {
		return 0
	}
	s := errMessage(err)
	if m := httpCodeRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n >= 400 && n < 600 {
			return n
		}
	}
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "not_found") || strings.Contains(low, "notfound") || strings.Contains(low, "not found"):
		return 404
	case strings.Contains(low, "already_exists") || strings.Contains(low, "already exists"):
		return 409
	case strings.Contains(low, "permission_denied") || strings.Contains(low, "does not have permission") || strings.Contains(low, "does not have storage."):
		return 403
	}
	return 0
}

func isNotFound(err error) bool { return apiCode(err) == 404 }

// ---- Cloud ----

type gProject struct {
	ProjectID      string            `json:"projectId"`
	Name           string            `json:"name"`
	ProjectNumber  string            `json:"projectNumber"`
	LifecycleState string            `json:"lifecycleState"`
	Labels         map[string]string `json:"labels"`
}

func (c *GcloudCloud) listProjects(ctx context.Context) ([]gProject, error) {
	var ps []gProject
	err := c.runJSON(ctx, &ps, "projects", "list", "--filter=lifecycleState:ACTIVE")
	return ps, err
}

func (c *GcloudCloud) ListProjects(ctx context.Context) ([]ProjectInfo, error) {
	ps, err := c.listProjects(ctx)
	var out []ProjectInfo
	for _, p := range ps {
		out = append(out, ProjectInfo{ID: p.ProjectID, Name: p.Name})
	}
	return out, err
}

type gBilling struct {
	Name         string `json:"name"`
	DisplayName  string `json:"displayName"`
	Open         bool   `json:"open"`
	CurrencyCode string `json:"currencyCode"`
}

func (c *GcloudCloud) billingAccounts(ctx context.Context, open bool) ([]BillingAccount, error) {
	var bs []gBilling
	err := c.runJSON(ctx, &bs, "billing", "accounts", "list", "--filter=open="+strconv.FormatBool(open))
	var out []BillingAccount
	for _, b := range bs {
		out = append(out, BillingAccount{Name: b.Name, Display: b.DisplayName})
	}
	return out, err
}

func (c *GcloudCloud) ListBillingAccounts(ctx context.Context) ([]BillingAccount, error) {
	return c.billingAccounts(ctx, true)
}

func (c *GcloudCloud) ListClosedBillingAccounts(ctx context.Context) ([]BillingAccount, error) {
	return c.billingAccounts(ctx, false)
}

func (c *GcloudCloud) BucketAvailable(ctx context.Context, name string) (Availability, error) {
	_, err := c.run(ctx, "storage", "buckets", "describe", "gs://"+name, "--format=value(name)")
	switch {
	case err == nil:
		return BucketMine, nil
	case isNotFound(err):
		return BucketFree, nil
	case apiCode(err) == 403:
		return BucketTaken, nil
	}
	return BucketFree, err
}

func (c *GcloudCloud) ProjectExists(ctx context.Context, id string) (bool, error) {
	var p gProject
	err := c.runJSON(ctx, &p, "projects", "describe", id)
	if err == nil {
		if p.LifecycleState != "" && p.LifecycleState != "ACTIVE" {
			return false, hint(fmt.Errorf("The project %s is shut down (%s).", id, p.LifecycleState), ProblemByKey("deleted"))
		}
		return true, nil
	}
	low := strings.ToLower(err.Error())
	if c := apiCode(err); c == 404 || c == 403 || strings.Contains(low, "may not exist") {
		return false, nil
	}
	return false, err
}

func (c *GcloudCloud) CreateProject(ctx context.Context, id, displayName string) error {
	_, err := c.run(ctx, "projects", "create", id, "--name="+displayName, "--labels="+ourLabel)
	if err != nil {
		low := strings.ToLower(err.Error())
		if strings.Contains(low, "already in use") || strings.Contains(low, "already exists") || apiCode(err) == 409 {
			return hint(fmt.Errorf("The project ID %s is already used by another account.", id), ProblemByKey("project-taken"))
		}
		return err
	}
	return nil
}

func (c *GcloudCloud) ProjectBilling(ctx context.Context, project string) (string, error) {
	var bi struct {
		BillingAccountName string `json:"billingAccountName"`
		BillingEnabled     bool   `json:"billingEnabled"`
	}
	if err := c.runJSON(ctx, &bi, "billing", "projects", "describe", project); err != nil {
		return "", err
	}
	if !bi.BillingEnabled {
		return "", nil
	}
	return bi.BillingAccountName, nil
}

// billingID is the account ID without "billingAccounts/".
func billingID(name string) string { return strings.TrimPrefix(name, "billingAccounts/") }

func (c *GcloudCloud) LinkBilling(ctx context.Context, project, account string) error {
	_, err := c.run(ctx, "billing", "projects", "link", project, "--billing-account="+billingID(account))
	return err
}

func (c *GcloudCloud) EnableServices(ctx context.Context, project string, services []string) error {
	args := append([]string{"services", "enable"}, services...)
	_, err := c.run(ctx, append(args, "--project="+project)...)
	return err
}

// lifecycleFile writes the lifecycle rules for --lifecycle-file into the private configuration folder.
func (c *GcloudCloud) lifecycleFile(r Retention) (string, error) {
	js, err := LifecycleJSON(BuildLifecycle(r))
	if err != nil {
		return "", err
	}
	dir := filepath.Join(c.G.Config, "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "aam-lifecycle.json")
	return p, os.WriteFile(p, js, 0o600)
}

// BucketInfo is the cloud storage as Google describes it (storage buckets describe --raw: the JSON API shape).
type BucketInfo struct {
	Name         string            `json:"name"`
	Location     string            `json:"location"`
	StorageClass string            `json:"storageClass"`
	Labels       map[string]string `json:"labels"`
	ProjectNum   string            `json:"projectNumber"`
	Versioning   *struct {
		Enabled bool `json:"enabled"`
	} `json:"versioning"`
	Lifecycle *struct {
		Rule []Rule `json:"rule"`
	} `json:"lifecycle"`
	SoftDeletePolicy *struct {
		RetentionDurationSeconds string `json:"retentionDurationSeconds"`
	} `json:"softDeletePolicy"`
	IamConfiguration *struct {
		UniformBucketLevelAccess *struct {
			Enabled bool `json:"enabled"`
		} `json:"uniformBucketLevelAccess"`
		PublicAccessPrevention string `json:"publicAccessPrevention"`
	} `json:"iamConfiguration"`
}

func (b BucketInfo) VersioningOn() bool { return b.Versioning != nil && b.Versioning.Enabled }
func (b BucketInfo) SoftDeleteOff() bool {
	return b.SoftDeletePolicy == nil || b.SoftDeletePolicy.RetentionDurationSeconds == "" || b.SoftDeletePolicy.RetentionDurationSeconds == "0"
}
func (b BucketInfo) UniformOn() bool {
	return b.IamConfiguration != nil && b.IamConfiguration.UniformBucketLevelAccess != nil && b.IamConfiguration.UniformBucketLevelAccess.Enabled
}
func (b BucketInfo) PublicBlocked() bool {
	return b.IamConfiguration != nil && strings.EqualFold(b.IamConfiguration.PublicAccessPrevention, "enforced")
}
func (b BucketInfo) Rules() []Rule {
	if b.Lifecycle == nil {
		return nil
	}
	return b.Lifecycle.Rule
}

func (c *GcloudCloud) DescribeBucket(ctx context.Context, name string) (BucketInfo, error) {
	var b BucketInfo
	err := c.runJSON(ctx, &b, "storage", "buckets", "describe", "gs://"+name, "--raw")
	return b, err
}

func (c *GcloudCloud) EnsureBucket(ctx context.Context, project string, spec BucketSpec) (bool, error) {
	lc, err := c.lifecycleFile(spec.Ret)
	if err != nil {
		return false, err
	}
	created := false
	cur, err := c.DescribeBucket(ctx, spec.Name)
	switch {
	case err != nil && isNotFound(err):
		_, cerr := c.run(ctx, "storage", "buckets", "create", "gs://"+spec.Name,
			"--project="+project, "--location="+spec.Location, "--default-storage-class=STANDARD",
			"--uniform-bucket-level-access", "--public-access-prevention", "--soft-delete-duration=0",
			"--lifecycle-file="+lc, "--labels="+ourLabel)
		if cerr != nil {
			if apiCode(cerr) == 409 || strings.Contains(strings.ToLower(cerr.Error()), "not available") {
				return false, hint(fmt.Errorf("The cloud storage name %s is already used by someone else.", spec.Name), ProblemByKey("bucket-taken"))
			}
			return false, cerr
		}
		created = true
	case err != nil && apiCode(err) == 403:
		return false, hint(fmt.Errorf("The cloud storage name %s is already used by someone else.", spec.Name), ProblemByKey("bucket-taken"))
	case err != nil:
		return false, err
	default:
		if !strings.EqualFold(cur.Location, spec.Location) {
			return false, fmt.Errorf("The cloud storage %s exists in %s, not in %s. The location cannot change. Choose another name or the same location.", spec.Name, cur.Location, spec.Location)
		}
	}
	// Bring the cloud storage to our settings (also a new one: create has no versioning flag, and the same call is safe).
	if _, err := c.run(ctx, "storage", "buckets", "update", "gs://"+spec.Name,
		"--versioning", "--lifecycle-file="+lc, "--soft-delete-duration=0",
		"--uniform-bucket-level-access", "--public-access-prevention", "--update-labels="+ourLabel); err != nil {
		return created, err
	}
	return created, nil
}

func (c *GcloudCloud) EnsureServiceAccount(ctx context.Context, project, name, display string) (string, bool, error) {
	email := SAEmail(name, project)
	_, err := c.run(ctx, "iam", "service-accounts", "describe", email, "--project="+project, "--format=value(email)")
	if err == nil {
		return email, false, nil
	}
	if !isNotFound(err) {
		return "", false, err
	}
	_, err = c.run(ctx, "iam", "service-accounts", "create", name, "--display-name="+display, "--project="+project)
	if err != nil {
		if apiCode(err) == 409 { // made a moment ago
			return email, false, nil
		}
		return "", false, err
	}
	return email, true, nil
}

// Policy is the IAM policy of the cloud storage.
type Policy struct {
	Bindings []Binding `json:"bindings"`
}
type Binding struct {
	Role    string   `json:"role"`
	Members []string `json:"members"`
}

// Has says whether member has role.
func (p Policy) Has(member, role string) bool {
	for _, b := range p.Bindings {
		if b.Role == role {
			for _, m := range b.Members {
				if strings.EqualFold(m, member) {
					return true
				}
			}
		}
	}
	return false
}

func (c *GcloudCloud) BucketPolicy(ctx context.Context, bucket string) (Policy, error) {
	var p Policy
	err := c.runJSON(ctx, &p, "storage", "buckets", "get-iam-policy", "gs://"+bucket)
	return p, err
}

func (c *GcloudCloud) GrantBucketRole(ctx context.Context, bucket, member, role string) (bool, error) {
	p, err := c.BucketPolicy(ctx, bucket)
	if err != nil {
		return false, err
	}
	if p.Has(member, role) {
		return false, nil
	}
	if _, err := c.run(ctx, "storage", "buckets", "add-iam-policy-binding", "gs://"+bucket,
		"--member="+member, "--role="+role, "--format=none"); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveBucketRole removes one binding. It does nothing when the binding is not there.
func (c *GcloudCloud) RemoveBucketRole(ctx context.Context, bucket, member, role string) (bool, error) {
	p, err := c.BucketPolicy(ctx, bucket)
	if err != nil {
		return false, err
	}
	if !p.Has(member, role) {
		return false, nil
	}
	if _, err := c.run(ctx, "storage", "buckets", "remove-iam-policy-binding", "gs://"+bucket,
		"--member="+member, "--role="+role, "--format=none"); err != nil {
		return false, err
	}
	return true, nil
}

// CreateKey makes a new JSON key. gcloud writes it to stdout ("-"): it never touches the disk before the tool saves
// it with a user-only ACL, and it is never logged.
func (c *GcloudCloud) CreateKey(ctx context.Context, saEmail string) ([]byte, error) {
	out, err := c.G.Run(ctx, []string{"iam", "service-accounts", "keys", "create", "-", "--iam-account=" + saEmail, "--key-file-type=json"},
		RunOpt{Secret: true})
	if err != nil {
		if IsKeyCreationBlocked(err) {
			return nil, ErrKeyBlocked
		}
		return nil, err
	}
	if KeyIDOf(out) == "" {
		return nil, errors.New("gcloud made a key, but its answer is not a key file")
	}
	return out, nil
}

func (c *GcloudCloud) DeleteKey(ctx context.Context, saEmail, keyID string) error {
	_, err := c.run(ctx, "iam", "service-accounts", "keys", "delete", keyID, "--iam-account="+saEmail, "--quiet")
	return err
}

// KeyInfo is one user-managed key of the service account (no secret in it).
type KeyInfo struct {
	ID, Created, Expires string
}

func (c *GcloudCloud) ListKeys(ctx context.Context, saEmail string) ([]KeyInfo, error) {
	var ks []struct {
		Name            string `json:"name"`
		ValidAfterTime  string `json:"validAfterTime"`
		ValidBeforeTime string `json:"validBeforeTime"`
	}
	if err := c.runJSON(ctx, &ks, "iam", "service-accounts", "keys", "list", "--iam-account="+saEmail, "--managed-by=user"); err != nil {
		return nil, err
	}
	var out []KeyInfo
	for _, k := range ks {
		out = append(out, KeyInfo{ID: k.Name[strings.LastIndex(k.Name, "/")+1:], Created: k.ValidAfterTime, Expires: k.ValidBeforeTime})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created < out[j].Created })
	return out, nil
}

// ServiceAccountExists says whether the service account is there.
func (c *GcloudCloud) ServiceAccountExists(ctx context.Context, project, email string) (bool, error) {
	_, err := c.run(ctx, "iam", "service-accounts", "describe", email, "--project="+project, "--format=value(email)")
	if err == nil {
		return true, nil
	}
	if isNotFound(err) {
		return false, nil
	}
	return false, err
}

// EnsureLien puts the delete protection on the project (lien.go). It reports whether it made one.
func (c *GcloudCloud) EnsureLien(ctx context.Context, project string) (bool, error) {
	if c.Lien == nil {
		return false, errors.New("delete protection is not available")
	}
	return c.Lien.Ensure(ctx, project)
}

// ---- the check with the key file ----

// KeyStore is the cloud storage as AAM Backup sees it: gcloud storage commands with the key file only
// (auth/credential_file_override), not with the person's sign-in.
type KeyStore struct {
	G       *Gcloud
	KeyPath string
	Bucket  string
}

// NewKeyStore is the StoreFactory of the real tool.
func NewKeyStore(g *Gcloud) StoreFactory {
	return func(_ context.Context, _ []byte, keyPath, bucket, _ string) (ObjectStore, error) {
		if keyPath == "" {
			return nil, errors.New("no key file")
		}
		return &KeyStore{G: g, KeyPath: keyPath, Bucket: bucket}, nil
	}
}

func (s *KeyStore) opt() RunOpt {
	return RunOpt{Env: []string{"CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE=" + s.KeyPath}, Note: "with the key file " + filepath.Base(s.KeyPath)}
}

func (s *KeyStore) List(ctx context.Context) error {
	_, err := s.G.Run(ctx, []string{"storage", "objects", "list", "gs://" + s.Bucket, "--limit=1", "--format=value(name)"}, s.opt())
	return err
}

func (s *KeyStore) Write(ctx context.Context, name string, data []byte) (int64, error) {
	dir := filepath.Join(s.G.Config, "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	f := filepath.Join(dir, "aam-test-object.txt")
	if err := os.WriteFile(f, data, 0o600); err != nil {
		return 0, err
	}
	defer os.Remove(f)
	_, err := s.G.Run(ctx, []string{"storage", "cp", f, "gs://" + s.Bucket + "/" + name}, s.opt())
	return 0, err
}

func (s *KeyStore) Read(ctx context.Context, name string) ([]byte, error) {
	return s.G.Run(ctx, []string{"storage", "cat", "gs://" + s.Bucket + "/" + name}, s.opt())
}

// Delete removes the test object with all its versions (versioning is on: a plain delete would leave an old version).
func (s *KeyStore) Delete(ctx context.Context, name string, _ int64) error {
	_, err := s.G.Run(ctx, []string{"storage", "rm", "--all-versions", "gs://" + s.Bucket + "/" + name}, s.opt())
	return err
}

// ---- other reads for the menu ----

// BucketsOf lists the cloud storages of a project.
func (c *GcloudCloud) BucketsOf(ctx context.Context, project string) ([]BucketInfo, error) {
	var bs []BucketInfo
	err := c.runJSON(ctx, &bs, "storage", "buckets", "list", "--project="+project, "--raw")
	return bs, err
}

var duRe = regexp.MustCompile(`^\s*(\d+)`)

// SpaceUsed returns the bytes of the current versions and of all versions.
func (c *GcloudCloud) SpaceUsed(ctx context.Context, bucket string) (current, all int64, err error) {
	parse := func(out []byte) int64 {
		m := duRe.FindSubmatch(out)
		if m == nil {
			return -1
		}
		n, _ := strconv.ParseInt(string(m[1]), 10, 64)
		return n
	}
	o1, err := c.run(ctx, "storage", "du", "gs://"+bucket, "--summarize")
	if err != nil {
		return 0, 0, err
	}
	o2, err := c.run(ctx, "storage", "du", "gs://"+bucket, "--summarize", "--all-versions")
	if err != nil {
		return 0, 0, err
	}
	current, all = parse(o1), parse(o2)
	if current < 0 || all < 0 {
		return 0, 0, errors.New("gcloud storage du gave an answer that the tool cannot read")
	}
	return current, all, nil
}

// ProjectNumber returns the project number (the lien needs it).
func (c *GcloudCloud) Project(ctx context.Context, id string) (gProject, error) {
	var p gProject
	err := c.runJSON(ctx, &p, "projects", "describe", id)
	return p, err
}

// BillingCurrency returns the currency and the name of the billing account.
func (c *GcloudCloud) BillingAccount(ctx context.Context, account string) (gBilling, error) {
	var b gBilling
	err := c.runJSON(ctx, &b, "billing", "accounts", "describe", billingID(account))
	return b, err
}
