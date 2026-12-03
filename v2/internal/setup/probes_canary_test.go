package setup_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"aam/internal/cloud"
	"aam/internal/setup"
	"aam/internal/testsupport"
)

// canaryName is the unique, prefixed name of the NAS write canary (spec 20 s6.9 step 5).
var canaryName = regexp.MustCompile(`^\.aam-install-canary-[A-Za-z0-9]{8}\.tmp$`)

// validGCSKey is a service-account key that passes cloud key validation (no real credentials).
const validGCSKey = `{"type":"service_account","client_email":"aam-test@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nABC\n-----END PRIVATE KEY-----\n"}`

// mutatingOps keeps only the create and remove operations recorded by recordingFS.
func mutatingOps(ops []string) []string {
	var out []string
	for _, op := range ops {
		if strings.HasPrefix(op, "create ") || strings.HasPrefix(op, "remove ") {
			out = append(out, op)
		}
	}
	return out
}

// localListing returns the sorted names in the share folder on disk.
func localListing(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names
}

// TestSET110_CanaryCreatesReadsDeletesOneFile: the canary writes one uniquely named file,
// reads it back and deletes it; the share listing is identical before and after.
func TestSET110_CanaryCreatesReadsDeletesOneFile(t *testing.T) {
	f := newNASFixture(t)
	before := localListing(t, f.dir)

	res := setup.RunNASCanary(f.deps, testNASPath)
	if res.Fault != "" {
		t.Fatalf("canary Fault = %q, want none", res.Fault)
	}
	if !canaryName.MatchString(res.File) {
		t.Fatalf("canary File = %q, want a unique .aam-install-canary-<random8>.tmp name", res.File)
	}
	if after := localListing(t, f.dir); !slices.Equal(before, after) {
		t.Errorf("share listing changed: before %v, after %v", before, after)
	}
	want := []string{"create " + res.File, "remove " + res.File}
	if got := mutatingOps(f.fs.ops); !slices.Equal(got, want) {
		t.Errorf("mutating operations = %v, want create then remove of %s only", got, res.File)
	}
	if !slices.Contains(f.fs.ops, "read "+res.File) {
		t.Errorf("file was not read back: operations = %v", f.fs.ops)
	}
}

// TestSET111_CanaryNeverTouchesData: a share with 100 existing files, one named like the
// canary prefix, keeps every file unchanged; only the one new name is created and removed.
func TestSET111_CanaryNeverTouchesData(t *testing.T) {
	f := newNASFixture(t)
	type snap struct {
		body string
		mod  time.Time
	}
	seen := map[string]snap{}
	mtime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := 0; i < 99; i++ {
		name := fmt.Sprintf("data-%03d.dat", i)
		writeFixed(t, f.dir, name, fmt.Sprintf("payload-%03d", i), mtime)
		seen[name] = snap{fmt.Sprintf("payload-%03d", i), mtime}
	}
	writeFixed(t, f.dir, ".aam-install-canary-legacy.tmp", "not ours", mtime)
	seen[".aam-install-canary-legacy.tmp"] = snap{"not ours", mtime}

	res := setup.RunNASCanary(f.deps, testNASPath)
	if res.Fault != "" {
		t.Fatalf("canary Fault = %q, want none", res.Fault)
	}
	for name, want := range seen {
		body, err := os.ReadFile(filepath.Join(f.dir, name))
		if err != nil {
			t.Errorf("existing file %s was removed or unreadable: %v", name, err)
			continue
		}
		info, err := os.Stat(filepath.Join(f.dir, name))
		if err != nil {
			t.Errorf("stat %s: %v", name, err)
			continue
		}
		if string(body) != want.body || !info.ModTime().Equal(want.mod) {
			t.Errorf("existing file %s changed (body %q, mtime %v)", name, body, info.ModTime())
		}
	}
	want := []string{"create " + res.File, "remove " + res.File}
	if got := mutatingOps(f.fs.ops); !slices.Equal(got, want) {
		t.Errorf("mutating operations = %v, want only %v", got, want)
	}
}

// writeFixed writes a file and pins its modification time so changes are detectable.
func writeFixed(t *testing.T, dir, name, body string, mod time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", name, err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatalf("chtimes fixture %s: %v", name, err)
	}
}

// TestSET112_CanaryDenied: create is refused (access denied); AAM-NAS-03 and, with no NAS
// user in the answers, install exits 1 asking for a NAS user.
func TestSET112_CanaryDenied(t *testing.T) {
	t.Run("canary result", func(t *testing.T) {
		f := newNASFixture(t)
		f.fs.createErr = fmt.Errorf("create: %w", syscall.Errno(5))
		res := setup.RunNASCanary(f.deps, testNASPath)
		if res.Fault != "AAM-NAS-03" {
			t.Errorf("canary Fault = %q, want AAM-NAS-03", res.Fault)
		}
		if got := mutatingOps(f.fs.ops); len(got) != 1 || !strings.HasPrefix(got[0], "create ") {
			t.Errorf("mutating operations = %v, want the refused create only", got)
		}
	})
	t.Run("install exit without NAS user", func(t *testing.T) {
		f := newNASFixture(t)
		f.acceptShutdown()
		f.fs.createErr = fmt.Errorf("create: %w", syscall.Errno(5))
		r := f.run()
		if r.Canary.Fault != "AAM-NAS-03" {
			t.Errorf("canary Fault = %q, want AAM-NAS-03", r.Canary.Fault)
		}
		if r.Exit != 1 {
			t.Errorf("Exit = %d, want 1", r.Exit)
		}
		if !strings.Contains(r.Report, "provide a NAS user") {
			t.Errorf("report lacks %q: %q", "provide a NAS user", r.Report)
		}
	})
}

// TestSET113_CanaryPathErrorOrDeleteFails: a path error is AAM-NAS-07 (WARN, exit 0); a
// delete failure after a good create is a WARN naming the leftover file, exit 0.
func TestSET113_CanaryPathErrorOrDeleteFails(t *testing.T) {
	t.Run("path not found", func(t *testing.T) {
		f := newNASFixture(t)
		f.acceptShutdown()
		f.fs.createErr = fmt.Errorf("create: %w", syscall.Errno(3))
		r := f.run()
		if r.Canary.Fault != "AAM-NAS-07" {
			t.Errorf("canary Fault = %q, want AAM-NAS-07", r.Canary.Fault)
		}
		if r.Exit != 0 {
			t.Errorf("Exit = %d, want 0", r.Exit)
		}
	})
	t.Run("delete fails after create", func(t *testing.T) {
		f := newNASFixture(t)
		f.acceptShutdown()
		f.fs.removeErr = fmt.Errorf("remove: %w", syscall.Errno(32))
		r := f.run()
		if r.Exit != 0 {
			t.Errorf("Exit = %d, want 0", r.Exit)
		}
		if r.Canary.Leftover == "" || !canaryName.MatchString(r.Canary.Leftover) {
			t.Fatalf("canary Leftover = %q, want the canary file name", r.Canary.Leftover)
		}
		if !strings.Contains(r.Report, r.Canary.Leftover) && !strings.Contains(strings.Join(r.Warnings, "\n"), r.Canary.Leftover) {
			t.Errorf("WARN does not name the leftover file %s; report %q warnings %v", r.Canary.Leftover, r.Report, r.Warnings)
		}
	})
}

// TestSET114_CanarySkippedNASOff: port 445 closed; no create is attempted and a WARN is recorded.
func TestSET114_CanarySkippedNASOff(t *testing.T) {
	f := newNASFixture(t)
	f.fw.ScriptDial(testNASDial, false)
	r := f.run()

	if !r.Canary.Skipped {
		t.Error("canary Skipped = false, want true while the NAS is off")
	}
	if len(f.fs.ops) != 0 {
		t.Errorf("share operations = %v, want no create while the NAS is off", f.fs.ops)
	}
	if len(r.Warnings) == 0 {
		t.Error("no WARN recorded for the skipped canary")
	}
}

// newGCSFixture builds a cloud target over the fakerclone script with the given rules and key.
// It returns the target, the fakerclone binary, the calls file and a scratch dir.
func newGCSFixture(t *testing.T, key string, rules []testsupport.Rule) (*cloud.GCS, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	script := testsupport.Script{Rules: rules}.Write(t, dir)
	calls := filepath.Join(dir, "calls.jsonl")
	t.Setenv("AAM_FAKERCLONE_SCRIPT", script)
	t.Setenv("AAM_FAKERCLONE_CALLS", calls)
	g := cloud.New(cloud.Options{
		Bucket:  "aam-test-bucket",
		Prefix:  "install-probe-test",
		Secrets: memSecrets{"gcs_key_json": key},
		Log:     discardLog,
	})
	return g, testsupport.BuildFakerclone(t), calls, t.TempDir()
}

// okGCSRules is the happy script: list, marker write and marker delete all succeed.
func okGCSRules() []testsupport.Rule {
	return []testsupport.Rule{
		{Cmd: "lsjson", Exit: 0, Stdout: "[]"},
		{Cmd: "copyto", Exit: 0},
		{Cmd: "deletefile", Exit: 0},
	}
}

// TestSET115_GCSProbeOK: lsjson, copyto and deletefile succeed; the probe passes.
func TestSET115_GCSProbeOK(t *testing.T) {
	g, exe, calls, scratch := newGCSFixture(t, validGCSKey, okGCSRules())
	res := setup.RunGCSProbe(context.Background(), setup.ProbeDeps{RcloneExe: exe, Log: discardLog}, g, scratch)
	if res.Fault != "" {
		t.Fatalf("GCS probe Fault = %q, want none", res.Fault)
	}
	if res.Warn != "" {
		t.Errorf("GCS probe Warn = %q, want none", res.Warn)
	}
	seen := map[string]bool{}
	for _, c := range testsupport.Calls(t, calls) {
		if len(c.Argv) > 0 {
			seen[c.Argv[0]] = true
		}
	}
	for _, cmd := range []string{"lsjson", "copyto", "deletefile"} {
		if !seen[cmd] {
			t.Errorf("probe did not run %q (saw %v)", cmd, seen)
		}
	}
}

// assertProbeArgvOnly checks the recorded fakerclone argv: only lsjson at depth 1, the
// zero-byte marker copyto and the marker deletefile; no sync, copy, move or data listing.
func assertProbeArgvOnly(t *testing.T, calls []testsupport.Call) {
	t.Helper()
	for _, c := range calls {
		if len(c.Argv) == 0 {
			t.Fatal("empty recorded argv")
		}
		switch c.Argv[0] {
		case "lsjson":
			if !slices.Contains(c.Argv, "--max-depth") || !slices.Contains(c.Argv, "1") {
				t.Errorf("lsjson argv %v must list at most depth 1", c.Argv)
			}
		case "copyto":
			if len(c.Argv) < 3 || !strings.HasSuffix(c.Argv[1], "install-probe.json") || !strings.HasSuffix(c.Argv[2], ".aam-install-probe") {
				t.Errorf("copyto argv %v must write the zero-byte marker only", c.Argv)
			}
		case "deletefile":
			if len(c.Argv) < 2 || !strings.HasSuffix(c.Argv[1], ".aam-install-probe") {
				t.Errorf("deletefile argv %v must delete the marker only", c.Argv)
			}
		default:
			t.Errorf("probe ran %q; only lsjson, copyto and deletefile are allowed", c.Argv[0])
		}
	}
}

// TestSET116_GCSProbeRefused: each refusal maps to its AAM-CLD code; install exits 1 and the
// cloud target is not enqueued.
func TestSET116_GCSProbeRefused(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		rules []testsupport.Rule
		code  string
	}{
		{"bad key", `{"type":"user"}`, nil, "AAM-CLD-04"},
		{"401 on list", validGCSKey, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 1, Stderr: "googleapi: Error 401: Invalid Credentials"},
		}, "AAM-CLD-03"},
		{"bucket 404", validGCSKey, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 1, Stderr: "googleapi: Error 404: The specified bucket does not exist."},
		}, "AAM-CLD-06"},
		{"403 on write", validGCSKey, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 0, Stdout: "[]"},
			{Cmd: "copyto", Exit: 1, Stderr: "googleapi: Error 403: Caller does not have storage.objects.create access"},
		}, "AAM-CLD-05"},
		{"quota", validGCSKey, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 1, Stderr: "googleapi: quota exceeded for this project"},
		}, "AAM-CLD-07"},
		{"network", validGCSKey, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 1, Stderr: "dial tcp: lookup storage.googleapis.com: no such host"},
		}, "AAM-CLD-01"},
		{"tls inspection", validGCSKey, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 1, Stderr: "x509: certificate signed by unknown authority"},
		}, "AAM-CLD-02"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, exe, _, scratch := newGCSFixture(t, c.key, c.rules)
			deps := setup.ProbeDeps{RcloneExe: exe, Log: discardLog}
			r := setup.RunProbes(context.Background(), deps, setup.ProbeInput{GCS: g, ScratchDir: scratch})

			if r.GCS.Fault != c.code {
				t.Errorf("GCS Fault = %q, want %s", r.GCS.Fault, c.code)
			}
			if r.Exit != 1 {
				t.Errorf("Exit = %d, want 1", r.Exit)
			}
			if !r.CloudFailed {
				t.Error("CloudFailed = false, want true (no enqueue for cloud)")
			}
			// The install stops before the service exists (fail closed), so the fix is in the answers, not on
			// the dashboard Settings page.
			if !strings.Contains(r.Report, c.code) || !strings.Contains(r.Report, "run install again") {
				t.Errorf("report must name %s and say to run install again: %q", c.code, r.Report)
			}
		})
	}
}

// TestSET117_GCSProbeDeleteFails: the write succeeded but the marker delete is refused; the
// probe WARNs naming the object and the install continues.
func TestSET117_GCSProbeDeleteFails(t *testing.T) {
	rules := []testsupport.Rule{
		{Cmd: "lsjson", Exit: 0, Stdout: "[]"},
		{Cmd: "copyto", Exit: 0},
		{Cmd: "deletefile", Exit: 1, Stderr: "googleapi: Error 403: Forbidden"},
	}
	g, exe, _, scratch := newGCSFixture(t, validGCSKey, rules)
	deps := setup.ProbeDeps{RcloneExe: exe, Log: discardLog}

	res := setup.RunGCSProbe(context.Background(), deps, g, scratch)
	if res.Fault != "" {
		t.Errorf("GCS Fault = %q, want none (a delete failure is only a WARN)", res.Fault)
	}
	if !strings.Contains(res.Warn, ".aam-install-probe") {
		t.Errorf("GCS Warn = %q, want the leftover object named", res.Warn)
	}

	r := setup.RunProbes(context.Background(), deps, setup.ProbeInput{GCS: g, ScratchDir: scratch})
	if r.Exit != 0 || r.CloudFailed {
		t.Errorf("Exit = %d CloudFailed = %v, want install to continue (0, false)", r.Exit, r.CloudFailed)
	}
}

// TestSET118_ProbesNeverTouchData: the argv recorded for the happy, write-denied and
// delete-failed runs contains only lsjson, the marker copyto and the marker deletefile.
func TestSET118_ProbesNeverTouchData(t *testing.T) {
	scenarios := map[string][]testsupport.Rule{
		"ok": okGCSRules(),
		"delete refused": {
			{Cmd: "lsjson", Exit: 0, Stdout: "[]"},
			{Cmd: "copyto", Exit: 0},
			{Cmd: "deletefile", Exit: 1, Stderr: "googleapi: Error 403: Forbidden"},
		},
		"write refused": {
			{Cmd: "lsjson", Exit: 0, Stdout: "[]"},
			{Cmd: "copyto", Exit: 1, Stderr: "googleapi: Error 403: Caller does not have storage.objects.create access"},
		},
	}
	for name, rules := range scenarios {
		t.Run(name, func(t *testing.T) {
			g, exe, calls, scratch := newGCSFixture(t, validGCSKey, rules)
			setup.RunGCSProbe(context.Background(), setup.ProbeDeps{RcloneExe: exe, Log: discardLog}, g, scratch)
			recorded := testsupport.Calls(t, calls)
			if len(recorded) == 0 {
				t.Fatal("the probe ran no rclone command; lsjson is required")
			}
			assertProbeArgvOnly(t, recorded)
		})
	}
}

// TestINTSET011_RealNASCanaryAndGCSProbe is the trial-box integration test (env-gated).
// It needs the NAS share already connected (service identity or the operator) and a test
// prefix on the bucket. It writes and removes only the canary and marker objects.
//
//	AAM_INT_NAS_PATH          UNC test folder on the trial NAS share, e.g. \\nas\aam\aam-int-test
//	AAM_INT_NAS_RO_PATH       read-only UNC folder; expects AAM-NAS-03
//	AAM_INT_GCS_KEY_FILE      service-account key JSON for the trial bucket
//	AAM_INT_GCS_BAD_KEY_FILE key JSON that Google refuses; expects AAM-CLD-03 or AAM-CLD-04
//	AAM_INT_GCS_BUCKET        test bucket
//	AAM_INT_GCS_PREFIX        test prefix inside the bucket
//	AAM_INT_RCLONE_EXE        path to the bundled rclone.exe
func TestINTSET011_RealNASCanaryAndGCSProbe(t *testing.T) {
	nasPath := os.Getenv("AAM_INT_NAS_PATH")
	keyFile := os.Getenv("AAM_INT_GCS_KEY_FILE")
	bucket := os.Getenv("AAM_INT_GCS_BUCKET")
	rclone := os.Getenv("AAM_INT_RCLONE_EXE")
	if nasPath == "" || keyFile == "" || bucket == "" || rclone == "" {
		t.Skip("INT-SET-011 needs AAM_INT_NAS_PATH, AAM_INT_GCS_KEY_FILE, AAM_INT_GCS_BUCKET and AAM_INT_RCLONE_EXE (trial box, test prefix)")
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	deps := setup.ProbeDeps{FS: &setup.OSCanaryFS{}, RcloneExe: rclone, Log: discardLog}

	res := setup.RunNASCanary(deps, nasPath)
	if res.Fault != "" || res.Leftover != "" {
		t.Errorf("real canary: Fault %q Leftover %q, want a clean create and delete", res.Fault, res.Leftover)
	}

	g := cloud.New(cloud.Options{
		Bucket:  bucket,
		Prefix:  os.Getenv("AAM_INT_GCS_PREFIX"),
		Secrets: memSecrets{"gcs_key_json": string(key)},
		Log:     discardLog,
	})
	gres := setup.RunGCSProbe(context.Background(), deps, g, t.TempDir())
	if gres.Fault != "" {
		t.Errorf("real GCS probe Fault = %q, want none", gres.Fault)
	}

	if ro := os.Getenv("AAM_INT_NAS_RO_PATH"); ro != "" {
		if r := setup.RunNASCanary(deps, ro); r.Fault != "AAM-NAS-03" {
			t.Errorf("read-only share canary Fault = %q, want AAM-NAS-03", r.Fault)
		}
	}
	if bad := os.Getenv("AAM_INT_GCS_BAD_KEY_FILE"); bad != "" {
		badKey, err := os.ReadFile(bad)
		if err != nil {
			t.Fatalf("read bad key file: %v", err)
		}
		bg := cloud.New(cloud.Options{Bucket: bucket, Prefix: os.Getenv("AAM_INT_GCS_PREFIX"), Secrets: memSecrets{"gcs_key_json": string(badKey)}, Log: discardLog})
		if r := setup.RunGCSProbe(context.Background(), deps, bg, t.TempDir()); r.Fault != "AAM-CLD-03" && r.Fault != "AAM-CLD-04" {
			t.Errorf("bad key GCS Fault = %q, want AAM-CLD-03 or AAM-CLD-04", r.Fault)
		}
	}
}
