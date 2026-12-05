//go:build livebox

package livebox

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func snapPut(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWriteDaySnapshot(t *testing.T) {
	d := t.TempDir()
	src, nas, cloud, ver, ev := filepath.Join(d, "src"), filepath.Join(d, "nas"), filepath.Join(d, "cloud"), filepath.Join(d, "nas", "_versions"), filepath.Join(d, "ev")
	for _, r := range []string{src, nas, cloud, ev} {
		if err := os.MkdirAll(r, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	snapPut(t, src, "FY2026-27/a.txt", "aaa")
	snapPut(t, src, "FY2026-27/b.txt", "bbb")
	snapPut(t, src, "FY2026-27/sub/c.txt", "ccc")
	snapPut(t, src, "Other/o.txt", "o")
	// nas: a same, b differs, c missing, x extra, old FY folder not on src, versions folder
	snapPut(t, nas, "FY2026-27/a.txt", "aaa")
	snapPut(t, nas, "FY2026-27/b.txt", "BBB")
	snapPut(t, nas, "FY2026-27/x.txt", "x")
	snapPut(t, nas, "Other/o.txt", "o")
	snapPut(t, nas, "FY2025-26/old.txt", "old")
	snapPut(t, nas, "_versions/2026/v.txt", "v")
	// cloud: identical to src plus marker
	for _, f := range []string{"FY2026-27/a.txt:aaa", "FY2026-27/b.txt:bbb", "FY2026-27/sub/c.txt:ccc", "Other/o.txt:o", ".AAM_TARGET_MOUNTED:m"} {
		k, v, _ := strings.Cut(f, ":")
		snapPut(t, cloud, k, v)
	}

	err := WriteDaySnapshot(ev, "2027-03-30", time.Now(), SnapPlace{Name: "src", Root: src}, []SnapPlace{
		{Name: "nas", Root: nas, SkipTop: []string{"_versions"}},
		{Name: "cloud", Root: cloud},
		{Name: "nas_versions", Root: ver},
		{Name: "gone", Root: filepath.Join(d, "nope")},
	})
	if err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("want error naming the missing place, got %v", err)
	}
	f, err := os.Open(filepath.Join(ev, EvSnapshots))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		t.Fatal("no snapshot line")
	}
	var line SnapLine
	if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if got := line.Places["src"]; got.Files != 4 || got.Bytes != 3+3+3+1 || got.Folders["FY2026-27"].Files != 3 || got.Folders["Other"].Files != 1 {
		t.Errorf("src info %+v", got)
	}
	if got := line.Places["nas"]; got.Files != 5 {
		t.Errorf("nas files %d (versions must be excluded)", got.Files)
	}
	if got := line.Places["cloud"]; got.Files != 4 {
		t.Errorf("cloud files %d (marker must not count)", got.Files)
	}
	if got := line.Places["nas_versions"]; got.Files != 1 {
		t.Errorf("versions %+v", got)
	}
	want := map[string]int{"missing_on_nas": 1, "differ_on_nas": 1, "extra_on_nas": 1, "missing_on_cloud": 0, "differ_on_cloud": 0, "extra_on_cloud": 0}
	for k, v := range want {
		if line.Diff[k] != v {
			t.Errorf("diff %s = %d, want %d", k, line.Diff[k], v)
		}
	}
	if line.ExtraTopFolders["nas"]["FY2025-26"].Files != 1 {
		t.Errorf("extra top folders %+v", line.ExtraTopFolders)
	}
	if line.Places["gone"].Error == "" {
		t.Error("missing place must carry an error")
	}
	dd := filepath.Join(ev, EvManifests, "2027-03-30")
	for _, n := range []string{"src.csv", "nas.csv", "cloud.csv", "nas_versions.csv", "diff.txt"} {
		if _, err := os.Stat(filepath.Join(dd, n)); err != nil {
			t.Errorf("missing %s", n)
		}
	}
	if _, err := os.Stat(filepath.Join(dd, "gone.csv")); err == nil {
		t.Error("no csv for an unreadable place")
	}
	csvb, _ := os.ReadFile(filepath.Join(dd, "src.csv"))
	if !strings.HasPrefix(string(csvb), "relpath,size,mtime_utc,sha256\nFY2026-27/a.txt,3,") {
		t.Errorf("csv head: %q", csvb)
	}
	dt, _ := os.ReadFile(filepath.Join(dd, "diff.txt"))
	for _, s := range []string{"== missing_on_nas (1) ==\nFY2026-27/sub/c.txt", "== differ_on_nas (1) ==\nFY2026-27/b.txt", "== extra_on_nas (1) ==\nFY2026-27/x.txt", "FY2025-26 (1 files"} {
		if !strings.Contains(string(dt), s) {
			t.Errorf("diff.txt lacks %q:\n%s", s, dt)
		}
	}
}

func TestSnapDiffCap(t *testing.T) {
	var sb strings.Builder
	items := make([]string, 600)
	for i := range items {
		items[i] = "p"
	}
	snapSection(&sb, "x", items)
	if n := strings.Count(sb.String(), "\n"); n != 1+500+1+1 {
		t.Errorf("lines %d", n)
	}
}

func TestSnapshotEmptyTarget(t *testing.T) {
	d := t.TempDir()
	src, nas, ev := filepath.Join(d, "src"), filepath.Join(d, "nas"), filepath.Join(d, "ev")
	for _, r := range []string{src, nas, ev} {
		if err := os.MkdirAll(r, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	snapPut(t, src, "FY1/a.txt", "a")
	snapPut(t, src, "FY1/b.txt", "b")
	if err := WriteDaySnapshot(ev, "2027-01-01", time.Now(), SnapPlace{Name: "src", Root: src}, []SnapPlace{{Name: "nas", Root: nas}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(ev, EvManifests, "2027-01-01", "nas.csv"))
	if err != nil || string(b) != "relpath,size,mtime_utc,sha256\n" {
		t.Fatalf("empty place must give a header-only csv: %q %v", b, err)
	}
	raw, _ := os.ReadFile(filepath.Join(ev, EvSnapshots))
	var line SnapLine
	if err := json.Unmarshal(raw, &line); err != nil {
		t.Fatal(err)
	}
	if line.Diff["missing_on_nas"] != 2 {
		t.Errorf("diff %+v", line.Diff)
	}
}
