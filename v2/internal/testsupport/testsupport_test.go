package testsupport_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/testsupport"
	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/tempenv"
)

func TestTSU_FakeClockAndTempenvAndFakerclone(t *testing.T) {
	// TSU-020..025: fakeclock
	start := time.Date(2026, time.November, 28, 12, 0, 0, 0, time.UTC)
	clk := fakeclock.New(start)
	done := make(chan error, 1)
	go func() {
		done <- clk.Sleep(context.Background(), 10*time.Minute)
	}()
	for clk.Pending() == 0 {
		time.Sleep(time.Millisecond)
	}
	clk.Advance(10 * time.Minute)
	if err := <-done; err != nil {
		t.Fatalf("fakeclock Sleep: %v", err)
	}
	if !clk.Now().Equal(start.Add(10 * time.Minute)) {
		t.Fatalf("Now = %v", clk.Now())
	}

	// TSU-040..042: tempenv
	env := tempenv.New(t, tempenv.Options{})
	if env.DB == nil {
		t.Fatal("tempenv DB is nil")
	}
	f := env.WriteSource(t, "a/b.txt", "hello", start)
	if f == "" {
		t.Fatal("WriteSource returned empty path")
	}

	// TSU-001..013: fakerclone build + run + calls
	exe := testsupport.BuildFakerclone(t)
	dir := t.TempDir()
	callsPath := filepath.Join(dir, "calls.jsonl")
	scriptPath := testsupport.Script{
		Rules: []testsupport.Rule{
			{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n", Times: 1},
			{Cmd: "version", Exit: 1, Stderr: "second call\n"},
		},
	}.Write(t, dir)

	cmd1 := exec.Command(exe, "version")
	cmd1.Env = append(cmd1.Environ(), "AAM_FAKERCLONE_SCRIPT="+scriptPath, "AAM_FAKERCLONE_CALLS="+callsPath)
	out1, err := cmd1.CombinedOutput()
	if err != nil || string(out1) != "rclone v1.76.0\n" {
		t.Fatalf("fakerclone call 1: err=%v out=%q", err, out1)
	}

	cmd2 := exec.Command(exe, "version")
	cmd2.Env = append(cmd2.Environ(), "AAM_FAKERCLONE_SCRIPT="+scriptPath, "AAM_FAKERCLONE_CALLS="+callsPath)
	if err := cmd2.Run(); err == nil {
		t.Fatal("fakerclone call 2 expected exit 1, got 0")
	}

	calls := testsupport.Calls(t, callsPath)
	if len(calls) != 2 || calls[0].Argv[0] != "version" {
		t.Fatalf("Calls = %+v", calls)
	}
}

// TestM3C02a_NoFakeInProductionBuild: no non-test production package imports a testsupport
// package in a default build (fakes reach production code only behind testseams, spec 29 s11).
func TestM3C02a_NoFakeInProductionBuild(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve v2 root: %v", err)
	}
	cmd := exec.Command("go", "list", "-f", `{{.ImportPath}}|{{join .Imports ","}}`, "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 2)
		if len(parts) != 2 || strings.Contains(parts[0], "/internal/testsupport") {
			continue
		}
		for _, imp := range strings.Split(parts[1], ",") {
			if strings.HasPrefix(imp, "aam/internal/testsupport") {
				t.Errorf("production package %s imports %s in a default build", parts[0], imp)
			}
		}
	}
}

// TestM3C02a_FakesBuildUnderTestseams: the testsupport packages used by the M3 rows (fakewin,
// fakerclone, fakeclock) compile under -tags testseams.
func TestM3C02a_FakesBuildUnderTestseams(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve v2 root: %v", err)
	}
	cmd := exec.Command("go", "build", "-tags", "testseams", "./internal/testsupport/...")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build -tags testseams: %v\n%s", err, out)
	}
}
