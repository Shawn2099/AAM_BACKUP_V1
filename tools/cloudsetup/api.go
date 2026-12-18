package main

import (
	"context"
	"errors"
	"strings"
)

// Plan is everything the person decided. It holds no secrets.
type Plan struct {
	Firm        string
	ProjectID   string
	ProjectName string // display name, used when the project is new
	NewProject  bool
	BillingName string // "billingAccounts/XXXXXX-XXXXXX-XXXXXX"
	BillingDesc string
	Bucket      string
	Location    string
	Prefix      string
	Ret         Retention
	SAName      string
	KeyPath     string
	SummaryPath string
}

type ProjectInfo struct{ ID, Name string }
type BillingAccount struct{ Name, Display string }

type Availability int

const (
	BucketFree Availability = iota
	BucketTaken
	BucketMine // exists and this sign-in can read it
)

type BucketSpec struct {
	Name, Location string
	Ret            Retention
}

// Cloud is the set of Google calls that the setup needs. The real version is
// in cloud_gcloud.go (gcloud commands). Tests use a fake.
type Cloud interface {
	ListProjects(ctx context.Context) ([]ProjectInfo, error)
	ListBillingAccounts(ctx context.Context) ([]BillingAccount, error) // open accounts only
	ListClosedBillingAccounts(ctx context.Context) ([]BillingAccount, error)
	BucketAvailable(ctx context.Context, name string) (Availability, error)

	ProjectExists(ctx context.Context, id string) (bool, error)
	CreateProject(ctx context.Context, id, displayName string) error
	ProjectBilling(ctx context.Context, project string) (account string, err error)
	LinkBilling(ctx context.Context, project, account string) error
	EnableServices(ctx context.Context, project string, services []string) error
	// EnsureBucket creates the bucket, or brings an existing bucket to the
	// wanted settings. It reports whether it was created.
	EnsureBucket(ctx context.Context, project string, spec BucketSpec) (created bool, err error)
	// EnsureServiceAccount returns the e-mail and whether it was created.
	EnsureServiceAccount(ctx context.Context, project, name, display string) (email string, created bool, err error)
	// GrantBucketRole adds a bucket-level binding. It reports whether it changed anything.
	GrantBucketRole(ctx context.Context, bucket, member, role string) (changed bool, err error)
	// CreateKey makes a new JSON key. The bytes are secret.
	CreateKey(ctx context.Context, saEmail string) ([]byte, error)
	// DeleteKey deletes one key of the service account again (keyID is "private_key_id" of the key file). It is used
	// when the key was made but the key file could not be saved, so that no key is left in Google without a copy.
	DeleteKey(ctx context.Context, saEmail, keyID string) error
	// EnsureLien puts the delete protection (a lien) on the project. It reports whether it made one.
	EnsureLien(ctx context.Context, project string) (bool, error)
}

// ObjectStore is the bucket as AAM Backup sees it: with the new key only.
type ObjectStore interface {
	List(ctx context.Context) error
	Write(ctx context.Context, name string, data []byte) (generation int64, err error)
	Read(ctx context.Context, name string) ([]byte, error)
	Delete(ctx context.Context, name string, generation int64) error
}

// StoreFactory opens a bucket with a service-account key. keyPath is the saved key file (gcloud reads it there).
type StoreFactory func(ctx context.Context, keyJSON []byte, keyPath, bucket, prefix string) (ObjectStore, error)

// FileWriter saves the key file with a user-only ACL.
type FileWriter func(path string, data []byte) error

var (
	RequiredServices = []string{"storage.googleapis.com", "iam.googleapis.com"}
	RoleObjectAdmin  = "roles/storage.objectAdmin"

	// The roles for people (P309), all on THIS cloud storage only, never on the project.
	// A viewer can see and download: objectViewer (list and read the files) and legacyBucketReader (read the cloud
	// storage itself, which the Google Cloud console needs to open it). An admin has full control of this cloud storage.
	RolesViewer = []string{"roles/storage.objectViewer", "roles/storage.legacyBucketReader"}
	RolesAdmin  = []string{"roles/storage.admin"}
)

// IsKeyCreationBlocked finds the organization policy
// iam.disableServiceAccountKeyCreation in an error text.
func IsKeyCreationBlocked(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "disableserviceaccountkeycreation") ||
		strings.Contains(s, "key creation is not allowed") ||
		(strings.Contains(s, "failed_precondition") && strings.Contains(s, "organization policy")) ||
		(strings.Contains(s, "failedprecondition") && strings.Contains(s, "organization policy"))
}

var ErrKeyBlocked = errors.New("Your Google organization blocks service account keys (organization policy iam.disableServiceAccountKeyCreation).")
