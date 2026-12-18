package main

// Tests of the Google tools preparation (tools.go, P310) with a small fake gcloud zip: the first unpack, the reuse, a
// fresh unpack after a broken marker, a missing file, a half-made temporary folder or a gcloud that does not start, a
// wrong zip refused, low free space, remove, a second window at the same time, a lock held by another process that is
// killed, Ctrl+C in the middle, the fall-back folder for a long path, and the -check lines.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const tVer = "595.0.0"

// fakeZip writes a gcloud-shaped zip (top folder google-cloud-sdk) and returns its path and the pin for it.
func fakeZip(t *testing.T, dir string, extra map[string]string) (string, Pin) {
	t.Helper()
	files := map[string]string{
		"VERSION":                            tVer + "\n",
		"LICENSE":                            "fake",
		"lib/gcloud.py":                      "# fake",
		"platform/bundledpython/python.exe":  "MZ fake",
		"lib/googlecloudsdk/deep/a/b/c/d.py": strings.Repeat("x", 5000),
		"bin/gcloud.cmd":                     "@echo fake",
	}
	for k, v := range extra {
		files[k] = v
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, d := range []string{"google-cloud-sdk/", "google-cloud-sdk/lib/", "google-cloud-sdk/empty/"} {
		if _, err := zw.Create(d); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range files {
		w, err := zw.Create("google-cloud-sdk/" + k)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(v))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "google-cloud-sdk-"+tVer+"-windows-x86_64-bundled-python.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(buf.Bytes())
	return p, Pin{Version: tVer, URL: "https://example.invalid/" + filepath.Base(p), SHA256: hex.EncodeToString(h[:]), Bytes: int64(buf.Len())}
}

type toolsH struct {
	t        *Tools
	out      *bytes.Buffer
	base     string
	written  atomic.Int64
	versions atomic.Int64
}

func newTools(t *testing.T) *toolsH {
	t.Helper()
	dir := t.TempDir()
	zp, pin := fakeZip(t, dir, nil)
	h := &toolsH{out: &bytes.Buffer{}, base: filepath.Join(dir, "tools")}
	h.t = &Tools{Zip: zp, Pin: pin, Bases: []string{h.base}, Out: &syncBuf{b: h.out}, Retry: 2 * time.Second, Wait: 30 * time.Second,
		Free: func(string) (uint64, error) { return 50 << 30, nil },
		Version: func(root string) (string, error) {
			h.versions.Add(1)
			return GcloudVersionFile(root), nil
		},
		OnFile: func(int) { h.written.Add(1) }}
	return h
}

// syncBuf is a bytes.Buffer for writers in several goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  *bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }

func (h *toolsH) root() string { return filepath.Join(h.base, "gcloud-"+tVer) }

func (h *toolsH) prepare(t *testing.T) string {
	t.Helper()
	root, release, err := h.t.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare: %v\n%s", err, h.out)
	}
	release()
	return root
}

func problemKey(err error) string {
	if p := Classify(err); p != nil {
		return p.Key
	}
	return ""
}

func TestToolsFirstUnpack(t *testing.T) {
	h := newTools(t)
	root := h.prepare(t)
	if root != h.root() {
		t.Fatalf("root %s, want %s", root, h.root())
	}
	for _, f := range []string{"lib/gcloud.py", "platform/bundledpython/python.exe", "lib/googlecloudsdk/deep/a/b/c/d.py", "VERSION", toolsMarker} {
		if !fileExists(filepath.Join(root, filepath.FromSlash(f))) {
			t.Errorf("%s missing", f)
		}
	}
	if fi, err := os.Stat(filepath.Join(root, "empty")); err != nil || !fi.IsDir() {
		t.Errorf("empty folder of the zip not made: %v", err)
	}
	m, err := readMarker(root)
	if err != nil || m.Files != 6 || m.Version != tVer || m.SHA256 != h.t.Pin.SHA256 {
		t.Errorf("marker %+v %v", m, err)
	}
	if h.written.Load() != 6 {
		t.Errorf("files written: %d", h.written.Load())
	}
	o := h.out.String()
	if !strings.Contains(o, PrepareText+" 100%") || !strings.Contains(o, "Google tools ready (gcloud "+tVer) {
		t.Errorf("output:\n%s", o)
	}
	if es, _ := filepath.Glob(filepath.Join(h.base, tmpPrefix+"*")); len(es) > 0 {
		t.Errorf("temporary folder left: %v", es)
	}
}

func TestToolsReuse(t *testing.T) {
	h := newTools(t)
	h.prepare(t)
	h.out.Reset()
	h.prepare(t)
	if h.written.Load() != 6 {
		t.Errorf("unpacked again: %d files written", h.written.Load())
	}
	if h.versions.Load() != 2 {
		t.Errorf("gcloud version runs: %d (each run checks that gcloud starts)", h.versions.Load())
	}
	if o := h.out.String(); strings.Contains(o, PrepareText) || !strings.Contains(o, "Google tools: ready in") {
		t.Errorf("output of the second run:\n%s", o)
	}
}

func TestToolsBrokenCopyIsUnpackedAgain(t *testing.T) {
	cases := map[string]func(h *toolsH){
		"corrupt marker": func(h *toolsH) {
			os.WriteFile(filepath.Join(h.root(), toolsMarker), []byte("version=595.0.0\nsha256=00\nfiles=x\n"), 0o600)
		},
		"marker of another zip": func(h *toolsH) {
			m, _ := readMarker(h.root())
			m.SHA256 = strings.Repeat("a", 64)
			os.WriteFile(filepath.Join(h.root(), toolsMarker), []byte(m.text()), 0o600)
		},
		"no marker": func(h *toolsH) { os.Remove(filepath.Join(h.root(), toolsMarker)) },
		"missing file": func(h *toolsH) {
			os.Remove(filepath.Join(h.root(), "lib", "googlecloudsdk", "deep", "a", "b", "c", "d.py"))
		},
		"changed size": func(h *toolsH) { os.WriteFile(filepath.Join(h.root(), "LICENSE"), []byte("longer than before"), 0o600) },
		"extra file":   func(h *toolsH) { os.WriteFile(filepath.Join(h.root(), "lib", "new.py"), []byte("x"), 0o600) },
		"partial temp folder and no final folder": func(h *toolsH) {
			os.RemoveAll(h.root())
			os.MkdirAll(filepath.Join(h.base, tmpPrefix+"99999", "lib"), 0o700)
			os.WriteFile(filepath.Join(h.base, tmpPrefix+"99999", "lib", "gcloud.py"), []byte("half"), 0o600)
			os.MkdirAll(filepath.Join(h.base, trashPrefix+"1-2", "x"), 0o700)
		},
		"gcloud does not start": func(h *toolsH) {
			first := true
			old := h.t.Version
			h.t.Version = func(root string) (string, error) {
				if first {
					first = false
					return "", errors.New("python.exe: bad image")
				}
				return old(root)
			}
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			h := newTools(t)
			h.prepare(t)
			breakIt(h)
			h.out.Reset()
			h.prepare(t)
			if h.written.Load() != 12 {
				t.Errorf("not unpacked again: %d files written", h.written.Load())
			}
			if why := h.t.quickCheck(h.root()); why != "" {
				t.Errorf("after the new unpack: %s", why)
			}
			if !fileExists(filepath.Join(h.root(), "lib", "googlecloudsdk", "deep", "a", "b", "c", "d.py")) || fileExists(filepath.Join(h.root(), "lib", "new.py")) {
				t.Error("the folder is not a fresh unpack")
			}
			es, _ := os.ReadDir(h.base)
			for _, e := range es {
				if strings.HasPrefix(e.Name(), tmpPrefix) || strings.HasPrefix(e.Name(), trashPrefix) {
					t.Errorf("left over: %s", e.Name())
				}
			}
			if name != "partial temp folder and no final folder" && !strings.Contains(h.out.String(), "They are prepared again") {
				t.Errorf("output:\n%s", h.out)
			}
		})
	}
}

func TestToolsWrongOrMissingZipIsRefused(t *testing.T) {
	h := newTools(t)
	good := h.t.Pin
	h.t.Pin.SHA256 = strings.Repeat("0", 64)
	_, _, err := h.t.Prepare(context.Background())
	if problemKey(err) != "gcloud-zip-wrong" || !strings.Contains(errText(err), "Fix: Delete this kit folder") {
		t.Errorf("wrong hash: %v", err)
	}
	h.t.Pin = good
	h.t.Pin.Bytes++
	if _, _, err := h.t.Prepare(context.Background()); problemKey(err) != "gcloud-zip-wrong" {
		t.Errorf("wrong size: %v", err)
	}
	h.t.Pin = good
	b, _ := os.ReadFile(h.t.Zip)
	b[len(b)/2] ^= 1
	os.WriteFile(h.t.Zip, b, 0o600)
	if _, _, err := h.t.Prepare(context.Background()); problemKey(err) != "gcloud-zip-wrong" {
		t.Errorf("changed byte: %v", err)
	}
	os.Remove(h.t.Zip)
	if _, _, err := h.t.Prepare(context.Background()); problemKey(err) != "gcloud-zip-missing" {
		t.Errorf("missing zip: %v", err)
	}
	if _, err := os.Stat(h.base); !os.IsNotExist(err) {
		t.Error("something was made in the tools folder for a refused zip")
	}
	if h.written.Load() != 0 {
		t.Error("a refused zip was unpacked")
	}
}

func TestToolsZipWithBadNamesIsRefused(t *testing.T) {
	for _, bad := range []string{"../evil.txt", "lib/../../evil.txt", "C:/evil.txt", `lib\..\..\evil.txt`} {
		dir := t.TempDir()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("google-cloud-sdk/VERSION")
		w.Write([]byte(tVer))
		w, _ = zw.Create("google-cloud-sdk/" + bad)
		w.Write([]byte("x"))
		zw.Close()
		zp := filepath.Join(dir, "g.zip")
		os.WriteFile(zp, buf.Bytes(), 0o600)
		hs := sha256.Sum256(buf.Bytes())
		tl := &Tools{Zip: zp, Pin: Pin{Version: tVer, SHA256: hex.EncodeToString(hs[:])}, Bases: []string{filepath.Join(dir, "tools")},
			Free: func(string) (uint64, error) { return 50 << 30, nil }, Version: func(string) (string, error) { return tVer, nil }}
		if _, _, err := tl.Prepare(context.Background()); problemKey(err) != "gcloud-zip-wrong" {
			t.Errorf("%q: %v", bad, err)
		}
		if fileExists(filepath.Join(dir, "evil.txt")) {
			t.Errorf("%q: written outside", bad)
		}
	}
}

func TestToolsLowFreeSpace(t *testing.T) {
	h := newTools(t)
	h.t.Free = func(string) (uint64, error) { return 300 << 20, nil }
	_, _, err := h.t.Prepare(context.Background())
	if problemKey(err) != "tools-space" || !strings.Contains(errText(err), "only 300 MB free") || !strings.Contains(errText(err), "about 1 GB") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(h.root()); !os.IsNotExist(err) || h.written.Load() != 0 {
		t.Error("unpacked anyway")
	}
	// A complete copy needs no space: it is used.
	h.t.Free = func(string) (uint64, error) { return 50 << 30, nil }
	h.prepare(t)
	h.t.Free = func(string) (uint64, error) { return 1, nil }
	h.prepare(t)
}

func TestToolsRemove(t *testing.T) {
	h := newTools(t)
	root, release, err := h.t.Prepare(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// In use: refused, nothing deleted.
	if _, err := h.t.Remove(); problemKey(err) != "tools-busy" {
		t.Errorf("remove while in use: %v", err)
	}
	if h.t.quickCheck(root) != "" {
		t.Fatal("the tools were touched while in use")
	}
	release()
	os.WriteFile(filepath.Join(h.base, "not ours.txt"), []byte("x"), 0o600)
	lines, err := h.t.Remove()
	if err != nil || !strings.Contains(strings.Join(lines, " "), "prepares them again next time") {
		t.Fatalf("%v %v", lines, err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Error("tools still there")
	}
	if !fileExists(filepath.Join(h.base, "not ours.txt")) {
		t.Error("a file that is not ours was deleted")
	}
	os.Remove(filepath.Join(h.base, "not ours.txt"))
	h.t.Remove()
	if _, err := os.Stat(h.base); !os.IsNotExist(err) {
		t.Error("the empty tools folder stays")
	}
	lines, err = h.t.Remove()
	if err != nil || !strings.Contains(strings.Join(lines, " "), "nothing to remove") {
		t.Errorf("%v %v", lines, err)
	}
	h.prepare(t) // and it is prepared again
}

func TestToolsTwoWindowsAtOnce(t *testing.T) {
	h := newTools(t)
	h.t.OnFile = func(int) { h.written.Add(1); time.Sleep(20 * time.Millisecond) } // a slow disk
	h.t.Workers = 1
	type res struct {
		root    string
		release func()
		err     error
	}
	results := make(chan res, 2)
	for i := 0; i < 2; i++ {
		go func() {
			r, rel, err := h.t.Prepare(context.Background())
			results <- res{r, rel, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.root != b.root {
		t.Fatalf("%+v %+v\n%s", a, b, h.out)
	}
	if h.written.Load() != 6 {
		t.Errorf("unpacked %d files: both windows unpacked", h.written.Load())
	}
	if !strings.Contains(h.out.String(), "Another AAM Cloud Setup window is preparing the Google tools") {
		t.Errorf("the waiting window said nothing:\n%s", h.out)
	}
	// Both hold the tools. A third window finds them broken: it must not delete them under the others.
	os.Remove(filepath.Join(a.root, "LICENSE"))
	if _, _, err := h.t.Prepare(context.Background()); problemKey(err) != "tools-busy" {
		t.Errorf("third window: %v", err)
	}
	if !fileExists(filepath.Join(a.root, "lib", "gcloud.py")) {
		t.Error("the tools were deleted under a running window")
	}
	a.release()
	b.release()
	h.prepare(t) // now it may prepare them again
	if h.written.Load() != 12 {
		t.Errorf("written %d", h.written.Load())
	}
}

// A lock is held by the kernel: when the process that holds it is killed, the lock is gone (no stale lock).
func TestToolsLockOfAKilledProcessIsFree(t *testing.T) {
	h := newTools(t)
	root := h.prepare(t)
	ready := filepath.Join(t.TempDir(), "ready")
	p := exec.Command(os.Args[0], "-test.run=^$")
	p.Env = append(os.Environ(), "AAM_TEST_HOLD_LOCK="+filepath.Join(h.base, useLockName), "AAM_TEST_HOLD_READY="+ready)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Process.Kill()
	for i := 0; i < 200 && !fileExists(ready); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !fileExists(ready) {
		t.Fatal("the helper did not take the lock")
	}
	if _, err := h.t.Remove(); problemKey(err) != "tools-busy" {
		t.Errorf("remove while another process uses the tools: %v", err)
	}
	p.Process.Kill()
	p.Wait()
	if _, err := h.t.Remove(); err != nil {
		t.Errorf("remove after the other process was killed: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Error("not removed")
	}
}

// holdLockForTest is the helper process of TestToolsLockOfAKilledProcessIsFree (called from TestMain).
func holdLockForTest() {
	l, ok, err := tryLockFile(os.Getenv("AAM_TEST_HOLD_LOCK"), false)
	if err != nil || !ok {
		os.Exit(3)
	}
	os.WriteFile(os.Getenv("AAM_TEST_HOLD_READY"), []byte("x"), 0o600)
	time.Sleep(2 * time.Minute)
	l.Unlock()
	os.Exit(0)
}

func TestToolsStopInTheMiddleLeavesNothing(t *testing.T) {
	h := newTools(t)
	ctx, cancel := context.WithCancel(context.Background())
	h.t.Workers = 1
	h.t.OnFile = func(n int) {
		if n == 2 {
			cancel()
		}
	}
	if _, _, err := h.t.Prepare(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	es, _ := os.ReadDir(h.base)
	for _, e := range es {
		if e.IsDir() {
			t.Errorf("left: %s", e.Name())
		}
	}
	h.t.OnFile = nil
	h.prepare(t)
}

func TestToolsLongPathUsesTheFallback(t *testing.T) {
	h := newTools(t)
	long := filepath.Join(h.base, strings.Repeat("l", maxToolPath))
	short := filepath.Join(h.base, "short")
	h.t.Bases = []string{long, short}
	root := h.prepare(t)
	if root != filepath.Join(short, "gcloud-"+tVer) {
		t.Errorf("root %s", root)
	}
	if _, err := os.Stat(long); !os.IsNotExist(err) {
		t.Error("the long folder was made")
	}
	// No folder fits: a plain problem.
	h.t.Bases = []string{long}
	if _, _, err := h.t.Prepare(context.Background()); problemKey(err) != "tools-folder" || !strings.Contains(errText(err), "too long") {
		t.Errorf("%v", err)
	}
}

func TestDefaultToolBases(t *testing.T) {
	t.Setenv("LOCALAPPDATA", `C:\Users\someone\AppData\Local`)
	t.Setenv("SystemDrive", "D:")
	b := DefaultToolBases()
	if len(b) != 2 || b[0] != `C:\Users\someone\AppData\Local\AAMCloudSetup` || (b[1] != `D:\AAMgcloud` && !testBuild) {
		t.Errorf("%v", b)
	}
	// The real numbers: a long domain profile still fits with the deepest file of gcloud 595.0.0 (147 characters).
	root := filepath.Join(`C:\Users\Administrator.CORPDOMAIN\AppData\Local`, ToolsBaseName, "gcloud-595.0.0")
	if n := len(root) + 1 + 147; n > maxToolPath {
		t.Errorf("a long profile path needs %d characters", n)
	}
	if p := GcloudPin(); p.ZipName() != "google-cloud-sdk-"+p.Version+"-windows-x86_64-bundled-python.zip" {
		t.Errorf("zip name %q", p.ZipName())
	}
}

func TestCheckKitLines(t *testing.T) {
	h := newTools(t)
	var out bytes.Buffer
	if CheckKit(h.t, "", &out) != 0 || !strings.Contains(out.String(), "gcloud zip: OK") || !strings.Contains(out.String(), "not prepared yet") {
		t.Errorf("%s", out.String())
	}
	if _, err := os.Stat(h.base); !os.IsNotExist(err) {
		t.Error("-check made the tools folder")
	}
	h.prepare(t)
	out.Reset()
	if CheckKit(h.t, "", &out) != 0 || !strings.Contains(out.String(), "prepared and complete in "+h.root()) {
		t.Errorf("%s", out.String())
	}
	os.Remove(filepath.Join(h.root(), "VERSION"))
	out.Reset()
	if CheckKit(h.t, "", &out) != 0 || !strings.Contains(out.String(), "is not complete") || !strings.Contains(out.String(), "prepares the tools again") {
		t.Errorf("an incomplete copy is a note, not a failure: %s", out.String())
	}
	h.t.Pin.SHA256 = strings.Repeat("1", 64)
	out.Reset()
	if CheckKit(h.t, "", &out) != 1 || !strings.Contains(out.String(), "gcloud zip: FAILED") || !strings.Contains(out.String(), "Cloud Setup check: FAILED") {
		t.Errorf("%s", out.String())
	}
}
