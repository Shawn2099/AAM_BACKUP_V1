//go:build livebox

package livebox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"aam/internal/core/target"
)

// ctEnv is the only rclone environment entry the lane adds. It turns the named remote aam_gcs into the local
// backend, so the GCS argv branch runs against a directory under the lane root (S-GO-8, no real GCS).
const ctEnv = "RCLONE_CONFIG_AAM_GCS_TYPE=local"

// CloudTarget is the harness stand-in for the GCS cloud target (cloud.GCS). Kind is "gcs", so the runner and
// audit take the GCS argv branch; the bucket is a local directory inside the lane root.
type CloudTarget struct {
	laneRoot  string
	bucketDir string
}

var _ target.Target = (*CloudTarget)(nil)

// NewCloudTarget returns the adapter for bucketDir. Both paths must be absolute and bucketDir must sit strictly
// under laneRoot; any other path is refused (fail closed).
func NewCloudTarget(laneRoot, bucketDir string) (*CloudTarget, error) {
	root, err := ctCleanAbs(laneRoot)
	if err != nil {
		return nil, fmt.Errorf("cloud target: lane root: %w", err)
	}
	bucket, err := ctCleanAbs(bucketDir)
	if err != nil {
		return nil, fmt.Errorf("cloud target: bucket dir: %w", err)
	}
	if !ctWithin(root, bucket) {
		return nil, fmt.Errorf("cloud target: bucket dir %q is not inside lane root %q", bucket, root)
	}
	return &CloudTarget{laneRoot: root, bucketDir: bucket}, nil
}

// Name is "cloud", the name the product gives its cloud target.
func (c *CloudTarget) Name() string { return "cloud" }

// Kind is "gcs", the kind the product gives its cloud target.
func (c *CloudTarget) Kind() string { return "gcs" }

// Root is the named-remote form of the lane bucket: aam_gcs:<lane bucket>.
func (c *CloudTarget) Root() string { return "aam_gcs:" + c.bucketDir }

// Remote is Root() for an empty FY, or aam_gcs:<lane bucket>\<FY>. An FY that is not a single path element
// yields "" so that rclone fails loudly instead of leaving the bucket.
func (c *CloudTarget) Remote(p target.Pass) string {
	if p.FY == "" {
		return c.Root()
	}
	dir, err := c.LocalPath(p)
	if err != nil {
		return ""
	}
	return "aam_gcs:" + dir
}

// LocalPath is the directory on disk behind Remote(p): the lane bucket, or its FY folder.
func (c *CloudTarget) LocalPath(p target.Pass) (string, error) {
	if p.FY == "" {
		return c.bucketDir, nil
	}
	if !ctLeafOK(p.Dir()) {
		return "", fmt.Errorf("cloud target: FY %q is not a single path element", p.Dir())
	}
	return filepath.Join(c.bucketDir, p.Dir()), nil
}

// MarkerPath is the identity marker of one pass: <LocalPath>\.AAM_TARGET_MOUNTED.
func (c *CloudTarget) MarkerPath(p target.Pass) (string, error) {
	dir, err := c.LocalPath(p)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, target.MarkerName), nil
}

// Env returns the rclone environment of the lane (a fresh slice on each call).
func (c *CloudTarget) Env() []string { return []string{ctEnv} }

// Prepare creates the lane bucket directory if it is missing. It holds no credentials.
func (c *CloudTarget) Prepare(_ context.Context, _ *slog.Logger, _ target.PrepareOptions) error {
	if err := os.MkdirAll(c.bucketDir, 0o755); err != nil {
		return &target.FaultError{Code: "AAM-CLD-04", Detail: "lane bucket cannot be created", Err: err}
	}
	return nil
}

// FreeBytes is -1, as for the product GCS target (not applicable).
func (c *CloudTarget) FreeBytes(_ context.Context) (int64, error) { return -1, nil }

// DestIsLocal is false: the destination is a named remote, as for GCS.
func (c *CloudTarget) DestIsLocal(_ context.Context, _ string) (bool, error) { return false, nil }

// Finish is a no-op, as for the product GCS target.
func (c *CloudTarget) Finish(_ context.Context, _ target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{Skipped: "not_applicable"}, nil
}

// RedactValues is empty: the lane holds no credentials.
func (c *CloudTarget) RedactValues() []string { return nil }

// ctCleanAbs requires an absolute path with no ".." element and returns it cleaned.
func ctCleanAbs(p string) (string, error) {
	if p == "" {
		return "", errors.New("empty path")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("path %q is not absolute", p)
	}
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '\\' || r == '/' }) {
		if part == ".." {
			return "", fmt.Errorf("path %q contains ..", p)
		}
	}
	return filepath.Clean(p), nil
}

// ctWithin reports whether p is strictly below root (case-insensitive, as on Windows).
func ctWithin(root, p string) bool {
	r := strings.ToLower(root)
	q := strings.ToLower(p)
	return strings.HasPrefix(q, r+string(filepath.Separator))
}

// ctLeafOK reports whether s is one path element: non-empty, no separator, not "." or "..", no drive colon.
func ctLeafOK(s string) bool {
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `\/:`) {
		return false
	}
	return filepath.Base(s) == s
}
