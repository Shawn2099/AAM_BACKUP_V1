package support

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/doctor"
	"aam/internal/paths"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

const (
	mib = 1 << 20

	// Mirrors the PROPOSED-ADD constants of spec 24 s8 and 03 s8/s9. They are named constants, not Env or Options
	// fields, so the tests can only use the real values.
	supMaxBytes         = 25 * mib // SupportBundleMaxBytes (PROPOSED-ADD)
	supFileTail         = 2 * mib  // SupportBundleFileTail (PROPOSED-ADD)
	supBundleDays       = 7        // SupportBundleDays
	supBundleRunFolders = 10       // SupportBundleRunFolders

	// Fake secret values. They exist only in this test file.
	testSMTPPass    = "SMTPpass-TEST-7741"
	testNASPass     = "NASpass-TEST-5520"
	testSession     = "c2Vzc2lvbi10ZXN0LWtleS1ub3QtcmVhbA=="
	testPEMBody     = "MIIEtestkeybodyAAAAnotrealkey"
	testKeyID       = "testkeyid0123456789"
	testAdminHash   = "$argon2id$v=19$m=65536,t=3,p=2$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaGhhc2g"
	testViewerHash  = "$argon2id$v=19$m=65536,t=3,p=2$dmlld2Vyc2FsdHZpZXdl$dmlld2VyaGFzaHZpZXdlcmhhc2g"
	testDPAPIMarker = "DPAPI-BLOB-MARKER-TEST"
	testHCToken     = "tok-ABC123-SECRET"
)

// ---------------------------------------------------------------------------
// fixtures and helpers
// ---------------------------------------------------------------------------

type fixture struct {
	t   *testing.T
	env *tempenv.Env
	now time.Time
}

// newFixture builds a temp Root with paths created. withDB opens a migrated aam.db through tempenv.
func newFixture(t *testing.T, withDB bool) *fixture {
	t.Helper()
	now := time.Date(2026, time.November, 28, 18, 0, 0, 0, buildinfo.IST())
	env := tempenv.New(t, tempenv.Options{NoDB: !withDB, Now: now})
	return &fixture{t: t, env: env, now: now}
}

func testGCSKeyJSON() string {
	return `{"type":"service_account","project_id":"aam-test-project","private_key_id":"` + testKeyID +
		`","private_key":"-----BEGIN PRIVATE KEY-----\n` + testPEMBody +
		`\n-----END PRIVATE KEY-----\n","client_email":"aam-test@aam-test-project.example.test"}`
}

func testSecretValues() map[string]string {
	return map[string]string{
		"smtp_password": testSMTPPass,
		"nas_password":  testNASPass,
		"session_key":   testSession,
		"gcs_key_json":  testGCSKeyJSON(),
	}
}

// baseEnv is a healthy Env. Store returns the tempenv DB (nil DB means the store call fails).
func (f *fixture) baseEnv() Env {
	return Env{
		Paths: f.env.Paths,
		Now:   func() time.Time { return f.now },
		Doctor: func(ctx context.Context) []doctor.Check {
			return []doctor.Check{{ID: "config", State: doctor.Pass, Message: "config loads", Quick: true}}
		},
		Secrets: func() (map[string]string, error) { return testSecretValues(), nil },
		Store: func(ctx context.Context) (*store.DB, error) {
			if f.env.DB == nil {
				return nil, errors.New("no database in this fixture")
			}
			return f.env.DB, nil
		},
		RcloneVersion: func(ctx context.Context) (string, error) { return "rclone v1.76.0", nil },
		Log:           discardLogger(),
	}
}

func discardLogger() *slog.Logger { return applog.Discard() }

// rootOf returns the Root directory of a paths value (used by the real store.Open in SUP-007).
func rootOf(p paths.Paths) string { return p.Root }

func (f *fixture) dayName(back int) string {
	return f.now.AddDate(0, 0, -back).In(buildinfo.IST()).Format("2006-01-02")
}

// writeAppLog writes Root\logs\<prefix>-<day>.jsonl where day is back days before now (IST).
func (f *fixture) writeAppLog(prefix string, back int, data []byte) {
	f.t.Helper()
	path := filepath.Join(f.env.Paths.LogsDir(), prefix+"-"+f.dayName(back)+".jsonl")
	mustWrite(f.t, path, data)
}

func (f *fixture) setSetting(key, value string) {
	f.t.Helper()
	if err := f.env.DB.SetSetting(context.Background(), key, value); err != nil {
		f.t.Fatalf("SetSetting(%s): %v", key, err)
	}
}

// runStart is the start time of seeded run i (1-based): 08:0i IST on the test day.
func runStart(i int) time.Time {
	return time.Date(2026, time.November, 28, 8, i, 0, 0, buildinfo.IST())
}

// seedRuns inserts n runs (ids returned oldest first). Each run gets a run folder holding run.jsonl = payload.
func (f *fixture) seedRuns(n int, payload []byte) []int64 {
	return f.seedRunsAt(n, payload, runStart)
}

// seedRunsAt is seedRuns with the start time of run i (1-based) chosen by startOf.
func (f *fixture) seedRunsAt(n int, payload []byte, startOf func(i int) time.Time) []int64 {
	f.t.Helper()
	ctx := context.Background()
	var ids []int64
	for i := 1; i <= n; i++ {
		start := startOf(i)
		var id int64
		err := f.env.DB.Write(ctx, func(tx *store.Tx) error {
			var err error
			id, err = tx.InsertRun(ctx, store.NewRun{
				Job: "backup", Target: "cloud", FY: "", PassOrder: 1, Trigger: "schedule",
				ScheduledFor: start, Status: "QUEUED", AppVersion: "test",
			})
			if err != nil {
				return err
			}
			dir, err := runlog.Create(f.env.Paths.RunLogsDir(), start, "backup", "cloud", "", id)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir.Path, "run.jsonl"), payload, 0o600); err != nil {
				return err
			}
			return tx.MarkRunning(ctx, id, store.RunStart{
				StartedAt: start, BootID: "boot-test", PID: 4242, RunDir: dir.Path,
			})
		})
		if err != nil {
			f.t.Fatalf("seed run %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	return ids
}

// bundle is a fully read support zip. names keeps the zip's own entry order.
type bundle struct {
	path  string
	names []string
	data  map[string][]byte
}

func openBundle(t *testing.T, path string) bundle {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open bundle %s: %v", path, err)
	}
	defer zr.Close()
	b := bundle{path: path, data: map[string][]byte{}}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", zf.Name, err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read entry %s: %v", zf.Name, err)
		}
		b.names = append(b.names, zf.Name)
		b.data[zf.Name] = body
	}
	return b
}

func (b bundle) has(name string) bool {
	_, ok := b.data[name]
	return ok
}

func (b bundle) withPrefix(prefix string) []string {
	var out []string
	for _, n := range b.names {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	return out
}

// runFolderLeaves returns the distinct run folder leaf names found under run_logs/<day>/<leaf>/.
func runFolderLeaves(b bundle) map[string]bool {
	leaves := map[string]bool{}
	for _, n := range b.names {
		parts := strings.Split(n, "/")
		if len(parts) >= 4 && parts[0] == "run_logs" {
			leaves[parts[2]] = true
		}
	}
	return leaves
}

// hasLeafForID reports whether some run folder leaf ends with _<id> (frozen leaf format, 03 s11.1).
func hasLeafForID(leaves map[string]bool, id int64) bool {
	suffix := "_" + strconv.FormatInt(id, 10)
	for leaf := range leaves {
		if strings.HasSuffix(leaf, suffix) {
			return true
		}
	}
	return false
}

// settingValue reads one key from settings.json. It accepts an object {key: value} or an array of {key, value}.
func settingValue(t *testing.T, raw []byte, key string) (string, bool) {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		v, ok := obj[key].(string)
		return v, ok
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("settings.json is neither an object nor an array: %v", err)
	}
	for _, row := range rows {
		if row["key"] == key {
			v, ok := row["value"].(string)
			return v, ok
		}
	}
	return "", false
}

// lineStartingWith returns the first line of text whose trimmed form starts with key.
func lineStartingWith(text, key string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), key) {
			return line
		}
	}
	return ""
}

func diffSets(got, want []string) (missing, extra []string) {
	g := map[string]bool{}
	for _, s := range got {
		g[s] = true
	}
	w := map[string]bool{}
	for _, s := range want {
		w[s] = true
	}
	for _, s := range want {
		if !g[s] {
			missing = append(missing, s)
		}
	}
	for _, s := range got {
		if !w[s] {
			extra = append(extra, s)
		}
	}
	return missing, extra
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(b)
}

// jsonEscaped is the form a value takes inside a JSON string (what json.Marshal produces, quotes removed).
func jsonEscaped(t *testing.T, v string) string {
	t.Helper()
	return strings.Trim(mustJSON(t, v), `"`)
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("crypto/rand: %v", err)
	}
	return buf
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi.Size()
}

// redactionConfig is a config.toml with secrets and a healthcheck token in it. The file is read raw, not parsed.
func redactionConfig() string {
	return `schema_version = 1

[source]
path = 'D:\Firm\Clients'

[notifications]
healthcheck_url = "https://hc-ping.com/` + testHCToken + `"

[mail]
smtp_host = "smtp.example.test"
smtp_password = "` + testSMTPPass + `"
sender = "ops@example.test"
`
}

// assertRedactedConfig checks the redaction rules of spec 24 s6.1 on one config entry.
func assertRedactedConfig(t *testing.T, entry string, text string) {
	t.Helper()
	if strings.Contains(text, testSMTPPass) {
		t.Errorf("%s: smtp_password value still present", entry)
	}
	if strings.Contains(text, testHCToken) {
		t.Errorf("%s: healthcheck token still present", entry)
	}
	pw := lineStartingWith(text, "smtp_password")
	if !strings.Contains(pw, `"<redacted>"`) {
		t.Errorf("%s: smtp_password line not redacted: %q", entry, pw)
	}
	hc := lineStartingWith(text, "healthcheck_url")
	if !strings.Contains(hc, "https://hc-ping.com/<redacted>") {
		t.Errorf("%s: healthcheck_url not reduced to scheme+host+<redacted>: %q", entry, hc)
	}
}

// ---------------------------------------------------------------------------
// tests
// ---------------------------------------------------------------------------

// SUP-001: full bundle. Entries of spec 24 s6 step 3, logs only for the newest 7 IST days,
// only the 10 newest run folders, default OutDir is Root\support.
func TestSUP001_FullBundleEntriesLogWindowAndRunFolders(t *testing.T) {
	f := newFixture(t, true)
	p := f.env.Paths

	mustWrite(t, p.Config(), []byte(redactionConfig()))
	mustWrite(t, p.ConfigBak(), []byte(redactionConfig()))
	for back := 0; back < 10; back++ {
		f.writeAppLog("aam", back, []byte(fmt.Sprintf("{\"msg\":\"day %d\"}\n", back)))
	}
	f.writeAppLog("watchdog", 0, []byte("{\"msg\":\"watchdog tick\"}\n"))
	f.setSetting("admin_hash", testAdminHash)
	f.setSetting("viewer_hash", testViewerHash)
	// Runs 1..5 are on five different older days, runs 6..15 on the test day. The newest 3 run days are the test
	// day and the days of runs 5 and 4 (F27): 10 + 2 folders; runs 1..3 are left out.
	ids := f.seedRunsAt(15, []byte("{\"event\":\"run\"}\n"), func(i int) time.Time {
		if i <= 5 {
			return runStart(i).AddDate(0, 0, -(20 - i))
		}
		return runStart(i)
	})

	path, err := Build(context.Background(), f.baseEnv(), Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if filepath.Dir(path) != p.SupportDir() {
		t.Errorf("default OutDir: bundle written to %s, want under %s", path, p.SupportDir())
	}
	if filepath.Base(path) != filepath.Base(p.SupportZip(f.now)) {
		t.Errorf("bundle name %s, want %s", filepath.Base(path), filepath.Base(p.SupportZip(f.now)))
	}
	b := openBundle(t, path)

	for _, name := range []string{
		"versions.txt", "doctor.txt", "doctor.json", "config.toml", "config.toml.bak",
		"secrets.txt", "settings.json", "runs_recent.json", "incidents_open.json", "manifest.txt",
	} {
		if !b.has(name) {
			t.Errorf("entry %s missing; entries: %v", name, b.names)
		}
	}

	var wantLogs []string
	for back := 0; back < supBundleDays; back++ {
		wantLogs = append(wantLogs, "logs/aam-"+f.dayName(back)+".jsonl")
	}
	wantLogs = append(wantLogs, "logs/watchdog-"+f.dayName(0)+".jsonl")
	missing, extra := diffSets(b.withPrefix("logs/"), wantLogs)
	if len(missing) > 0 || len(extra) > 0 {
		t.Errorf("log entries: missing %v, extra %v (want only the newest %d days)", missing, extra, supBundleDays)
	}

	leaves := runFolderLeaves(b)
	if len(leaves) != supBundleRunFolders+2 {
		t.Errorf("run folders in bundle = %d, want %d", len(leaves), supBundleRunFolders+2)
	}
	for _, id := range ids[3:] {
		if !hasLeafForID(leaves, id) {
			t.Errorf("run %d folder missing from bundle", id)
		}
	}
	for _, id := range ids[:3] {
		if hasLeafForID(leaves, id) {
			t.Errorf("old run %d folder included; its day is not one of the newest 3 run days", id)
		}
	}
}

// SUP-002: log day boundary. Today-6 (IST) is included, today-7 is excluded.
func TestSUP002_LogDayBoundaryIsSevenISTDays(t *testing.T) {
	f := newFixture(t, true)
	for back := 0; back <= 8; back++ {
		f.writeAppLog("aam", back, []byte(fmt.Sprintf("{\"msg\":\"day %d\"}\n", back)))
	}

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	included := "logs/aam-" + f.dayName(supBundleDays-1) + ".jsonl" // today-6
	excluded := "logs/aam-" + f.dayName(supBundleDays) + ".jsonl"   // today-7
	if !b.has(included) {
		t.Errorf("today-6 log %s should be included", included)
	}
	if b.has(excluded) {
		t.Errorf("today-7 log %s should be excluded", excluded)
	}
	for back := 0; back < supBundleDays; back++ {
		if name := "logs/aam-" + f.dayName(back) + ".jsonl"; !b.has(name) {
			t.Errorf("log %s within the window is missing", name)
		}
	}
}

// SUP-003: config redaction. smtp_password value becomes "<redacted>", healthcheck URL keeps scheme and host.
func TestSUP003_ConfigRedactionOfPasswordAndHealthcheckURL(t *testing.T) {
	f := newFixture(t, true)
	mustWrite(t, f.env.Paths.Config(), []byte(redactionConfig()))
	mustWrite(t, f.env.Paths.ConfigBak(), []byte(redactionConfig()))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	for _, entry := range []string{"config.toml", "config.toml.bak"} {
		if !b.has(entry) {
			t.Errorf("entry %s missing", entry)
			continue
		}
		assertRedactedConfig(t, entry, string(b.data[entry]))
		if !strings.Contains(string(b.data[entry]), `sender = "ops@example.test"`) {
			t.Errorf("%s: non-secret address line should be unchanged", entry)
		}
	}
}

// SUP-004: no secret bytes in any entry, no secrets.dpapi, password hashes shown as "set".
func TestSUP004_NoSecretBytesAnywhereHashesShownAsSet(t *testing.T) {
	f := newFixture(t, true)
	p := f.env.Paths

	mustWrite(t, p.Config(), []byte(redactionConfig()))
	mustWrite(t, p.Secrets(), []byte(testDPAPIMarker))
	f.setSetting("admin_hash", testAdminHash)
	f.setSetting("viewer_hash", testViewerHash)
	// users.hash (migration 006) never leaves the machine either.
	const testUserHash = "$argon2id$v=19$m=65536,t=3,p=2$dXNlcnNhbHR1c2Vyc2Fs$dXNlcmhhc2h1c2VyaGFzaHVzZXI"
	for _, n := range []store.NewUser{
		{Name: "Admin", Role: store.RoleAdmin, Hash: testAdminHash},
		{Name: "Meera", Role: store.RoleUser, Hash: testUserHash},
	} {
		if _, err := f.env.DB.CreateUser(context.Background(), n, store.Actor{Kind: store.ActorSystem}); err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
	}
	f.seedRuns(1, []byte("{\"event\":\"run\"}\n"))

	planted := strings.Join([]string{
		`{"msg":"smtp login","smtp_password":"` + testSMTPPass + `"}`,
		`{"msg":"nas login","nas_password":"` + testNASPass + `"}`,
		`{"msg":"session","session_key":"` + testSession + `"}`,
		mustJSON(t, map[string]string{"msg": "gcs key", "gcs_key_json": testGCSKeyJSON()}),
		`{"msg":"pem line","line":"` + testPEMBody + `"}`,
		`{"msg":"key id","private_key_id":"` + testKeyID + `"}`,
	}, "\n") + "\n"
	f.writeAppLog("aam", 0, []byte(planted))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	secretValues := []string{
		testSMTPPass, testNASPass, testSession, testPEMBody, testKeyID,
		testGCSKeyJSON(), testAdminHash, testViewerHash, testDPAPIMarker, testUserHash,
	}
	for _, name := range b.names {
		body := b.data[name]
		for _, v := range secretValues {
			if bytes.Contains(body, []byte(v)) {
				t.Errorf("entry %s contains secret value (raw form) %q", name, v)
			}
			if esc := jsonEscaped(t, v); esc != v && bytes.Contains(body, []byte(esc)) {
				t.Errorf("entry %s contains secret value (JSON-escaped form) %q", name, v)
			}
		}
	}

	for _, name := range b.names {
		if name == "secrets.dpapi" || strings.HasSuffix(name, "/secrets.dpapi") {
			t.Errorf("entry %s must never be bundled", name)
		}
	}

	if !b.has("settings.json") {
		t.Fatalf("settings.json missing")
	}
	for _, key := range []string{"admin_hash", "viewer_hash"} {
		if v, ok := settingValue(t, b.data["settings.json"], key); !ok || v != "set" {
			t.Errorf("settings.json %s = %q (found %v), want \"set\"", key, v, ok)
		}
	}
	if !b.has("secrets.txt") {
		t.Errorf("secrets.txt missing")
	} else if !strings.Contains(string(b.data["secrets.txt"]), "smtp_password") {
		t.Errorf("secrets.txt should list secret names with set/not set")
	}
}

// SUP-005: size cap. Once the cap would be exceeded, later entries are skipped and named in the manifest.
// Entries are 2 MiB of random bytes so the cap holds whether it counts stored or raw bytes.
func TestSUP005_SizeCapSkipsLaterEntriesAndListsThemInManifest(t *testing.T) {
	f := newFixture(t, true)

	for back := 0; back < supBundleDays; back++ {
		f.writeAppLog("aam", back, randomBytes(t, supFileTail))
	}
	ids := f.seedRuns(supBundleRunFolders, randomBytes(t, supFileTail))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if size := fileSize(t, path); size > supMaxBytes+256*1024 {
		t.Errorf("bundle is %d bytes, cap is %d", size, supMaxBytes)
	}
	b := openBundle(t, path)

	for back := 0; back < supBundleDays; back++ {
		name := "logs/aam-" + f.dayName(back) + ".jsonl"
		if !b.has(name) {
			t.Errorf("log %s (earlier than the run folders in priority) should be included", name)
		} else if len(b.data[name]) != supFileTail {
			t.Errorf("log %s is %d bytes, want %d (exactly the tail size is not truncated)", name, len(b.data[name]), supFileTail)
		}
	}

	if !strings.Contains(string(b.data["manifest.txt"]), "skipped: size cap") {
		t.Errorf("manifest.txt does not list the size-cap skip")
	}
	leaves := runFolderLeaves(b)
	if n := len(leaves); n < 1 || n >= supBundleRunFolders {
		t.Errorf("run folders included = %d, want some but not all of %d", n, supBundleRunFolders)
	}
	if hasLeafForID(leaves, ids[0]) {
		t.Errorf("oldest run folder included although the cap should stop the older entries first")
	}
}

// SUP-006: tail truncation. A 3 MiB log is replaced by its last 2 MiB behind a "...truncated" first line.
func TestSUP006_OversizedLogKeepsLastTwoMiBWithHeaderLine(t *testing.T) {
	f := newFixture(t, true)

	var buf bytes.Buffer
	for i := 0; buf.Len() < 3*mib; i++ {
		fmt.Fprintf(&buf, "line %08d\n", i)
	}
	original := buf.Bytes()[:3*mib]
	f.writeAppLog("aam", 0, original)

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	name := "logs/aam-" + f.dayName(0) + ".jsonl"
	entry, ok := b.data[name]
	if !ok {
		t.Fatalf("log %s missing", name)
	}
	nl := bytes.IndexByte(entry, '\n')
	if nl < 0 {
		t.Fatalf("truncated entry has no header line")
	}
	wantHeader := fmt.Sprintf("...truncated, original size %d bytes", len(original))
	if got := string(entry[:nl]); got != wantHeader {
		t.Errorf("first line = %q, want %q", got, wantHeader)
	}
	wantBody := original[len(original)-supFileTail:]
	if !bytes.Equal(entry[nl+1:], wantBody) {
		t.Errorf("body is %d bytes and is not the last %d bytes of the original", len(entry)-nl-1, supFileTail)
	}
}

// SUP-007: broken DB. A corrupt aam.db does not stop the bundle; the manifest notes it and run folders are
// taken by name (newest 10 by name) because there are no DB rows to read.
func TestSUP007_CorruptDBBundleStillWrittenRunFoldersByName(t *testing.T) {
	f := newFixture(t, false)
	p := f.env.Paths

	mustWrite(t, p.DB(), []byte("this is not a sqlite database\x00\x01garbage"))
	for i := 1; i <= 12; i++ {
		dir, err := runlog.Create(p.RunLogsDir(), runStart(i), "backup", "cloud", "", int64(i))
		if err != nil {
			t.Fatalf("runlog.Create %d: %v", i, err)
		}
		mustWrite(t, filepath.Join(dir.Path, "run.jsonl"), []byte("{\"event\":\"run\"}\n"))
	}

	env := f.baseEnv()
	env.Store = func(ctx context.Context) (*store.DB, error) {
		db, _, err := store.Open(ctx, store.OpenOptions{
			Mode: store.ModeTool,
			Root: rootOf(p),
			Now:  func() time.Time { return f.now },
		})
		return db, err
	}

	path, err := Build(context.Background(), env, Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build with a corrupt aam.db must still write the bundle: %v", err)
	}
	b := openBundle(t, path)

	manifest := strings.ToLower(string(b.data["manifest.txt"]))
	if !strings.Contains(manifest, "aam.db") && !strings.Contains(manifest, "database") {
		t.Errorf("manifest.txt does not note the database error: %q", manifest)
	}

	leaves := runFolderLeaves(b)
	if len(leaves) != supBundleRunFolders {
		t.Errorf("run folders = %d, want the newest %d by name", len(leaves), supBundleRunFolders)
	}
	for i := 3; i <= 12; i++ {
		if !hasLeafForID(leaves, int64(i)) {
			t.Errorf("run folder %d (newer by name) missing", i)
		}
	}
	for i := 1; i <= 2; i++ {
		if hasLeafForID(leaves, int64(i)) {
			t.Errorf("run folder %d (older by name) should not be included", i)
		}
	}
}

// SUP-008: broken config. Invalid TOML is still included, redacted line by line.
func TestSUP008_InvalidConfigIncludedRedacted(t *testing.T) {
	f := newFixture(t, true)
	invalid := "schema_version = = 1\n[notifications\nhealthcheck_url = \"https://hc-ping.com/" + testHCToken +
		"\"\nsmtp_password = \"" + testSMTPPass + "\"\n"
	mustWrite(t, f.env.Paths.Config(), []byte(invalid))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build with invalid config: %v", err)
	}
	b := openBundle(t, path)
	if !b.has("config.toml") {
		t.Fatalf("config.toml missing from bundle")
	}
	assertRedactedConfig(t, "config.toml", string(b.data["config.toml"]))
}

// SUP-009: secrets unreadable. secrets.txt says so; no value leaks; the bundle is still written.
func TestSUP009_UnreadableSecretsNotedInSecretsTxt(t *testing.T) {
	f := newFixture(t, true)
	env := f.baseEnv()
	env.Secrets = func() (map[string]string, error) {
		return nil, errors.New("dpapi unseal failed")
	}

	path, err := Build(context.Background(), env, Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build with unreadable secrets: %v", err)
	}
	b := openBundle(t, path)
	if !strings.Contains(string(b.data["secrets.txt"]), "unreadable (AAM-SYS-14)") {
		t.Errorf("secrets.txt = %q, want it to say unreadable (AAM-SYS-14)", b.data["secrets.txt"])
	}
	for _, name := range b.names {
		if bytes.Contains(b.data[name], []byte(testSMTPPass)) || bytes.Contains(b.data[name], []byte(testNASPass)) {
			t.Errorf("entry %s leaks a secret value", name)
		}
	}
}

// SUP-010: atomic write. A failed final step leaves no final zip and no .tmp file, and returns an error.
// The failure is forced by a directory that already holds the final zip name (rename onto it fails). There is
// no write-failure seam in the public API.
func TestSUP010_FailedWriteLeavesNoZipAndNoTmpFile(t *testing.T) {
	f := newFixture(t, true)

	// Positive control: the same call with a free name writes a zip, so the failure below is the forced one.
	control, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("control Build with a free name failed: %v", err)
	}
	if fi, err := os.Stat(control); err != nil || fi.IsDir() {
		t.Fatalf("control bundle %s not written: %v", control, err)
	}

	out := filepath.Join(t.TempDir(), "support-out")
	name := filepath.Base(f.env.Paths.SupportZip(f.now))
	if err := os.MkdirAll(filepath.Join(out, name), 0o750); err != nil {
		t.Fatalf("mkdir occupied final name: %v", err)
	}

	_, err = Build(context.Background(), f.baseEnv(), Options{OutDir: out})
	if err == nil {
		t.Fatalf("Build succeeded although the final zip name is occupied")
	}

	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("read OutDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary file %s left behind", e.Name())
		}
		if e.Name() == name && !e.IsDir() {
			t.Errorf("final zip %s exists after a failed write", name)
		}
	}
}

// SUP-011: support must not be imported by notify or mail. Checked with go list -deps.
func TestSUP011_NotImportedByNotifyOrMail(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve module root: %v", err)
	}
	for _, pkg := range []string{"aam/internal/notify", "aam/internal/mail"} {
		cmd := exec.Command("go", "list", "-deps", pkg)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps %s: %v", pkg, err)
		}
		for _, dep := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			dep = strings.TrimSpace(dep)
			if dep == "aam/internal/support" || strings.HasPrefix(dep, "aam/internal/support/") {
				t.Errorf("%s depends on %s; support must never be imported by alert code", pkg, dep)
			}
		}
	}
}
