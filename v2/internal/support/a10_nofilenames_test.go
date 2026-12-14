package support

import (
	"bytes"
	"context"

	"path/filepath"
	"strings"
	"testing"

	"aam/internal/store"
)

// a10Name is a client file name planted everywhere the product records one.
const a10Name = "CLIENT-A10-Kochi-Ledger.xlsx"

// A10: with --no-filenames no zip entry may hold a client file name. Besides the run-folder files of SUP-015
// the product records names in the database (a pass row's detail: skipped files, unsupported names, the top
// deletion folders, removed partial files; an incident's vars: the locked or unsupported paths) and in more
// run-folder files (exclude.txt, full_diff.txt, recheck_diff.txt, repair.txt, the steps' .stdout and .stderr).
func TestA10_NoFileNamesLeavesNoClientNameAnywhere(t *testing.T) {
	ctx := context.Background()
	// Without the option the names are there (the plant works) and the manifest says so.
	path, err := Build(ctx, a10Seed(t).baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b := openBundle(t, path)
	for _, e := range []string{"runs_recent.json", "incidents_open.json"} {
		if !bytes.Contains(b.data[e], []byte("A10-Kochi")) {
			t.Fatalf("plant missing from %s without the option: %s", e, b.data[e])
		}
	}
	if !strings.Contains(string(b.data["manifest.txt"]), "contains_client_file_names: yes") {
		t.Errorf("manifest without the option must say yes:\n%s", b.data["manifest.txt"])
	}

	path, err = Build(ctx, a10Seed(t).baseEnv(), Options{OutDir: t.TempDir(), NoFileNames: true})
	if err != nil {
		t.Fatal(err)
	}
	b = openBundle(t, path)
	for _, name := range b.names {
		if bytes.Contains(b.data[name], []byte("A10-Kochi")) {
			t.Errorf("entry %s holds a client file name with NoFileNames", name)
		}
	}
	for _, e := range []string{"runs_recent.json", "incidents_open.json"} {
		if !b.has(e) {
			t.Errorf("%s must stay (without the names); entries: %v", e, b.names)
		}
	}
	if !strings.Contains(string(b.data["manifest.txt"]), "contains_client_file_names: no") {
		t.Errorf("manifest with the option must say no:\n%s", b.data["manifest.txt"])
	}
}

// a10Seed is a fixture whose database and run folder hold a10Name wherever the product records names.
func a10Seed(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, true)
	ids := f.seedRuns(1, []byte(`{"event":"run","msg":"start"}`+"\n"))
	ctx := context.Background()
	detail := `{"skipped":[{"path":"FY26-27\\` + a10Name + `","kind":"locked"}],"unsupported_names":["` + a10Name + `"]}`
	if err := f.env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.MergeDetail(ctx, ids[0], detail); err != nil {
			return err
		}
		return tx.PutIncident(ctx, store.Incident{
			Key: "locked|cloud|FY26-27", Class: "locked", Kind: "action", FaultCode: "AAM-LCK-01", Target: "cloud",
			FY: "FY26-27", OpenedAt: f.now, DetailJSON: `{"paths":"` + a10Name + `"}`,
		})
	}); err != nil {
		t.Fatal(err)
	}
	run, err := f.env.DB.GetRun(ctx, ids[0])
	if err != nil || run.RunDir == nil {
		t.Fatalf("run dir: %v", err)
	}
	for _, base := range []string{"exclude.txt", "full_diff.txt", "recheck_diff.txt", "repair.txt", "size.stdout", "check.stderr"} {
		mustWrite(t, filepath.Join(*run.RunDir, base), []byte("FY26-27/"+a10Name+"\n"))
	}

	return f
}
