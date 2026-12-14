package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"cloud.google.com/go/iam"
	"cloud.google.com/go/storage"
	"golang.org/x/oauth2"
	"google.golang.org/api/cloudbilling/v1"
	crm "google.golang.org/api/cloudresourcemanager/v3"
	"google.golang.org/api/googleapi"
	iamv1 "google.golang.org/api/iam/v1"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
	"google.golang.org/api/serviceusage/v1"
)

// GoogleCloud is the real Cloud, signed in as the client's Google account.
type GoogleCloud struct {
	crm     *crm.Service
	billing *cloudbilling.APIService
	usage   *serviceusage.Service
	iam     *iamv1.Service
	gcs     *storage.Client
	poll    time.Duration
}

func NewGoogleCloud(ctx context.Context, ts oauth2.TokenSource) (*GoogleCloud, error) {
	o := option.WithTokenSource(ts)
	g := &GoogleCloud{poll: 2 * time.Second}
	var err error
	if g.crm, err = crm.NewService(ctx, o); err != nil {
		return nil, err
	}
	if g.billing, err = cloudbilling.NewService(ctx, o); err != nil {
		return nil, err
	}
	if g.usage, err = serviceusage.NewService(ctx, o); err != nil {
		return nil, err
	}
	if g.iam, err = iamv1.NewService(ctx, o); err != nil {
		return nil, err
	}
	if g.gcs, err = storage.NewClient(ctx, o); err != nil {
		return nil, err
	}
	return g, nil
}

func apiCode(err error) int {
	var ge *googleapi.Error
	if errors.As(err, &ge) {
		return ge.Code
	}
	return 0
}

// friendly adds the action to the error. Classify (problems.go) finds the plain fix.
func friendly(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", what, err)
}

func (g *GoogleCloud) ListProjects(ctx context.Context) ([]ProjectInfo, error) {
	var out []ProjectInfo
	err := g.crm.Projects.Search().Query("state:ACTIVE").Pages(ctx, func(r *crm.SearchProjectsResponse) error {
		for _, p := range r.Projects {
			out = append(out, ProjectInfo{ID: p.ProjectId, Name: p.DisplayName})
		}
		return nil
	})
	return out, friendly("List projects", err)
}

func (g *GoogleCloud) ListBillingAccounts(ctx context.Context) ([]BillingAccount, error) {
	var out []BillingAccount
	err := g.billing.BillingAccounts.List().Filter("open=true").Pages(ctx, func(r *cloudbilling.ListBillingAccountsResponse) error {
		for _, a := range r.BillingAccounts {
			out = append(out, BillingAccount{Name: a.Name, Display: a.DisplayName})
		}
		return nil
	})
	return out, friendly("List billing accounts", err)
}

func (g *GoogleCloud) ListClosedBillingAccounts(ctx context.Context) ([]BillingAccount, error) {
	var out []BillingAccount
	err := g.billing.BillingAccounts.List().Filter("open=false").Pages(ctx, func(r *cloudbilling.ListBillingAccountsResponse) error {
		for _, a := range r.BillingAccounts {
			out = append(out, BillingAccount{Name: a.Name, Display: a.DisplayName})
		}
		return nil
	})
	return out, friendly("List closed billing accounts", err)
}

func (g *GoogleCloud) BucketAvailable(ctx context.Context, name string) (Availability, error) {
	_, err := g.gcs.Bucket(name).Attrs(ctx)
	switch {
	case err == nil:
		return BucketMine, nil
	case errors.Is(err, storage.ErrBucketNotExist):
		return BucketFree, nil
	case apiCode(err) == 403:
		return BucketTaken, nil
	}
	return BucketFree, err
}

func (g *GoogleCloud) ProjectExists(ctx context.Context, id string) (bool, error) {
	_, err := g.crm.Projects.Get("projects/" + id).Context(ctx).Do()
	if err == nil {
		return true, nil
	}
	if c := apiCode(err); c == 404 || c == 403 {
		return false, nil
	}
	return false, friendly("Get project", err)
}

func (g *GoogleCloud) CreateProject(ctx context.Context, id, displayName string) error {
	op, err := g.crm.Projects.Create(&crm.Project{ProjectId: id, DisplayName: displayName}).Context(ctx).Do()
	if err != nil {
		if apiCode(err) == 409 {
			return hint(fmt.Errorf("The project ID %s is already used by another account.", id), ProblemByKey("project-taken"))
		}
		return friendly("Create project", err)
	}
	for !op.Done {
		if err := sleepCtx(ctx, g.poll); err != nil {
			return err
		}
		if op, err = g.crm.Operations.Get(op.Name).Context(ctx).Do(); err != nil {
			return friendly("Create project", err)
		}
	}
	if op.Error != nil {
		return fmt.Errorf("Create project: %s", op.Error.Message)
	}
	return nil
}

func (g *GoogleCloud) ProjectBilling(ctx context.Context, project string) (string, error) {
	bi, err := g.billing.Projects.GetBillingInfo("projects/" + project).Context(ctx).Do()
	if err != nil {
		return "", friendly("Read billing", err)
	}
	if !bi.BillingEnabled {
		return "", nil
	}
	return bi.BillingAccountName, nil
}

func (g *GoogleCloud) LinkBilling(ctx context.Context, project, account string) error {
	_, err := g.billing.Projects.UpdateBillingInfo("projects/"+project,
		&cloudbilling.ProjectBillingInfo{BillingAccountName: account}).Context(ctx).Do()
	return friendly("Link billing (needs the role Billing Account User on the account)", err)
}

func (g *GoogleCloud) EnableServices(ctx context.Context, project string, services []string) error {
	op, err := g.usage.Services.BatchEnable("projects/"+project, &serviceusage.BatchEnableServicesRequest{ServiceIds: services}).Context(ctx).Do()
	if err != nil {
		return friendly("Enable services", err)
	}
	for !op.Done {
		if err := sleepCtx(ctx, g.poll); err != nil {
			return err
		}
		if op, err = g.usage.Operations.Get(op.Name).Context(ctx).Do(); err != nil {
			return friendly("Enable services", err)
		}
	}
	if op.Error != nil {
		return fmt.Errorf("Enable services: %s", op.Error.Message)
	}
	return nil
}

func wantedAttrs(spec BucketSpec) storage.BucketAttrs {
	return storage.BucketAttrs{
		Location:                 spec.Location,
		StorageClass:             "STANDARD",
		VersioningEnabled:        true,
		UniformBucketLevelAccess: storage.UniformBucketLevelAccess{Enabled: true},
		PublicAccessPrevention:   storage.PublicAccessPreventionEnforced,
		Lifecycle:                ToStorage(BuildLifecycle(spec.Ret)),
		SoftDeletePolicy:         &storage.SoftDeletePolicy{RetentionDuration: 0},
	}
}

func (g *GoogleCloud) EnsureBucket(ctx context.Context, project string, spec BucketSpec) (bool, error) {
	b := g.gcs.Bucket(spec.Name)
	cur, err := b.Attrs(ctx)
	created := false
	switch {
	case errors.Is(err, storage.ErrBucketNotExist):
		a := wantedAttrs(spec)
		if err := b.Create(ctx, project, &a); err != nil {
			if apiCode(err) == 409 {
				return false, hint(fmt.Errorf("The cloud storage name %s is already used by someone else.", spec.Name), ProblemByKey("bucket-taken"))
			}
			return false, friendly("Create cloud storage", err)
		}
		created = true
	case err != nil:
		return false, friendly("Read cloud storage", err)
	default:
		if !strings.EqualFold(cur.Location, spec.Location) {
			return false, fmt.Errorf("The cloud storage %s exists in %s, not in %s. The location cannot change. Choose another name or the same location.", spec.Name, cur.Location, spec.Location)
		}
	}
	// Bring the bucket to the wanted settings (also for a new one: the same calls are safe).
	upd := storage.BucketAttrsToUpdate{
		VersioningEnabled:        true,
		Lifecycle:                &storage.Lifecycle{Rules: ToStorage(BuildLifecycle(spec.Ret)).Rules},
		UniformBucketLevelAccess: &storage.UniformBucketLevelAccess{Enabled: true},
		PublicAccessPrevention:   storage.PublicAccessPreventionEnforced,
		SoftDeletePolicy:         &storage.SoftDeletePolicy{RetentionDuration: 0},
	}
	if _, err := b.Update(ctx, upd); err != nil {
		return created, friendly("Set cloud storage settings", err)
	}
	return created, nil
}

func (g *GoogleCloud) EnsureServiceAccount(ctx context.Context, project, name, display string) (string, bool, error) {
	email := SAEmail(name, project)
	_, err := g.iam.Projects.ServiceAccounts.Get("projects/" + project + "/serviceAccounts/" + email).Context(ctx).Do()
	if err == nil {
		return email, false, nil
	}
	if apiCode(err) != 404 {
		return "", false, friendly("Read service account", err)
	}
	_, err = g.iam.Projects.ServiceAccounts.Create("projects/"+project, &iamv1.CreateServiceAccountRequest{
		AccountId:      name,
		ServiceAccount: &iamv1.ServiceAccount{DisplayName: display},
	}).Context(ctx).Do()
	if err != nil {
		if apiCode(err) == 409 { // made a moment ago
			return email, false, nil
		}
		return "", false, friendly("Create service account", err)
	}
	return email, true, nil
}

func (g *GoogleCloud) GrantBucketRole(ctx context.Context, bucket, member, role string) (bool, error) {
	h := g.gcs.Bucket(bucket).IAM()
	p, err := h.Policy(ctx)
	if err != nil {
		return false, friendly("Read cloud storage permissions", err)
	}
	if p.HasRole(member, iam.RoleName(role)) {
		return false, nil
	}
	p.Add(member, iam.RoleName(role))
	if err := h.SetPolicy(ctx, p); err != nil {
		return false, friendly("Set cloud storage permissions", err)
	}
	return true, nil
}

func (g *GoogleCloud) CreateKey(ctx context.Context, saEmail string) ([]byte, error) {
	k, err := g.iam.Projects.ServiceAccounts.Keys.Create(
		"projects/-/serviceAccounts/"+saEmail,
		&iamv1.CreateServiceAccountKeyRequest{KeyAlgorithm: "KEY_ALG_RSA_2048", PrivateKeyType: "TYPE_GOOGLE_CREDENTIALS_FILE"}).Context(ctx).Do()
	if err != nil {
		if IsKeyCreationBlocked(err) {
			return nil, ErrKeyBlocked
		}
		return nil, friendly("Create key", err)
	}
	return base64.StdEncoding.DecodeString(k.PrivateKeyData)
}

func (g *GoogleCloud) DeleteKey(ctx context.Context, saEmail, keyID string) error {
	_, err := g.iam.Projects.ServiceAccounts.Keys.Delete("projects/-/serviceAccounts/" + saEmail + "/keys/" + keyID).Context(ctx).Do()
	if err != nil {
		return friendly("Delete key", err)
	}
	return nil
}

// ---- the check, with the new key only ----

type gcsStore struct {
	c      *storage.Client
	bucket string
	prefix string
}

func NewStoreWithKey(ctx context.Context, key []byte, bucket, prefix string) (ObjectStore, error) {
	c, err := storage.NewClient(ctx, option.WithAuthCredentialsJSON(option.ServiceAccount, key))
	if err != nil {
		return nil, err
	}
	return &gcsStore{c, bucket, prefix}, nil
}

func (s *gcsStore) List(ctx context.Context) error {
	q := &storage.Query{}
	if s.prefix != "" {
		q.Prefix = s.prefix + "/"
	}
	it := s.c.Bucket(s.bucket).Objects(ctx, q)
	_, err := it.Next()
	if err == iterator.Done {
		return nil
	}
	return err
}

func (s *gcsStore) Write(ctx context.Context, name string, data []byte) (int64, error) {
	w := s.c.Bucket(s.bucket).Object(name).NewWriter(ctx)
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return 0, err
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return w.Attrs().Generation, nil
}

func (s *gcsStore) Read(ctx context.Context, name string) ([]byte, error) {
	r, err := s.c.Bucket(s.bucket).Object(name).NewReader(ctx)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (s *gcsStore) Delete(ctx context.Context, name string, gen int64) error {
	o := s.c.Bucket(s.bucket).Object(name)
	if gen != 0 {
		o = o.Generation(gen) // removes this version for good, leaves no old version
	}
	return o.Delete(ctx)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
