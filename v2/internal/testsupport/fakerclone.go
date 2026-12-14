package testsupport

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// StatsSpec configures periodic stats lines emitted by fakerclone.
type StatsSpec struct {
	EveryMS   int   `json:"every_ms"`
	Count     int   `json:"count"`
	BytesStep int64 `json:"bytes_step"`
}

// FileSpec describes a file written by fakerclone during execution.
type FileSpec struct {
	Path string `json:"path"`
	Body string `json:"body"`
}

// Rule defines one matching rule in a fakerclone script.
type Rule struct {
	Cmd         string           `json:"cmd"`
	ArgsContain []string         `json:"args_contain"`
	Times       int              `json:"times"`
	Exit        int              `json:"exit"`
	Stdout      string           `json:"stdout"`
	Stderr      string           `json:"stderr"`
	Log         []map[string]any `json:"log"`
	Stats       *StatsSpec       `json:"stats"`
	SleepMS     int              `json:"sleep_ms"`
	Hang        bool             `json:"hang"`
	WriteFiles  []FileSpec       `json:"write_files"`
	DeleteFiles []string         `json:"delete_files"`
	// IfExists and IfMissing make the rule match only while the file exists (or is missing): the state of a fake
	// destination, for example its marker file.
	IfExists  string `json:"if_exists"`
	IfMissing string `json:"if_missing"`
	// CopyArg1To copies the file named by the first argument after the command to this path (a fake copyto).
	CopyArg1To string `json:"copy_arg1_to"`
	// StdoutFile is written to stdout after Stdout.
	StdoutFile string `json:"stdout_file"`
}

// Script is an ordered list of fakerclone rules.
type Script struct {
	Rules []Rule `json:"rules"`
}

// Call records one invocation observed by fakerclone.
type Call struct {
	Argv     []string `json:"argv"`
	EnvNames []string `json:"env_names"`
}

var (
	buildOnce sync.Once
	builtExe  string
	buildErr  error
)

// EnvFakerclone names a prebuilt fakerclone executable. When it points at an
// existing file, BuildFakerclone returns that path and never invokes the go tool.
const EnvFakerclone = "AAM_TEST_FAKERCLONE"

// BuildFakerclone compiles internal/testsupport/fakerclone once per test binary,
// or returns the prebuilt executable named by AAM_TEST_FAKERCLONE.
func BuildFakerclone(t testing.TB) string {
	t.Helper()
	if p := os.Getenv(EnvFakerclone); p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	buildOnce.Do(func() {
		if _, err := exec.LookPath("go"); err != nil {
			buildErr = fmt.Errorf("go toolchain not found: set %s to a prebuilt fakerclone.exe (%w)", EnvFakerclone, err)
			return
		}
		dir, err := os.MkdirTemp("", "aam-fakerclone-*")
		if err != nil {
			buildErr = err
			return
		}
		name := "fakerclone"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		builtExe = filepath.Join(dir, name)
		modRoot := findModRoot()
		cmd := exec.Command("go", "build", "-o", builtExe, "./internal/testsupport/fakerclone")
		cmd.Dir = modRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("go build fakerclone failed (set %s to a prebuilt fakerclone.exe to skip the build): %w\n%s", EnvFakerclone, err, out)
		}
	})
	if buildErr != nil {
		t.Fatalf("BuildFakerclone: %v", buildErr)
	}
	return builtExe
}

// Write writes the script to dir and returns its file path.
func (s Script) Write(t testing.TB, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "fakerclone-script.json")
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatalf("Script.Write marshal: %v", err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatalf("Script.Write: %v", err)
	}
	return p
}

// Calls reads all recorded invocations from the fakerclone calls file.
func Calls(t testing.TB, path string) []Call {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("Calls(%q): %v", path, err)
	}
	var out []Call
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var c Call
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("Calls unmarshal %q: %v", line, err)
		}
		out = append(out, c)
	}
	return out
}

func findModRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}
