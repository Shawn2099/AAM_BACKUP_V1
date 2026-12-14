//go:build livebox

package livebox

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"aam/internal/core/target"
)

// cldLane returns a fresh lane root and a bucket directory strictly inside it.
func cldLane(t *testing.T) (lane, bucket string) {
	t.Helper()
	lane = t.TempDir()
	return lane, filepath.Join(lane, "bucket")
}

// LB-CLD-01: the Root, Remote, LocalPath and MarkerPath shapes, with and without an FY.
func TestLBCLD01_RootRemoteAndMarkerShapes(t *testing.T) {
	lane, bucket := cldLane(t)
	ct, err := NewCloudTarget(lane, bucket)
	if err != nil {
		t.Fatalf("NewCloudTarget: %v", err)
	}
	if ct.Name() != "cloud" {
		t.Errorf("Name() = %q, want %q", ct.Name(), "cloud")
	}
	if ct.Kind() != "gcs" {
		t.Errorf("Kind() = %q, want %q (runner and audit take the GCS argv branch)", ct.Kind(), "gcs")
	}
	if got, want := ct.Root(), "aam_gcs:"+bucket; got != want {
		t.Errorf("Root() = %q, want %q", got, want)
	}

	// Empty FY: the whole lane bucket.
	if got, want := ct.Remote(target.Pass{}), "aam_gcs:"+bucket; got != want {
		t.Errorf("Remote(empty FY) = %q, want %q", got, want)
	}
	local, err := ct.LocalPath(target.Pass{})
	if err != nil || local != bucket {
		t.Errorf("LocalPath(empty FY) = %q, %v; want %q, nil", local, err, bucket)
	}
	marker, err := ct.MarkerPath(target.Pass{})
	if err != nil {
		t.Fatalf("MarkerPath(empty FY): %v", err)
	}
	if want := filepath.Join(bucket, target.MarkerName); marker != want {
		t.Errorf("MarkerPath(empty FY) = %q, want %q", marker, want)
	}

	// Named FY: one folder under the bucket.
	fyDir := filepath.Join(bucket, "FY2027")
	if got, want := ct.Remote(target.Pass{FY: "FY2027", PassOrder: 0}), "aam_gcs:"+fyDir; got != want {
		t.Errorf("Remote(FY2027) = %q, want %q", got, want)
	}
	local, err = ct.LocalPath(target.Pass{FY: "FY2027"})
	if err != nil || local != fyDir {
		t.Errorf("LocalPath(FY2027) = %q, %v; want %q, nil", local, err, fyDir)
	}
	marker, err = ct.MarkerPath(target.Pass{FY: "FY2027"})
	if err != nil {
		t.Fatalf("MarkerPath(FY2027): %v", err)
	}
	if want := filepath.Join(fyDir, target.MarkerName); marker != want {
		t.Errorf("MarkerPath(FY2027) = %q, want %q", marker, want)
	}
}

// LB-CLD-02: the env entry, the inert methods (no GCS behaviour), Prepare, and refusal of a bad FY.
func TestLBCLD02_EnvPrepareAndInertMethods(t *testing.T) {
	lane, bucket := cldLane(t)
	ct, err := NewCloudTarget(lane, bucket)
	if err != nil {
		t.Fatalf("NewCloudTarget: %v", err)
	}

	env := ct.Env()
	if len(env) != 1 || env[0] != "RCLONE_CONFIG_AAM_GCS_TYPE=local" {
		t.Fatalf("Env() = %q, want exactly [RCLONE_CONFIG_AAM_GCS_TYPE=local]", env)
	}
	env[0] = "RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage"
	if again := ct.Env(); again[0] != "RCLONE_CONFIG_AAM_GCS_TYPE=local" {
		t.Errorf("Env() returned a shared slice: second call gave %q", again)
	}
	for _, e := range ct.Env() {
		if e == "RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage" {
			t.Errorf("Env() must never name the real GCS backend (S-GO-8)")
		}
	}

	if err := ct.Prepare(context.Background(), slog.Default(), target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if fi, err := os.Stat(bucket); err != nil || !fi.IsDir() {
		t.Fatalf("Prepare did not create the lane bucket %q: %v", bucket, err)
	}
	if err := ct.Prepare(context.Background(), slog.Default(), target.PrepareOptions{}); err != nil {
		t.Errorf("second Prepare on an existing bucket: %v", err)
	}

	free, err := ct.FreeBytes(context.Background())
	if err != nil || free != -1 {
		t.Errorf("FreeBytes() = %d, %v; want -1, nil (not applicable for GCS)", free, err)
	}
	local, err := ct.DestIsLocal(context.Background(), "aam_gcs:x")
	if err != nil || local {
		t.Errorf("DestIsLocal() = %v, %v; want false, nil", local, err)
	}
	res, err := ct.Finish(context.Background(), target.FinishInput{OK: true})
	if err != nil || res.Skipped != "not_applicable" {
		t.Errorf("Finish() = %+v, %v; want Skipped not_applicable, nil", res, err)
	}
	if rv := ct.RedactValues(); len(rv) != 0 {
		t.Errorf("RedactValues() = %q; the lane holds no credentials, want empty", rv)
	}

	// An FY that is not one path element must give no remote and no path (fail loudly, never the bucket).
	for _, fy := range []string{"..", ".", "a\\b", "a/b", "C:x", "a/../b"} {
		if got := ct.Remote(target.Pass{FY: fy}); got != "" {
			t.Errorf("Remote(FY %q) = %q, want \"\"", fy, got)
		}
		if _, err := ct.LocalPath(target.Pass{FY: fy}); err == nil {
			t.Errorf("LocalPath(FY %q) accepted a non-leaf FY", fy)
		}
		if _, err := ct.MarkerPath(target.Pass{FY: fy}); err == nil {
			t.Errorf("MarkerPath(FY %q) accepted a non-leaf FY", fy)
		}
	}
}

// LB-CLD-03: the adapter refuses any bucket that is not strictly inside the lane root, and any relative,
// empty or ".."-bearing path. Nothing is returned on refusal (fail closed).
func TestLBCLD03_RefusesBucketOutsideLane(t *testing.T) {
	base := t.TempDir()
	lane := filepath.Join(base, "lane")
	sibling := filepath.Join(base, "lane2", "bucket")

	refuse := []struct {
		name, lane, bucket string
	}{
		{"bucket equals lane root", lane, lane},
		{"bucket is the parent of the lane", lane, base},
		{"bucket is a prefix sibling", lane, sibling},
		{"bucket escapes with ..", lane, filepath.Join(lane, "..", "other")},
		{"bucket has .. in the middle", lane, lane + `\x\..\..\etc`},
		{"bucket is relative", lane, "bucket"},
		{"lane is relative", "lane", filepath.Join(lane, "bucket")},
		{"bucket is empty", lane, ""},
		{"lane is empty", "", filepath.Join(lane, "bucket")},
	}
	for _, tc := range refuse {
		ct, err := NewCloudTarget(tc.lane, tc.bucket)
		if err == nil {
			t.Errorf("%s: NewCloudTarget(%q, %q) accepted it", tc.name, tc.lane, tc.bucket)
		}
		if ct != nil {
			t.Errorf("%s: a refused constructor returned a target", tc.name)
		}
	}

	// Accepted: strictly below the lane, any depth, and the drive-letter case may differ (Windows paths).
	ok := []string{
		filepath.Join(lane, "bucket"),
		filepath.Join(lane, "deep", "er", "bucket"),
		lane + `\bucket`,
	}
	for _, b := range ok {
		if _, err := NewCloudTarget(lane, b); err != nil {
			t.Errorf("NewCloudTarget(%q, %q) refused a bucket inside the lane: %v", lane, b, err)
		}
	}
	if _, err := NewCloudTarget(lane, filepath.Join(lane, "Bucket")); err != nil {
		t.Errorf("case-different bucket under the lane refused: %v", err)
	}
}
