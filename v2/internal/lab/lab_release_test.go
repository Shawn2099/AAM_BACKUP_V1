package lab_test

// The proof that a release build (no testseams tag) ignores the lab settings file completely (HARNESS.md
// "Lab build safety": a release build must be shown to ignore every lab setting). Three independent checks:
//
//  1. Behaviour: the same test run as a child process, with AAM_LAB_FILE set, sees no lab in a release
//     build and the lab (or the refusal of a bad file) in a lab build.
//  2. Sources: every product file that spells the variable's name is excluded from a release build by its
//     build constraint (evaluated with go/build/constraint, not by searching for the word).
//  3. Binary: a release aam.exe does not contain the variable's name at all, so no code in it can read the
//     variable, and with it none of the 13 keys; a lab aam.exe does (the control).

import (
	"bytes"
	"go/build/constraint"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"aam/internal/lab"
)

// The name is assembled so that this file itself does not contain it.
var envName = "AAM_" + "LAB_FILE"

func v2Root(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// TestLAB020_ReleaseIgnoresLabFile runs TestLAB020Child with and without -tags testseams.
func TestLAB020_ReleaseIgnoresLabFile(t *testing.T) {
	if os.Getenv("AAM_LAB020_CHILD") != "" {
		t.Skip("child run")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	missing := filepath.Join(t.TempDir(), "aam_sim", "L00", "lab.toml") // named but absent: a lab build refuses
	for _, tc := range []struct{ name, tags, want string }{
		{"release", "", "none"},
		{"lab_build", "testseams", "refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"test", "-count=1"}
			if tc.tags != "" {
				args = append(args, "-tags", tc.tags)
			}
			args = append(args, "-run", "^TestLAB020Child$", ".")
			cmd := exec.Command("go", args...)
			cmd.Env = append(os.Environ(), "AAM_LAB020_CHILD="+tc.want, envName+"="+missing, "AAM_HOME=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
			}
		})
	}
}

// TestLAB020Child is the child half of TestLAB020: it checks what lab.Current, lab.StripArgs and
// lab.NowFunc and lab.MonoFunc make of the environment the parent set.
func TestLAB020Child(t *testing.T) {
	want := os.Getenv("AAM_LAB020_CHILD")
	if want == "" {
		t.Skip("runs only as the child of TestLAB020")
	}
	s, err := lab.Current()
	switch want {
	case "none":
		if s != nil || err != nil {
			t.Fatalf("release build: lab.Current() = %v, %v; want nil, nil (the lab file must be ignored)", s, err)
		}
		args := []string{"aam.exe", "--lab-file", `C:\aam_sim\L00\lab.toml`, "watchdog"}
		if got := lab.StripArgs(args); len(got) != 4 {
			t.Fatalf("release build: StripArgs took the lab flag: %q", got)
		}
		if lab.Active() != nil {
			t.Fatal("release build: lab.Active() != nil")
		}
		// H2: the running-time clock is the plain process clock: it starts at zero and follows real time,
		// whatever an offset file would say.
		mono := lab.MonoFunc()
		m0 := mono()
		if m0 < 0 || m0 > time.Second {
			t.Fatalf("release build: lab.MonoFunc() starts at %v; want about 0", m0)
		}
		time.Sleep(50 * time.Millisecond)
		if d := mono() - m0; d < 40*time.Millisecond || d > 5*time.Second {
			t.Fatalf("release build: lab.MonoFunc() advanced %v over 50 ms of real time", d)
		}
		if d := time.Until(lab.NowFunc()()); d > time.Second || d < -time.Second {
			t.Fatalf("release build: lab.NowFunc() is %v from the real clock", d)
		}
	case "refused":
		if s != nil || err == nil {
			t.Fatalf("lab build: lab.Current() = %v, %v; want a refusal of the missing lab file", s, err)
		}
	}
}

// releaseTags are the tags a release build is compiled with (tools/build.ps1: windows/amd64, CGO off, no
// custom tags).
func releaseTag(tag string) bool {
	switch tag {
	case "windows", "amd64", "gc":
		return true
	}
	return strings.HasPrefix(tag, "go1.")
}

// TestLAB021_LabFileNameOnlyInLabBuildFiles walks every non-test Go file of the module: a file that spells
// the variable's name must not be compiled into a release build.
func TestLAB021_LabFileNameOnlyInLabBuildFiles(t *testing.T) {
	root := v2Root(t)
	found := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "third_party" || n == "testdata" || strings.HasPrefix(n, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Contains(b, []byte(envName)) {
			return nil
		}
		found++
		if inRelease(t, path, b) {
			t.Errorf("%s spells %s and is compiled into a release build", path, envName)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no file spells the variable's name: the lab loader is missing, the check proves nothing")
	}
	// The checker itself must see a testseams-only file as excluded, and an untagged one as included.
	if inRelease(t, "x.go", []byte("//go:build testseams\n\npackage x\n")) {
		t.Error("checker: a //go:build testseams file counted as release")
	}
	if !inRelease(t, "x.go", []byte("//go:build !testseams\n\npackage x\n")) {
		t.Error("checker: a //go:build !testseams file counted as excluded")
	}
	if !inRelease(t, "x.go", []byte("package x\n")) {
		t.Error("checker: an untagged file counted as excluded")
	}
}

// inRelease reports whether a file with contents b is part of a release windows/amd64 build: its
// //go:build line (if any) is true for the release tags, and its name has no other OS or arch suffix.
func inRelease(t *testing.T, path string, b []byte) bool {
	t.Helper()
	base := strings.TrimSuffix(filepath.Base(path), ".go")
	for _, suffix := range []string{"_linux", "_darwin", "_freebsd", "_netbsd", "_openbsd", "_solaris", "_plan9", "_js", "_wasm", "_arm64", "_arm", "_386"} {
		if strings.HasSuffix(base, suffix) {
			return false
		}
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			break
		}
		if constraint.IsGoBuild(line) {
			expr, err := constraint.Parse(line)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			return expr.Eval(releaseTag)
		}
	}
	return true
}

// TestLAB022_ReleaseBinaryHasNoLabFile builds cmd/aam twice and looks for the variable's name in the bytes.
func TestLAB022_ReleaseBinaryHasNoLabFile(t *testing.T) {
	if os.Getenv("AAM_LAB020_CHILD") != "" {
		t.Skip("child run")
	}
	if testing.Short() {
		t.Skip("builds aam.exe twice")
	}
	if runtime.GOOS != "windows" {
		t.Skip("the release build is windows/amd64")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	dir := t.TempDir()
	build := func(name string, tags ...string) []byte {
		out := filepath.Join(dir, name)
		args := append([]string{"build", "-trimpath", "-o", out}, tags...)
		args = append(args, "./cmd/aam")
		cmd := exec.Command("go", args...)
		cmd.Dir = v2Root(t)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, b)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	release := build("aam_release.exe")
	if bytes.Contains(release, []byte(envName)) {
		t.Fatalf("the release aam.exe contains %q: some release code can read the lab file", envName)
	}
	labBuild := build("aam_lab.exe", "-tags", "testseams")
	if !bytes.Contains(labBuild, []byte(envName)) {
		t.Fatalf("control failed: the lab aam.exe does not contain %q, so the release check proves nothing", envName)
	}
}
