package support

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// With NoFileNames the trace tails hold no path-like value; without it they are kept as written.
func TestTraceTailRedactsPathsWithNoFileNames(t *testing.T) {
	const secretPath = `D:\Clients\Kochi-Ledger-Folder`
	line := `{"step":"S6","facts":{"read_path":"` + strings.ReplaceAll(secretPath, `\`, `\\`) + `","from_drive":true,"n":3}}` + "\n"
	f := newFixture(t, true)
	mustWrite(t, filepath.Join(f.env.Paths.TraceDir(), f.dayName(0)+".jsonl"), []byte("partial cut line\n"+line))

	path, err := Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b := openBundle(t, path)
	found := false
	for name, data := range b.data {
		if strings.HasPrefix(name, "trace/") {
			found = true
			if !strings.Contains(string(data), "Kochi-Ledger") {
				t.Fatalf("plant missing without the option: %s", data)
			}
		}
	}
	if !found {
		t.Fatal("no trace entry without the option")
	}

	path, err = Build(context.Background(), f.baseEnv(), Options{OutDir: t.TempDir(), NoFileNames: true})
	if err != nil {
		t.Fatal(err)
	}
	b = openBundle(t, path)
	kept := false
	for name, data := range b.data {
		if strings.Contains(string(data), "Kochi-Ledger") {
			t.Errorf("%s holds a client path with NoFileNames", name)
		}
		if strings.HasPrefix(name, "trace/") {
			kept = true
			if !strings.Contains(string(data), `"from_drive":true`) || !strings.Contains(string(data), "<redacted>") {
				t.Errorf("trace not kept with redaction: %s", data)
			}
		}
	}
	if !kept {
		t.Fatal("trace entry dropped entirely")
	}
}
