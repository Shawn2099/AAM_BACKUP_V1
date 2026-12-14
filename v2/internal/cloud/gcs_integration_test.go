//go:build integration

// Trial-box only. Never run in CI and never with a production key.
//
// Required environment (all test-only; the key file lives outside the repo):
//   AAM_TEST_GCS_KEY_FILE  path to the test service-account key JSON (objectAdmin on the test bucket)
//   AAM_TEST_GCS_BUCKET    the test bucket name
//   AAM_TEST_GCS_PREFIX    optional; must start with "aam-v2-test" (default "aam-v2-test")
//   AAM_TEST_RCLONE        optional; rclone binary (default "rclone")
//   AAM_TEST_GOLDEN_DIR    optional; when set, the recorded rclone outputs are written there
//
// Run with: go test -tags integration -run TestINT_CLD ./internal/cloud/ -v
//
// INT-CLD-005 (noncurrent restore through the Cloud Console) is a manual acceptance step in
// docs/runbooks/gcs-noncurrent-restore.md (SPK-13). It has no automated Go test by design.

package cloud_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/cloud"
	"aam/internal/core/target"
)

// keyFileSecrets serves gcs_key_json from the test key file.
type keyFileSecrets struct{ path string }

func (k keyFileSecrets) Get(name string) (string, error) {
	if name != "gcs_key_json" {
		return "", fmt.Errorf("unexpected secret %q", name)
	}
	b, err := os.ReadFile(k.path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// staticSecrets serves one synthetic value (never a real key).
type staticSecrets struct{ val string }

func (s staticSecrets) Get(string) (string, error) { return s.val, nil }

type itEnv struct {
	keyFile string
	bucket  string
	prefix  string
	rclone  string
	golden  string
}

func loadItEnv(t *testing.T) itEnv {
	t.Helper()
	e := itEnv{
		keyFile: os.Getenv("AAM_TEST_GCS_KEY_FILE"),
		bucket:  os.Getenv("AAM_TEST_GCS_BUCKET"),
		prefix:  os.Getenv("AAM_TEST_GCS_PREFIX"),
		rclone:  os.Getenv("AAM_TEST_RCLONE"),
		golden:  os.Getenv("AAM_TEST_GOLDEN_DIR"),
	}
	if e.keyFile == "" || e.bucket == "" {
		t.Skip("trial box only: set AAM_TEST_GCS_KEY_FILE and AAM_TEST_GCS_BUCKET")
	}
	if e.prefix == "" {
		e.prefix = "aam-v2-test"
	}
	if !strings.HasPrefix(e.prefix, "aam-v2-test") {
		t.Fatalf("AAM_TEST_GCS_PREFIX must start with aam-v2-test, got %q", e.prefix)
	}
	if e.rclone == "" {
		e.rclone = "rclone"
	}
	return e
}

// newPrepared builds a GCS target for bucket/prefix and runs Prepare with the given secrets.
func newPrepared(t *testing.T, bucket, prefix string, secrets cloud.SecretGetter) *cloud.GCS {
	t.Helper()
	g := cloud.New(cloud.Options{
		Bucket:     bucket,
		Prefix:     prefix,
		SourceMode: "whole_drive",
		Secrets:    secrets,
	})
	if err := g.Prepare(context.Background(), nil, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if n := len(g.Env()); n != 3 {
		t.Fatalf("Env len = %d, want 3", n)
	}
	return g
}

type rcResult struct {
	Exit int
	Out  string
}

// runRclone runs the rclone binary with the target's env only (RCLONE_* inherited vars removed)
// and with --config pointing at a file that does not exist, so no config file can be read.
func runRclone(e itEnv, g *cloud.GCS, args ...string) (rcResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	dir, err := os.MkdirTemp("", "int-cld-noconf-")
	if err != nil {
		return rcResult{}, err
	}
	defer os.RemoveAll(dir)

	full := append([]string{"--config", filepath.Join(dir, "absent.conf")}, args...)
	cmd := exec.CommandContext(ctx, e.rclone, full...)
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "RCLONE_") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, g.Env()...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	exit := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return rcResult{}, err
		}
		exit = ee.ExitCode()
	}
	return rcResult{Exit: exit, Out: buf.String()}, nil
}

// recordGolden writes a recorded output when AAM_TEST_GOLDEN_DIR is set, and always logs it.
func recordGolden(t *testing.T, e itEnv, name, content string) {
	t.Helper()
	t.Logf("recorded %s:\n%s", name, content)
	if e.golden == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(e.golden, name), []byte(content), 0o644); err != nil {
		t.Errorf("write golden %s: %v", name, err)
	}
}

// TestINT_CLD_003_NoCheckBucketFlag: with an objectAdmin key, transfer (row 6) and marker write
// (row 14) must succeed with --gcs-no-check-bucket. Without the flag the outcome is recorded (SPK-12),
// not asserted, because that is the open question.
func TestINT_CLD_003_NoCheckBucketFlag(t *testing.T) {
	e := loadItEnv(t)
	run := fmt.Sprintf("int-cld-003-%d", time.Now().UnixNano())
	g := newPrepared(t, e.bucket, e.prefix+"/"+run, keyFileSecrets{e.keyFile})
	remote := g.Remote(target.Pass{})

	t.Cleanup(func() {
		// Guarded by the prefix check in loadItEnv: only aam-v2-test prefixes are purged.
		if _, err := runRclone(e, g, "purge", remote); err != nil {
			t.Errorf("cleanup purge: %v", err)
		}
	})

	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "probe.txt"), []byte("synthetic probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(src, "marker.json")
	if err := os.WriteFile(marker, []byte(`{"id":"synthetic"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	transferArgs := func(extra ...string) []string {
		base := []string{"sync", src, remote, "--max-delete", "0", "--check-first",
			"--transfers", "4", "--gcs-storage-class", "STANDARD", "--buffer-size", "64M"}
		return append(base, extra...)
	}

	// Row 6 with the flag: must succeed and the object must be listed.
	res, err := runRclone(e, g, transferArgs("--gcs-no-check-bucket")...)
	if err != nil {
		t.Fatalf("run transfer with flag: %v", err)
	}
	recordGolden(t, e, "transfer_gcs_with_flag.txt", res.Out)
	if res.Exit != 0 {
		t.Fatalf("transfer with --gcs-no-check-bucket: exit %d, want 0\n%s", res.Exit, res.Out)
	}
	ls, err := runRclone(e, g, "lsjson", remote)
	if err != nil || ls.Exit != 0 || !strings.Contains(ls.Out, "probe.txt") {
		t.Fatalf("lsjson after transfer: err=%v exit=%d out=%s", err, ls.Exit, ls.Out)
	}

	// Row 6 without the flag: recorded only (SPK-12).
	res, err = runRclone(e, g, transferArgs()...)
	if err != nil {
		t.Fatalf("run transfer without flag: %v", err)
	}
	recordGolden(t, e, "transfer_gcs_without_flag.txt", fmt.Sprintf("exit=%d\n%s", res.Exit, res.Out))

	// Row 14 (marker write, copyto) with the flag: must succeed.
	res, err = runRclone(e, g, "copyto", marker, remote+"/marker.json", "--gcs-no-check-bucket")
	if err != nil {
		t.Fatalf("run marker write with flag: %v", err)
	}
	if res.Exit != 0 {
		t.Fatalf("marker write with --gcs-no-check-bucket: exit %d, want 0\n%s", res.Exit, res.Out)
	}

	// Row 14 without the flag: recorded only (SPK-12).
	res, err = runRclone(e, g, "copyto", marker, remote+"/marker-noflag.json")
	if err != nil {
		t.Fatalf("run marker write without flag: %v", err)
	}
	recordGolden(t, e, "marker_write_without_flag.txt", fmt.Sprintf("exit=%d\n%s", res.Exit, res.Out))
}

// TestINT_CLD_004_BucketAndKeyGoldens records the rclone outputs for a missing bucket and a bad key
// (10 s13.3 goldens transfer_gcs_bucket404 and transfer_gcs_badkey) and checks the phrases that the
// transport classifier maps to AAM-CLD-06 and AAM-CLD-04 (10 s6.11 G8, G5).
func TestINT_CLD_004_BucketAndKeyGoldens(t *testing.T) {
	e := loadItEnv(t)

	t.Run("bucket404", func(t *testing.T) {
		missing := fmt.Sprintf("aam-v2-test-missing-%d", time.Now().UnixNano())
		g := newPrepared(t, missing, e.prefix, keyFileSecrets{e.keyFile})
		res, err := runRclone(e, g, "lsjson", "--max-depth", "1", g.Root())
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		recordGolden(t, e, "transfer_gcs_bucket404.txt", fmt.Sprintf("exit=%d\n%s", res.Exit, res.Out))
		if res.Exit == 0 {
			t.Fatalf("lsjson on missing bucket: exit 0, want non-zero\n%s", res.Out)
		}
		low := strings.ToLower(res.Out)
		if !(strings.Contains(low, "bucket does not exist") || strings.Contains(low, "bucket not found") ||
			strings.Contains(low, "notfound: bucket") || strings.Contains(low, "the specified bucket does not exist") ||
			strings.Contains(low, "directory not found")) { // real rclone v1.76.0 listing output for a missing bucket
			t.Fatalf("missing bucket output does not match G8 (AAM-CLD-06) phrases:\n%s", res.Out)
		}
	})

	t.Run("badkey", func(t *testing.T) {
		// Synthetic key: Prepare accepts the PEM framing, rclone cannot parse the body (G5, AAM-CLD-04).
		synthetic := `{"type":"service_account","client_email":"aam-test@example.invalid",` +
			`"private_key":"-----BEGIN PRIVATE KEY-----\nbm90LWEta2V5\n-----END PRIVATE KEY-----\n"}`
		g := newPrepared(t, e.bucket, e.prefix, staticSecrets{val: synthetic})
		res, err := runRclone(e, g, "lsjson", "--max-depth", "1", g.Root())
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		recordGolden(t, e, "transfer_gcs_badkey.txt", fmt.Sprintf("exit=%d\n%s", res.Exit, res.Out))
		if res.Exit == 0 {
			t.Fatalf("lsjson with bad key: exit 0, want non-zero\n%s", res.Out)
		}
		low := strings.ToLower(res.Out)
		if !(strings.Contains(low, "could not parse json key") || strings.Contains(low, "failed to parse credentials") ||
			strings.Contains(low, "error processing credentials") || strings.Contains(low, "private key should be a pem")) {
			t.Fatalf("bad key output does not match G5 (AAM-CLD-04) phrases:\n%s", res.Out)
		}
	})
}
