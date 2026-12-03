package setup_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/password"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/winsys"
)

// okProbes is a probe run with nothing found: no port is dialled and no tool is started.
func okProbes(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport {
	return setup.ProbeReport{Report: "cloud probe ok\n"}
}

// Test passwords (no real credentials).
const (
	testAdminPW  = "admin-pass-1234"
	testViewerPW = "viewer-pass-5678"
)

// installFixture is a fresh machine: no config.toml, a source folder, fake Windows and a fake cipher.
type installFixture struct {
	base string
	p    paths.Paths
	src  string
	fw   *fakeWin
	sec  *secrets.Store
}

func newInstallFixture(t *testing.T) *installFixture {
	t.Helper()
	base := t.TempDir()
	f := &installFixture{
		base: base,
		p:    paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin")),
		src:  filepath.Join(base, "Data"),
		fw:   &fakeWin{elevated: true, users: map[string]bool{}, svcState: winsys.StateStopped},
	}
	if err := os.MkdirAll(f.src, 0o750); err != nil {
		t.Fatal(err)
	}
	f.sec = secrets.Open(f.p.Secrets(), fakeCipher{})
	return f
}

// minimalAnswers is a valid answers set without a NAS.
func (f *installFixture) minimalAnswers() setup.Answers {
	return setup.Answers{
		FirmName: "Test Firm", SourceMode: "whole_drive", SourcePath: f.src, CloudBucket: "aam-test",
		SMTPUsername: "a@example.test", Alerts: []string{"ops@example.test"}, SMTPPassword: "abcdefghijklmnop",
	}
}

// install writes a as the answers file and runs Install with the given probe seam.
func (f *installFixture) install(t *testing.T, a setup.Answers, probes func(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport) setup.Result {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	ans := filepath.Join(f.base, "answers.json")
	if err := os.WriteFile(ans, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return setup.Install(context.Background(), setup.Deps{Win: f.fw, Paths: f.p, Secrets: f.sec, Probes: probes},
		setup.Options{AnswersPath: ans, Quiet: true})
}

func openTool(t *testing.T, p paths.Paths) *store.DB {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeTool, Root: p.Root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func writeKeyFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "key.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestAnswersValidateSecretsTable: the secret keys pass the secrets store's and set-password's rules.
func TestAnswersValidateSecretsTable(t *testing.T) {
	absKey := filepath.Join(t.TempDir(), "key.json")
	cases := []struct {
		name string
		mod  func(*setup.Answers)
		want string // "" = valid; else a part of the error
	}{
		{"minimal", func(*setup.Answers) {}, ""},
		{"admin and viewer", func(a *setup.Answers) { a.AdminPassword, a.ViewerPassword = testAdminPW, testViewerPW }, ""},
		{"viewer only", func(a *setup.Answers) { a.ViewerPassword = testViewerPW }, ""},
		{"admin too short", func(a *setup.Answers) { a.AdminPassword = "short" }, "admin_password is not accepted"},
		{"admin control char", func(a *setup.Answers) { a.AdminPassword = "admin-pass-12\t34" }, "admin_password is not accepted"},
		{"admin too long", func(a *setup.Answers) { a.AdminPassword = strings.Repeat("a", password.PasswordMaxLength+1) }, "admin_password is not accepted"},
		{"viewer too short", func(a *setup.Answers) { a.ViewerPassword = "short" }, "viewer_password is not accepted"},
		{"viewer equals admin", func(a *setup.Answers) { a.AdminPassword, a.ViewerPassword = testAdminPW, testAdminPW }, "must be different"},
		{"gcs key json", func(a *setup.Answers) { a.GCSKeyJSON = validGCSKey }, ""},
		{"gcs key file", func(a *setup.Answers) { a.GCSKeyFile = absKey }, ""},
		{"both gcs keys", func(a *setup.Answers) { a.GCSKeyJSON, a.GCSKeyFile = validGCSKey, absKey }, "give only one"},
		{"relative key file", func(a *setup.Answers) { a.GCSKeyFile = "key.json" }, "absolute path"},
		{"gcs key not a service account", func(a *setup.Answers) { a.GCSKeyJSON = `{"type":"user"}` }, "gcs_key_json"},
		{"gcs key not json", func(a *setup.Answers) { a.GCSKeyJSON = "not json" }, "gcs_key_json"},
		{"smtp password only spaces", func(a *setup.Answers) { a.SMTPPassword = "   " }, "smtp_password"},
		{"nas password with NUL", func(a *setup.Answers) {
			a.NASPath, a.NASUsername, a.NASPassword = `\\nas\share\main`, "u", "a\x00b"
		}, "nas_password"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := setup.Answers{FirmName: "F", SourcePath: `D:\Data`, CloudBucket: "b", SMTPPassword: "abcdefghijklmnop"}
			c.mod(&a)
			err := a.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("Validate: %v, want nil", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("Validate: %v, want an error with %q", err, c.want)
			}
			if err != nil {
				for _, secret := range []string{a.AdminPassword, a.ViewerPassword, a.NASPassword} {
					if len(secret) >= 8 && strings.Contains(err.Error(), secret) {
						t.Fatalf("error %q contains a password", err)
					}
				}
			}
		})
	}
}

// TestParseAnswersRefusesUnknownKey: a misspelt key is an error, not a silently dropped value.
func TestParseAnswersRefusesUnknownKey(t *testing.T) {
	raw := `{"firm_name":"F","source_path":"D:\\Data","cloud_bucket":"b","admin_pasword":"admin-pass-1234"}`
	_, err := setup.ParseAnswers([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "admin_pasword") {
		t.Fatalf("ParseAnswers: %v, want unknown field admin_pasword", err)
	}
	if strings.Contains(err.Error(), "admin-pass-1234") {
		t.Fatalf("error %q contains the value", err)
	}
	if _, err := setup.ParseAnswers([]byte(`{"firm_name":"F","source_path":"D:\\Data","cloud_bucket":"b"} {}`)); err == nil {
		t.Fatal("ParseAnswers accepted trailing data")
	}
}

// TestAnswersSampleMatchesStruct: docs/answers.sample.json has exactly the keys of Answers and parses.
func TestAnswersSampleMatchesStruct(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "answers.sample.json"))
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	rt := reflect.TypeOf(setup.Answers{})
	for i := 0; i < rt.NumField(); i++ {
		want[strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	for k := range keys {
		if !want[k] {
			t.Errorf("sample key %q is not an answers key", k)
		}
	}
	for k := range want {
		if _, ok := keys[k]; !ok {
			t.Errorf("answers key %q is missing from the sample", k)
		}
	}
	// The sample parses and validates (it is never passed to ReadAnswers, which deletes its file).
	if _, err := setup.ParseAnswers(raw); err != nil {
		t.Fatalf("sample does not validate: %v", err)
	}
}

// TestReadAnswersKeyFile: gcs_key_file is read into the key, and the key file stays where it was.
func TestReadAnswersKeyFile(t *testing.T) {
	cases := []struct {
		name string
		path func(t *testing.T) string
		want string
	}{
		{"valid", func(t *testing.T) string { return writeKeyFile(t, validGCSKey) }, ""},
		{"missing", func(t *testing.T) string { return filepath.Join(t.TempDir(), "nope.json") }, "cannot be read"},
		{"folder", func(t *testing.T) string { return t.TempDir() }, "not a file"},
		{"not a key", func(t *testing.T) string { return writeKeyFile(t, `{"type":"authorized_user"}`) }, "service-account"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kp := c.path(t)
			a := setup.Answers{FirmName: "F", SourcePath: `D:\Data`, CloudBucket: "b", GCSKeyFile: kp}
			b, _ := json.Marshal(a)
			ans := filepath.Join(t.TempDir(), "answers.json")
			if err := os.WriteFile(ans, b, 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := setup.ReadAnswers(ans)
			if c.want != "" {
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("ReadAnswers: %v, want %q", err, c.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.GCSKeyJSON != validGCSKey {
				t.Fatalf("GCSKeyJSON not loaded from the key file")
			}
			if _, err := os.Stat(kp); err != nil {
				t.Fatalf("key file removed: %v", err)
			}
		})
	}
}

// TestInstallSetsDashboardPasswords: the admin and viewer hashes are stored as set-password stores them, and no
// password reaches config.toml or the report.
func TestInstallSetsDashboardPasswords(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.AdminPassword, a.ViewerPassword = testAdminPW, testViewerPW
	res := f.install(t, a, okProbes)
	if res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	db := openTool(t, f.p)
	for key, pw := range map[string]string{store.KeyAdminHash: testAdminPW, store.KeyViewerHash: testViewerPW} {
		h, _, err := db.GetSetting(context.Background(), key)
		if err != nil || h == "" {
			t.Fatalf("%s = %q, %v", key, h, err)
		}
		if ok, err := password.Verify(h, pw); err != nil || !ok {
			t.Fatalf("%s does not verify its password: %v %v", key, ok, err)
		}
	}
	cfgRaw, err := os.ReadFile(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	for _, pw := range []string{testAdminPW, testViewerPW} {
		if strings.Contains(string(cfgRaw), pw) || strings.Contains(res.Report, pw) {
			t.Fatal("a dashboard password is in config.toml or the report")
		}
	}
	if !strings.Contains(res.Report, "dashboard_password: done (admin, viewer set)") {
		t.Fatalf("report:\n%s", res.Report)
	}
}

// TestInstallWithoutAdminPassword: install goes on and the report says how to set it.
func TestInstallWithoutAdminPassword(t *testing.T) {
	f := newInstallFixture(t)
	res := f.install(t, f.minimalAnswers(), okProbes)
	if res.Exit != 0 || !strings.Contains(res.Report, "aam set-password admin") {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
}

// TestInstallAdminMustDifferFromStoredViewer: as in set-password, the admin password may not be the stored
// viewer password.
func TestInstallAdminMustDifferFromStoredViewer(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.AdminPassword, a.ViewerPassword = testAdminPW, testViewerPW
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	b := f.minimalAnswers()
	b.AdminPassword = testViewerPW
	res := f.install(t, b, okProbes)
	if res.Exit != 1 || !strings.Contains(res.Report, "must be different") || strings.Contains(res.Report, testViewerPW) {
		t.Fatalf("re-install with admin = stored viewer: exit %d\n%s", res.Exit, res.Report)
	}
}

// TestInstallKeyFileStored: the key file's content goes to the secrets store; the file is kept.
func TestInstallKeyFileStored(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.GCSKeyFile = writeKeyFile(t, validGCSKey)
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	if v, err := f.sec.Get(secrets.NameGCSKeyJSON); err != nil || v != validGCSKey {
		t.Fatalf("stored key = %q, %v", v, err)
	}
	if _, err := os.Stat(a.GCSKeyFile); err != nil {
		t.Fatalf("key file: %v", err)
	}
	if raw, _ := os.ReadFile(f.p.Config()); strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatal("the key is in config.toml")
	}
}

// TestInstallFirstWithoutAnswers: no config.toml and no --answers is a usage error that names the answers
// file, not a config load failure; nothing is created.
func TestInstallFirstWithoutAnswers(t *testing.T) {
	f := newInstallFixture(t)
	for _, quiet := range []bool{false, true} {
		res := setup.Install(context.Background(), setup.Deps{Win: f.fw, Paths: f.p, Secrets: f.sec, Probes: okProbes},
			setup.Options{Quiet: quiet})
		if res.Exit != 2 {
			t.Fatalf("quiet=%v: exit %d, want 2", quiet, res.Exit)
		}
		if !strings.Contains(res.Report, "answers file is required") || strings.Contains(res.Report, "config:") {
			t.Fatalf("report:\n%s", res.Report)
		}
		if _, err := os.Stat(f.p.Root); !os.IsNotExist(err) {
			t.Fatalf("install root was created: %v", err)
		}
	}
	if f.fw.svcSpec.Name != "" {
		t.Fatal("a service was installed")
	}
}

// TestInstallProbesAdvisoryNAS: NAS warnings and a NAS refusal do not fail the install; the report shows them
// as WARN and says the config is as answered.
func TestInstallProbesAdvisoryNAS(t *testing.T) {
	f := newInstallFixture(t)
	a := nasAnswers(f.src)
	probes := func(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport {
		return setup.ProbeReport{
			Exit: 1, NASOff: true, NASFault: "AAM-NAS-03",
			Warnings: []string{"the NAS is off"},
			Report:   "WARN the NAS is off (port 445 closed)\nFAIL AAM-NAS-03: the NAS refused the NAS user\n",
		}
	}
	res := f.install(t, a, probes)
	if res.Exit != 0 {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
	if !strings.Contains(res.Report, "probes: done (cloud ok, 2 warning(s))") {
		t.Fatalf("probe step should count the NAS FAIL turned WARN:\n%s", res.Report)
	}
	if strings.Contains(res.Report, "FAIL ") || !strings.Contains(res.Report, "WARN AAM-NAS-03") ||
		!strings.Contains(res.Report, "config.toml is written as answered") {
		t.Fatalf("report:\n%s", res.Report)
	}
	cfg, err := config.Load(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NAS == nil || cfg.NAS.Username != a.NASUsername || !cfg.NAS.ShutdownAfterBackup || !cfg.NAS.WOL.Enabled {
		t.Fatalf("config nas changed by the probes: %+v", cfg.NAS)
	}
	if f.fw.svcState != winsys.StateRunning {
		t.Fatal("service not started")
	}
}

// TestInstallProbesCloudFailClosed: a cloud fault stops the install before config, database and Windows
// objects; a re-run with corrected answers installs with the new bucket.
func TestInstallProbesCloudFailClosed(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.CloudBucket = "wrong-bucket"
	bad := func(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport {
		return setup.ProbeReport{
			Exit: 1, CloudFailed: true, GCS: setup.GCSProbeResult{Fault: "AAM-CLD-06"},
			Report: "WARN the NAS is off\nFAIL AAM-CLD-06: Bucket not found. fix it\n",
		}
	}
	res := f.install(t, a, bad)
	if res.Exit != 1 || !strings.Contains(res.Report, "FAIL AAM-CLD-06") || !strings.Contains(res.Report, "probes: failed") {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
	for _, p := range []string{f.p.Config(), f.p.DB()} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s exists after a failed cloud check: %v", p, err)
		}
	}
	if f.fw.svcSpec.Name != "" || f.fw.taskReg || f.fw.fwExists {
		t.Fatalf("Windows objects made after a failed cloud check: %+v", f.fw)
	}

	a.CloudBucket = "right-bucket"
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("re-run: %+v", res)
	}
	cfg, err := config.Load(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cloud.Bucket != "right-bucket" {
		t.Fatalf("bucket = %q", cfg.Cloud.Bucket)
	}
}

// TestInstallProbeWiring: install hands the probes the answers, the stored secrets, the bundled rclone and
// the run folder; the NAS password is saved through the secrets store.
func TestInstallProbeWiring(t *testing.T) {
	f := newInstallFixture(t)
	a := nasAnswers(f.src)
	a.CloudPrefix = "office"
	a.GCSKeyJSON = validGCSKey
	var gotD setup.ProbeDeps
	var gotIn setup.ProbeInput
	probes := func(_ context.Context, d setup.ProbeDeps, in setup.ProbeInput) setup.ProbeReport {
		gotD, gotIn = d, in
		if err := d.SaveSecret(secrets.NameNASPassword, "probe-saved-1"); err != nil {
			t.Errorf("SaveSecret: %v", err)
		}
		return setup.ProbeReport{}
	}
	if res := f.install(t, a, probes); res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	if !gotIn.NASEnabled || gotIn.NASPath != a.NASPath || gotIn.NASUser != a.NASUsername || gotIn.NASPassword != a.NASPassword ||
		gotIn.WoLMAC != a.NASWakeMAC || !gotIn.ShutdownAfterBackup || gotIn.ScratchDir != f.p.RunDir() {
		t.Fatalf("probe input = %+v", gotIn)
	}
	if gotIn.GCS == nil || gotIn.GCS.Root() != "aam_gcs:"+a.CloudBucket+"/office" {
		t.Fatalf("probe GCS target = %v", gotIn.GCS)
	}
	if gotD.RcloneExe != f.p.RcloneExe() || gotD.Log == nil {
		t.Fatalf("probe deps: rclone %q", gotD.RcloneExe)
	}
	if v, err := f.sec.Get(secrets.NameNASPassword); err != nil || v != "probe-saved-1" {
		t.Fatalf("SaveSecret did not reach the store: %q %v", v, err)
	}
}

// realProbes runs the real RunProbes with the fake rclone scripted by rules in place of the bundled one.
// It returns the probe seam and the calls file.
func realProbes(t *testing.T, rules []testsupport.Rule) (func(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport, string) {
	t.Helper()
	dir := t.TempDir()
	script := testsupport.Script{Rules: rules}.Write(t, dir)
	calls := filepath.Join(dir, "calls.jsonl")
	t.Setenv("AAM_FAKERCLONE_SCRIPT", script)
	t.Setenv("AAM_FAKERCLONE_CALLS", calls)
	exe := testsupport.BuildFakerclone(t)
	return func(ctx context.Context, d setup.ProbeDeps, in setup.ProbeInput) setup.ProbeReport {
		d.RcloneExe = exe
		return setup.RunProbes(ctx, d, in)
	}, calls
}

// TestInstallRealCloudProbeOK: the path of every production install. The real RunProbes lists, writes and
// deletes the probe object with the stored key and the run folder as scratch, and the install completes.
func TestInstallRealCloudProbeOK(t *testing.T) {
	f := newInstallFixture(t)
	real, calls := realProbes(t, okGCSRules())
	a := f.minimalAnswers()
	a.GCSKeyFile = writeKeyFile(t, validGCSKey)
	a.AdminPassword = testAdminPW
	res := f.install(t, a, real)
	if res.Exit != 0 || !strings.Contains(res.Report, "probes: done (cloud ok, 0 warning(s))") {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
	seen := map[string]bool{}
	for _, c := range testsupport.Calls(t, calls) {
		if len(c.Argv) > 0 {
			seen[c.Argv[0]] = true
		}
	}
	for _, cmd := range []string{"lsjson", "copyto", "deletefile"} {
		if !seen[cmd] {
			t.Errorf("rclone %s not run; calls %v", cmd, seen)
		}
	}
	if f.fw.svcState != winsys.StateRunning {
		t.Fatal("service not started")
	}
}

// TestInstallRealCloudProbeRefused: the real RunProbes on the target install builds, with the key from the
// secrets store, over a fake rclone that answers 401: the install fails closed.
func TestInstallRealCloudProbeRefused(t *testing.T) {
	f := newInstallFixture(t)
	real, _ := realProbes(t, []testsupport.Rule{
		{Cmd: "lsjson", Exit: 1, Stderr: "googleapi: Error 401: Invalid Credentials"},
	})
	a := f.minimalAnswers()
	a.GCSKeyJSON = validGCSKey
	res := f.install(t, a, real)
	if res.Exit != 1 || !strings.Contains(res.Report, "FAIL AAM-CLD-03") {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
	if _, err := os.Stat(f.p.Config()); !os.IsNotExist(err) {
		t.Fatal("config.toml written after a refused key")
	}

	// No key anywhere: the cloud probe cannot load one (AAM-CLD-04) and the install fails closed too.
	g := newInstallFixture(t)
	res = g.install(t, g.minimalAnswers(), real)
	if res.Exit != 1 || !strings.Contains(res.Report, "AAM-CLD-04") {
		t.Fatalf("install without a key: exit %d\n%s", res.Exit, res.Report)
	}
}
