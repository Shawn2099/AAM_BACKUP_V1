package support

// M6-C19-T tests (test writer): SUP-012..015 of spec 24 s13, the rows that bundle_test.go (SUP-001..011) does not cover.
//
// Which of these pass on arrival is recorded in the report. Every one that passes is a regression lock on behaviour
// that bundle.go already implements (the spec rows were written after the code); a failure here means the code writer
// must not weaken the test. The helpers of bundle_test.go (fixture, openBundle, runFolderLeaves, mustWrite, jsonEscaped,
// testGCSKeyJSON, ...) are reused. Helpers defined here start with "sx" to avoid clashes.

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/runlog"
	"aam/internal/store"
)

// sxNoSecretList is a secrets source that fails, so the scrubber has no value list (only the PEM backstop and the
// secret-key settings remain).
func sxNoSecretList() (map[string]string, error) {
	return nil, fmt.Errorf("secrets not readable in this test")
}

// sxAssertNoKeyBytes fails the test when any entry holds the key body, the raw PEM block, the JSON-escaped PEM block
// or any PEM marker.
func sxAssertNoKeyBytes(t *testing.T, b bundle, pem string) {
	t.Helper()
	escaped := jsonEscaped(t, pem)
	for _, name := range b.names {
		body := b.data[name]
		if bytes.Contains(body, []byte(testPEMBody)) {
			t.Errorf("entry %s contains the key body %q", name, testPEMBody)
		}
		if bytes.Contains(body, []byte(pem)) {
			t.Errorf("entry %s contains the raw PEM block", name)
		}
		if bytes.Contains(body, []byte(escaped)) {
			t.Errorf("entry %s contains the JSON-escaped PEM block", name)
		}
		if bytes.Contains(body, []byte("PRIVATE KEY-----")) {
			t.Errorf("entry %s still contains a PEM marker", name)
		}
	}
}

// SUP-012 (R3): JSON-escaped PEM scrub with the secret list present. A log holds the PEM as a JSON string (literal \n
// escapes), the same PEM as raw multi-line text, and one PEM body line alone. None of the key bytes may survive in any
// entry. The lone body line is only removable by the per-line rule of the secret list, so this case needs the list.
func TestSUP012_JSONEscapedAndRawPEMScrubbedWithSecretList(t *testing.T) {
	f := newFixture(t, true)
	pem := "-----BEGIN PRIVATE KEY-----\n" + testPEMBody + "\n-----END PRIVATE KEY-----\n"

	planted := strings.Join([]string{
		`{"msg":"escaped key","private_key":"` + jsonEscaped(t, pem) + `"}`,
		`{"msg":"raw key follows"}`,
		pem,
		testPEMBody,
		`{"msg":"after the key"}`,
	}, "\n") + "\n"
	f.writeAppLog("aam", 0, []byte(planted))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)
	if !b.has("logs/aam-" + f.dayName(0) + ".jsonl") {
		t.Fatalf("planted log missing from bundle; entries: %v", b.names)
	}
	sxAssertNoKeyBytes(t, b, pem)
}

// SUP-012 (R3): the same log with the secret list empty. The PEM backstop regex alone must remove the escaped and the
// raw block, so no key body and no marker survive in any entry.
func TestSUP012_PEMBackstopRemovesEscapedAndRawBlockWhenSecretListEmpty(t *testing.T) {
	f := newFixture(t, true)
	pem := "-----BEGIN PRIVATE KEY-----\n" + testPEMBody + "\n-----END PRIVATE KEY-----\n"

	planted := strings.Join([]string{
		`{"msg":"escaped key","private_key":"` + jsonEscaped(t, pem) + `"}`,
		pem,
		`{"msg":"after the key"}`,
	}, "\n") + "\n"
	f.writeAppLog("aam", 0, []byte(planted))

	env := f.baseEnv()
	env.Secrets = sxNoSecretList

	path, err := Build(context.Background(), env, Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build with no secret list: %v", err)
	}
	b := openBundle(t, path)
	if !strings.Contains(string(b.data["secrets.txt"]), "unreadable (AAM-SYS-14)") {
		t.Fatalf("precondition: secrets.txt should say unreadable so that the list is empty; got %q", b.data["secrets.txt"])
	}
	sxAssertNoKeyBytes(t, b, pem)
}

// SUP-013 (R3): manifest.txt is the last zip entry, and it lists every other entry with the size that entry has in the
// zip (after redaction).
func TestSUP013_ManifestIsLastAndListsEveryOtherEntry(t *testing.T) {
	f := newFixture(t, true)
	p := f.env.Paths

	mustWrite(t, p.Config(), []byte(redactionConfig()))
	mustWrite(t, p.ConfigBak(), []byte(redactionConfig()))
	f.writeAppLog("aam", 0, []byte("{\"msg\":\"day 0\"}\n"))
	f.writeAppLog("aam", 1, []byte("{\"msg\":\"day 1\"}\n"))
	f.setSetting("admin_hash", testAdminHash)
	f.seedRuns(3, []byte("{\"event\":\"run\"}\n"))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	if len(b.names) < 2 {
		t.Fatalf("bundle has %d entries, want several; entries: %v", len(b.names), b.names)
	}
	if last := b.names[len(b.names)-1]; last != "manifest.txt" {
		t.Fatalf("last zip entry = %q, want manifest.txt; entries: %v", last, b.names)
	}
	manifest := string(b.data["manifest.txt"])
	for _, name := range b.names[:len(b.names)-1] {
		want := fmt.Sprintf("\n  %s  %d bytes\n", name, len(b.data[name]))
		if !strings.Contains(manifest, want) {
			t.Errorf("manifest.txt does not list entry %q with its size %d; manifest:\n%s", name, len(b.data[name]), manifest)
		}
	}
}

// SUP-014 (R3): the database is opened read only in effect. A corrupt aam.db with a good aam.db.bak-* beside it: the
// bundle is written, aam.db keeps its bytes, the backup is untouched, nothing is moved, restored or created in Root.
// The store is opened the way the cli opens it (store.ModeTool). The whole Root tree is compared before and after.
func TestSUP014_CorruptDBWithGoodBackupIsNotTouched(t *testing.T) {
	f := newFixture(t, true)
	p := f.env.Paths
	ctx := context.Background()

	if err := f.env.DB.VacuumInto(ctx, p.DBBackup(f.now)); err != nil {
		t.Fatalf("VacuumInto backup: %v", err)
	}
	_ = f.env.DB.Close()
	garbage := []byte("this is not a sqlite database\x00\x01garbage")
	mustWrite(t, p.DB(), garbage)

	before := sxTreeSnapshot(t, p.Root)

	env := f.baseEnv()
	env.Store = func(ctx context.Context) (*store.DB, error) {
		db, _, err := store.Open(ctx, store.OpenOptions{
			Mode: store.ModeTool,
			Root: p.Root,
			Now:  func() time.Time { return f.now },
		})
		return db, err
	}

	path, err := Build(ctx, env, Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build with a corrupt aam.db must still write the bundle: %v", err)
	}
	b := openBundle(t, path)
	if !strings.Contains(strings.ToLower(string(b.data["manifest.txt"])), "database") {
		t.Errorf("manifest.txt does not note the database problem; the open was not exercised: %q", b.data["manifest.txt"])
	}

	after := sxTreeSnapshot(t, p.Root)
	sxDiffTrees(t, before, after)

	got, rErr := os.ReadFile(p.DB())
	if rErr != nil {
		t.Fatalf("aam.db missing after Build: %v", rErr)
	}
	if !bytes.Equal(got, garbage) {
		t.Errorf("aam.db was changed by the bundle (%d bytes, want the %d corrupt bytes)", len(got), len(garbage))
	}
	corrupt, _ := filepath.Glob(filepath.Join(p.Root, "aam.db.corrupt-*"))
	if len(corrupt) != 0 {
		t.Errorf("aam.db.corrupt-* created by the bundle: %v", corrupt)
	}
}

// sxTreeSnapshot maps every path under root (relative, slash-free key) to its content, or "<dir>" for a directory.
func sxTreeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			out[rel+"/"] = "<dir>"
			return nil
		}
		data, derr := os.ReadFile(path)
		if derr != nil {
			return derr
		}
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

// sxDiffTrees reports every path that was removed, created or changed between two snapshots.
func sxDiffTrees(t *testing.T, before, after map[string]string) {
	t.Helper()
	for k, v := range before {
		av, ok := after[k]
		switch {
		case !ok:
			t.Errorf("under Root, %q was removed or moved by the bundle", k)
		case av != v:
			t.Errorf("under Root, %q was changed by the bundle", k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("under Root, %q was created by the bundle", k)
		}
	}
}

// sxSeedClientNameRunFolder makes one run folder (no database, so it is found by name) holding the files that carry
// client file and folder names, one ordinary file, and a run.jsonl with copied and other events. The client token is
// CLIENT-ZETA in every name-bearing file.
func sxSeedClientNameRunFolder(t *testing.T, f *fixture) string {
	t.Helper()
	dir, err := runlog.Create(f.env.Paths.RunLogsDir(), runStart(1), "backup", "cloud", "", 1)
	if err != nil {
		t.Fatalf("runlog.Create: %v", err)
	}
	files := map[string]string{
		"copied.txt":            "CLIENT-ZETA-Ledger.xlsx\n",
		"locked.txt":            "CLIENT-ZETA-Locked.pdf\n",
		"diff.txt":              "CLIENT-ZETA-Diff.docx\n",
		"transfer.rclone.jsonl": `{"msg":"Copied (new)","object":"CLIENT-ZETA-Ledger.xlsx"}` + "\n",
		"commands.jsonl":        `{"argv":["copy","CLIENT-ZETA"]}` + "\n",
		"run.jsonl": `{"event":"copied","path":"CLIENT-ZETA-Ledger.xlsx"}` + "\n" +
			`{"event":"run","status":"SUCCESS"}` + "\n" +
			`{"event":"copied","path":"CLIENT-ZETA-Diff.docx"}` + "\n",
		"summary.txt": "ok\n",
	}
	for name, body := range files {
		mustWrite(t, filepath.Join(dir.Path, name), []byte(body))
	}
	return filepath.Base(filepath.Dir(dir.Path)) + "/" + filepath.Base(dir.Path)
}

// sxManifestLineHas reports whether some line of the manifest contains every given text.
func sxManifestLineHas(manifest string, parts ...string) bool {
	for _, line := range strings.Split(manifest, "\n") {
		ok := true
		for _, p := range parts {
			if !strings.Contains(line, p) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// SUP-015 (R3), without the option: client file names are included, and the manifest says so.
func TestSUP015_ClientNameFilesIncludedWithoutNoFileNames(t *testing.T) {
	f := newFixture(t, false)
	folder := sxSeedClientNameRunFolder(t, f)

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	for _, base := range []string{"copied.txt", "locked.txt", "diff.txt", "transfer.rclone.jsonl", "commands.jsonl", "run.jsonl", "summary.txt"} {
		if !b.has("run_logs/" + folder + "/" + base) {
			t.Errorf("%s missing from the bundle without NoFileNames; entries: %v", base, b.names)
		}
	}
	if got := b.data["run_logs/"+folder+"/copied.txt"]; !bytes.Contains(got, []byte("CLIENT-ZETA-Ledger.xlsx")) {
		t.Errorf("copied.txt lost its client name without NoFileNames: %q", got)
	}
	run := b.data["run_logs/"+folder+"/run.jsonl"]
	if !bytes.Contains(run, []byte(`"event":"copied"`)) {
		t.Errorf("run.jsonl lost its copied lines without NoFileNames: %q", run)
	}
	manifest := string(b.data["manifest.txt"])
	if !strings.Contains(manifest, "contains_client_file_names: yes") {
		t.Errorf("manifest does not say contains_client_file_names: yes\n%s", manifest)
	}
}

// SUP-015 (R3), with NoFileNames: copied.txt, locked.txt, diff.txt, *.rclone.jsonl and commands.jsonl are skipped and
// listed in the manifest; the copied event lines of run.jsonl are dropped and the drop is listed; ordinary files stay.
// No client token appears in any entry.
func TestSUP015_NoFileNamesSkipsClientNameFilesAndCopiedEvents(t *testing.T) {
	f := newFixture(t, false)
	folder := sxSeedClientNameRunFolder(t, f)

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir(), NoFileNames: true})
	if err != nil {
		t.Fatalf("Build with NoFileNames: %v", err)
	}
	b := openBundle(t, path)

	for _, base := range []string{"copied.txt", "locked.txt", "diff.txt", "transfer.rclone.jsonl", "commands.jsonl"} {
		if b.has("run_logs/" + folder + "/" + base) {
			t.Errorf("%s included with NoFileNames; it must be skipped", base)
		}
	}
	if !b.has("run_logs/" + folder + "/summary.txt") {
		t.Errorf("ordinary file summary.txt must stay with NoFileNames; entries: %v", b.names)
	}

	run, ok := b.data["run_logs/"+folder+"/run.jsonl"]
	if !ok {
		t.Fatalf("run.jsonl missing with NoFileNames; entries: %v", b.names)
	}
	if bytes.Contains(run, []byte(`"event":"copied"`)) {
		t.Errorf("run.jsonl still holds copied event lines with NoFileNames: %q", run)
	}
	if !bytes.Contains(run, []byte(`"event":"run"`)) {
		t.Errorf("run.jsonl lost its non-copied lines with NoFileNames: %q", run)
	}

	for _, name := range b.names {
		if bytes.Contains(b.data[name], []byte("CLIENT-ZETA")) {
			t.Errorf("entry %s holds a client file name with NoFileNames", name)
		}
	}

	manifest := string(b.data["manifest.txt"])
	if !strings.Contains(manifest, "contains_client_file_names: no") {
		t.Errorf("manifest does not say contains_client_file_names: no\n%s", manifest)
	}
	for _, base := range []string{"copied.txt", "locked.txt", "diff.txt", "transfer.rclone.jsonl", "commands.jsonl"} {
		if !sxManifestLineHas(manifest, base, "skipped") {
			t.Errorf("manifest does not list %s as skipped\n%s", base, manifest)
		}
	}
	if !sxManifestLineHas(manifest, "run.jsonl", "skipped") {
		t.Errorf("manifest does not record that copied lines of run.jsonl were skipped\n%s", manifest)
	}
}
