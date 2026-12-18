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
		SMTPUsername: "a@example.test", Alerts: []string{"ops@example.test"}, SMTPPassword: "abcdefghijklmnop", AdminPassword: testAdminPW,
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
		{"admin too short", func(a *setup.Answers) { a.AdminPassword = "short" }, "AAM Backup does not accept admin_password"},
		{"admin control char", func(a *setup.Answers) { a.AdminPassword = "admin-pass-12\t34" }, "AAM Backup does not accept admin_password"},
		{"admin too long", func(a *setup.Answers) { a.AdminPassword = strings.Repeat("a", password.PasswordMaxLength+1) }, "AAM Backup does not accept admin_password"},
		{"viewer too short", func(a *setup.Answers) { a.ViewerPassword = "short" }, "AAM Backup does not accept viewer_password"},
		{"viewer equals admin", func(a *setup.Answers) { a.AdminPassword, a.ViewerPassword = testAdminPW, testAdminPW }, "must not be the same"},
		{"gcs key json", func(a *setup.Answers) { a.GCSKeyJSON = validGCSKey }, ""},
		{"gcs key file", func(a *setup.Answers) { a.GCSKeyFile = absKey }, ""},
		{"both gcs keys", func(a *setup.Answers) { a.GCSKeyJSON, a.GCSKeyFile = validGCSKey, absKey }, "Give only one"},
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
		if rt.Field(i).IsExported() {
			want[strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]] = true
		}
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

// TestInstallFirstNeedsAdminPassword (P198): a first install without admin_password is refused with the usage
// code before anything is created; with it, the install goes through.
func TestInstallFirstNeedsAdminPassword(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.AdminPassword = ""
	res := f.install(t, a, okProbes)
	if res.Exit != setup.ExitAnswersRequired || !strings.Contains(res.Report, "needs admin_password") {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
	if _, err := os.Stat(f.p.Root); !os.IsNotExist(err) {
		t.Fatalf("install root was created: %v", err)
	}
	if f.fw.svcSpec.Name != "" {
		t.Fatal("a service was installed")
	}
	if res := f.install(t, f.minimalAnswers(), okProbes); res.Exit != 0 {
		t.Fatalf("install with admin_password: %+v", res)
	}
}

// TestInstallRerunAdminPasswordOptional (P198): a re-run without admin_password keeps the stored hash; with
// one it replaces it.
func TestInstallRerunAdminPasswordOptional(t *testing.T) {
	f := newInstallFixture(t)
	if res := f.install(t, f.minimalAnswers(), okProbes); res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	a := f.minimalAnswers()
	a.AdminPassword = ""
	res := f.install(t, a, okProbes)
	if res.Exit != 0 || !strings.Contains(res.Report, "dashboard_password: unchanged") {
		t.Fatalf("re-run without admin_password: exit %d\n%s", res.Exit, res.Report)
	}
	verify := func(pw string) bool {
		db := openTool(t, f.p)
		h, _, _ := db.GetSetting(context.Background(), store.KeyAdminHash)
		ok, _ := password.Verify(h, pw)
		return ok
	}
	if !verify(testAdminPW) {
		t.Fatal("stored admin password lost on a re-run without one")
	}
	a.AdminPassword = "other-admin-9876"
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("re-run with a new admin_password: %+v", res)
	}
	if !verify("other-admin-9876") {
		t.Fatal("admin_password of a re-run did not replace the stored one")
	}
}

// TestInstallRerunWithoutAnswersKeepsConfig: a re-run with no answers file leaves config.toml alone.
func TestInstallRerunWithoutAnswersKeepsConfig(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.CloudBucket = "first-bucket"
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	before, err := os.ReadFile(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	res := setup.Install(context.Background(), setup.Deps{Win: f.fw, Paths: f.p, Secrets: f.sec, Probes: okProbes}, setup.Options{Quiet: true})
	if res.Exit != 0 {
		t.Fatalf("re-run: %+v", res)
	}
	after, _ := os.ReadFile(f.p.Config())
	if string(before) != string(after) {
		t.Fatal("config.toml changed by a re-run without an answers file")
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
	if res.Exit != 1 || !strings.Contains(res.Report, "must not be the same") || strings.Contains(res.Report, testViewerPW) {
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
		if !strings.Contains(res.Report, "needs an answers file") || strings.Contains(res.Report, "config:") {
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
	if !strings.Contains(res.Report, "probes: done (cloud ok, 2 warnings)") {
		t.Fatalf("probe step should count the NAS FAIL turned WARN:\n%s", res.Report)
	}
	if strings.Contains(res.Report, "FAIL ") || !strings.Contains(res.Report, "WARN AAM-NAS-03") ||
		!strings.Contains(res.Report, "Setup wrote config.toml with your answers") {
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
	if res.Exit != 0 || !strings.Contains(res.Report, "probes: done (cloud ok, 0 warnings)") {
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

// badCloud is a probe run that finds one cloud fault.
func badCloud(code string) func(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport {
	return func(context.Context, setup.ProbeDeps, setup.ProbeInput) setup.ProbeReport {
		return setup.ProbeReport{
			Exit: 1, CloudFailed: true, GCS: setup.GCSProbeResult{Fault: code},
			Report: "WARN the NAS is off\nFAIL " + code + ": cloud check failed. fix it\n",
		}
	}
}

func openCloudIncidents(t *testing.T, p paths.Paths) []store.Incident {
	t.Helper()
	target := "cloud"
	incs, err := openTool(t, p).OpenIncidents(context.Background(), &target)
	if err != nil {
		t.Fatal(err)
	}
	return incs
}

// TestInstallCloudFailureInstallsAnyway (P197): a cloud fault never stops the install. Everything is made, the
// report names the fault class prominently, and the dashboard lists the cloud fault as an open incident. A
// re-run with corrected answers rewrites config.toml (the new bucket is used) and closes that incident.
func TestInstallCloudFailureInstallsAnyway(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.CloudBucket = "wrong-bucket"
	res := f.install(t, a, badCloud("AAM-CLD-06"))
	if res.Exit != 0 || !res.Warned {
		t.Fatalf("install: exit %d warned %v\n%s", res.Exit, res.Warned, res.Report)
	}
	for _, want := range []string{"probes: warning", "!!! WARNING: the Google Cloud check FAILED (AAM-CLD-06: cloud storage", "FAIL AAM-CLD-06",
		"ran as the administrator who started the install", "`aam doctor` checks as AAM Backup"} {
		if !strings.Contains(res.Report, want) {
			t.Errorf("report lacks %q:\n%s", want, res.Report)
		}
	}
	for _, p := range []string{f.p.Config(), f.p.DB()} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s missing after a failed cloud check: %v", p, err)
		}
	}
	if f.fw.svcSpec.Name == "" || !f.fw.taskReg || f.fw.svcState != winsys.StateRunning {
		t.Fatalf("Windows objects not made: %+v", f.fw)
	}
	incs := openCloudIncidents(t, f.p)
	if len(incs) != 1 || incs[0].FaultCode != "AAM-CLD-06" || incs[0].Target != "cloud" {
		t.Fatalf("open cloud incidents = %+v", incs)
	}

	// The same failure again opens no second incident.
	if res := f.install(t, a, badCloud("AAM-CLD-06")); res.Exit != 0 || len(openCloudIncidents(t, f.p)) != 1 {
		t.Fatalf("re-run with the same failure: exit %d, incidents %+v", res.Exit, openCloudIncidents(t, f.p))
	}

	a.CloudBucket = "right-bucket"
	res = f.install(t, a, okProbes)
	if res.Exit != 0 || res.Warned {
		t.Fatalf("re-run: %+v", res)
	}
	cfg, err := config.Load(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cloud.Bucket != "right-bucket" {
		t.Fatalf("bucket = %q, want right-bucket", cfg.Cloud.Bucket)
	}
	if incs := openCloudIncidents(t, f.p); len(incs) != 0 {
		t.Fatalf("incident still open after a passing check: %+v", incs)
	}
}

// TestInstallCloudFaultClasses: every cloud fault names its class in the report.
func TestInstallCloudFaultClasses(t *testing.T) {
	for code, class := range map[string]string{
		"AAM-CLD-01": "network", "AAM-CLD-02": "network/TLS", "AAM-CLD-03": "key", "AAM-CLD-04": "key",
		"AAM-CLD-06": "cloud storage", "AAM-TOOL-03": "rclone is missing",
	} {
		f := newInstallFixture(t)
		res := f.install(t, f.minimalAnswers(), badCloud(code))
		if res.Exit != 0 || !strings.Contains(res.Report, "("+code+": "+class) {
			t.Errorf("%s: exit %d, want class %q\n%s", code, res.Exit, class, res.Report)
		}
	}
}

// TestInstallRerunRewritesConfigFromAnswers (P197): a re-run with an answers file replaces config.toml.
func TestInstallRerunRewritesConfigFromAnswers(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	a.FirmName = "Renamed Firm"
	a.CloudPrefix = "other"
	if res := f.install(t, a, okProbes); res.Exit != 0 {
		t.Fatalf("re-run: %+v", res)
	}
	cfg, err := config.Load(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FirmName != "Renamed Firm" || cfg.Cloud.Prefix != "other" {
		t.Fatalf("config not rewritten: %+v", cfg)
	}
}

// TestInstallRealCloudProbeRefused: the real RunProbes on the target install builds, with the key from the
// secrets store, over a fake rclone that answers 401: the install completes with the cloud warning.
func TestInstallRealCloudProbeRefused(t *testing.T) {
	f := newInstallFixture(t)
	real, _ := realProbes(t, []testsupport.Rule{
		{Cmd: "lsjson", Exit: 1, Stderr: "googleapi: Error 401: Invalid Credentials"},
	})
	a := f.minimalAnswers()
	a.GCSKeyJSON = validGCSKey
	res := f.install(t, a, real)
	if res.Exit != 0 || !res.Warned || !strings.Contains(res.Report, "FAIL AAM-CLD-03") {
		t.Fatalf("install: exit %d\n%s", res.Exit, res.Report)
	}
	if _, err := os.Stat(f.p.Config()); err != nil {
		t.Fatalf("config.toml missing after a refused key: %v", err)
	}
	if incs := openCloudIncidents(t, f.p); len(incs) != 1 || incs[0].FaultCode != "AAM-CLD-03" {
		t.Fatalf("incidents = %+v", incs)
	}

	// No key anywhere: the cloud probe cannot load one (AAM-CLD-04); the install completes too.
	g := newInstallFixture(t)
	res = g.install(t, g.minimalAnswers(), real)
	if res.Exit != 0 || !strings.Contains(res.Report, "AAM-CLD-04") {
		t.Fatalf("install without a key: exit %d\n%s", res.Exit, res.Report)
	}
}
