package restore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/testsupport"
	"aam/internal/testsupport/fakewin"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// Keeps the imports used by the stub block (Env, WinOps) when the stub is removed.
var (
	_              = paths.New
	_              = secrets.Open
	_              = winsys.ErrnoOf
	_ winsys.Ports = (*fakewin.FW)(nil)
	_ winsys.WNet  = (*fakewin.FW)(nil)
)

const (
	restoreStamp     = "20261128-180000" // tempenv clock 2026-11-28 18:00 IST, spec 23 s6.7 (YYYYMMDD-HHmmss)
	restoreMinFree   = int64(1) << 30    // MinFreeRuntimeBytes = 1 GiB (03 s9)
	restoreSizeBytes = int64(1000)       // size --json bytes served by the fake
	restoreNASPath   = `\\nas-test.invalid\b\Data`
	restoreNASHost   = "nas-test.invalid"
	restoreNASPort   = "nas-test.invalid:445"
	restoreCloudRoot = "aam_gcs:b/aam-v2-test"
	restoreSentinel  = "SENTINELRST019"
	restoreGCSKey    = `{"type":"service_account","client_email":"aam@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nSENTINELRST019\n-----END PRIVATE KEY-----\n"}`
	ansCloudFYHappy  = "1\n1\n0\n\nYES\n" // cloud, FY, FY26-27 (newest), Everything, default dest, YES
	noticeCloud      = "Cloud restores the newest copy of each file."
)

const (
	jsonEmpty         = `[]`
	jsonCloudFY       = `[{"Name":"FY26-27","Path":"FY26-27","IsDir":true},{"Name":"Misc","Path":"Misc","IsDir":true},{"Name":"FY25-26","Path":"FY25-26","IsDir":true}]`
	jsonVersionsFY    = `[{"Name":"2026-11-20_0100_FY26-27","Path":"2026-11-20_0100_FY26-27","IsDir":true},{"Name":"2026-11-20_0100_FY25-26","Path":"2026-11-20_0100_FY25-26","IsDir":true},{"Name":"junk","Path":"junk","IsDir":true}]`
	jsonVersionsWhole = `[{"Name":"2026-11-20_0100","Path":"2026-11-20_0100","IsDir":true},{"Name":"2026-11-27_0100","Path":"2026-11-27_0100","IsDir":true},{"Name":"junk","Path":"junk","IsDir":true}]`
)

// restoreConfig returns a config with cloud bucket b, prefix aam-v2-test, the given source mode and optional [nas].
func restoreConfig(mode string, withNAS bool) *config.Config {
	cfg := config.Default()
	cfg.Source.Mode = mode
	cfg.Cloud.Bucket = "b"
	cfg.Cloud.Prefix = "aam-v2-test"
	cfg.NAS = nil
	if withNAS {
		cfg.NAS = &config.NAS{Path: restoreNASPath}
	}
	return &cfg
}

func lsjsonRule(contains, body string) testsupport.Rule {
	return testsupport.Rule{Cmd: "lsjson", ArgsContain: []string{contains}, Stdout: body}
}

// cloudFYRules lists the FY folders at the cloud root (FY step) and any cloud sub-folder.
func cloudFYRules() []testsupport.Rule {
	return []testsupport.Rule{lsjsonRule("aam_gcs:", jsonCloudFY)}
}

// nasFYRules lists the NAS FY folders at nas.path and the versions folder under it (order matters: versions first).
func nasFYRules() []testsupport.Rule {
	return []testsupport.Rule{
		lsjsonRule("_versions", jsonVersionsFY),
		lsjsonRule(restoreNASHost, jsonCloudFY),
	}
}

// defaultRules are appended after the test rules, so a test rule with the same Cmd wins.
func defaultRules() []testsupport.Rule {
	return []testsupport.Rule{
		{Cmd: "version", Stdout: "rclone v1.76.0\n"},
		{Cmd: "size", Stdout: fmt.Sprintf(`{"count":3,"bytes":%d}`, restoreSizeBytes)},
		{Cmd: "copy"},
		{Cmd: "lsjson", Stdout: jsonEmpty},
	}
}

// fakeWin satisfies WinOps: the NAS surfaces come from fakewin, the elevation, ACL and disk surfaces are local.
type fakeWin struct {
	*fakewin.FW
	elevated    bool
	runElevErr  error
	runElevArgs [][]string
	free        int64
	// aclArgvs records every icacls argv passed to ApplyACL, in call order (RST-021).
	aclArgvs [][]string
	// onACL, when set, runs at each ApplyACL call before it returns (RST-021 ordering).
	onACL func()
	// consoleFn is the handler registered by NotifyConsoleClose; the test fires it to act as Ctrl+C (RST-022).
	mu        sync.Mutex
	consoleFn func()
}

func (w *fakeWin) IsElevated() bool { return w.elevated }

func (w *fakeWin) RunElevated(_ string, args []string) error {
	w.runElevArgs = append(w.runElevArgs, args)
	return w.runElevErr
}

func (w *fakeWin) DiskFreeBytes(string) (int64, error)        { return w.free, nil }
func (w *fakeWin) ApplyACL(_ context.Context, argvs [][]string) error {
	w.aclArgvs = append(w.aclArgvs, argvs...)
	if w.onACL != nil {
		w.onACL()
	}
	return nil
}
func (w *fakeWin) AccountSID(string) (string, error)          { return "S-1-5-32-544", nil }
func (w *fakeWin) CurrentUser() string                        { return `TEST\tester` }
func (w *fakeWin) NotifyConsoleClose(fn func()) (stop func()) {
	w.mu.Lock()
	w.consoleFn = fn
	w.mu.Unlock()
	return func() {
		w.mu.Lock()
		w.consoleFn = nil
		w.mu.Unlock()
	}
}

// fireConsoleClose calls the handler Run registered, as Ctrl+C or console close would. It reports false if none is set.
func (w *fakeWin) fireConsoleClose() bool {
	w.mu.Lock()
	fn := w.consoleFn
	w.mu.Unlock()
	if fn == nil {
		return false
	}
	fn()
	return true
}

var _ WinOps = (*fakeWin)(nil)

type fixture struct {
	t           *testing.T
	env         Env
	win         *fakeWin
	in          *strings.Reader
	out         *bytes.Buffer
	base        string
	callsPath   string
	sourceDir   string
	restoreRoot string
}

// newFixture builds Env around the fakerclone (scripted by rules, then defaults) and fakewin.
// The restore root is a temp folder, never C:\Restored.
func newFixture(t *testing.T, cfg *config.Config, rules ...testsupport.Rule) *fixture {
	t.Helper()
	base := t.TempDir()
	tenv := tempenv.New(t, tempenv.Options{NoDB: true})
	if err := tenv.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	if _, err := tenv.Secrets.Set(secrets.NameGCSKeyJSON, []byte(restoreGCSKey)); err != nil {
		t.Fatalf("secrets.Set gcs_key_json: %v", err)
	}
	cfg.Source.Path = tenv.SourceDir
	exe := testsupport.BuildFakerclone(t)
	callsPath := filepath.Join(base, "calls.jsonl")
	all := append(append([]testsupport.Rule{}, rules...), defaultRules()...)
	scriptPath := testsupport.Script{Rules: all}.Write(t, base)
	t.Setenv("AAM_FAKERCLONE_SCRIPT", scriptPath)
	t.Setenv("AAM_FAKERCLONE_CALLS", callsPath)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	win := &fakeWin{FW: fakewin.New(t, tenv.Clock), elevated: true, free: 1 << 40}
	f := &fixture{
		t:           t,
		win:         win,
		in:          strings.NewReader(""),
		out:         &bytes.Buffer{},
		base:        base,
		callsPath:   callsPath,
		sourceDir:   tenv.SourceDir,
		restoreRoot: filepath.Join(base, "Restored"),
	}
	f.env = Env{
		In:          f.in,
		Out:         f.out,
		Paths:       tenv.Paths,
		Config:      cfg,
		Secrets:     tenv.Secrets,
		Tool:        rclone.NewTool(exe, tenv.Clock.Now, time.Second, logger),
		Now:         tenv.Clock.Now,
		Log:         logger,
		Win:         win,
		RestoreRoot: f.restoreRoot,
	}
	return f
}

// answer sets the scripted console input (one line per prompt answer).
func (f *fixture) answer(s string) {
	f.in = strings.NewReader(s)
	f.env.In = f.in
}

func (f *fixture) run() int {
	return Run(context.Background(), f.env)
}

// calls returns the recorded fakerclone invocations whose first argument is cmd.
func (f *fixture) calls(cmd string) []testsupport.Call {
	f.t.Helper()
	var out []testsupport.Call
	for _, c := range testsupport.Calls(f.t, f.callsPath) {
		if len(c.Argv) > 0 && c.Argv[0] == cmd {
			out = append(out, c)
		}
	}
	return out
}

func (f *fixture) allCalls() []testsupport.Call {
	f.t.Helper()
	return testsupport.Calls(f.t, f.callsPath)
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// RST-001: cloud FY happy path. Answers 1 (cloud), 1 (FY26-27), 0 (everything), Enter, YES.
func TestRST001_CloudFYHappyPath(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", true), cloudFYRules()...)
	f.answer(ansCloudFYHappy)
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	argv := copies[0].Argv
	if !containsStr(argv, "--ignore-existing") {
		t.Errorf("copy argv lacks --ignore-existing: %v", argv)
	}
	if len(argv) < 3 || argv[1] != restoreCloudRoot+"/FY26-27" {
		t.Errorf("copy source = %v, want %s/FY26-27 (newest FY; Misc is not an FY folder)", argv, restoreCloudRoot)
	}
	if want := filepath.Join(f.restoreRoot, restoreStamp); len(argv) < 3 || argv[2] != want {
		t.Errorf("copy dest = %v, want %s", argv, want)
	}
}

// RST-002: no [nas] section, so no target prompt is shown.
func TestRST002_NASOffNoTargetPrompt(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", false), cloudFYRules()...)
	f.answer("1\n0\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	if strings.Contains(f.out.String(), "Office NAS") {
		t.Errorf("target prompt shown although no [nas] section is configured")
	}
	if n := len(f.calls("copy")); n != 1 {
		t.Errorf("copy calls = %d, want 1", n)
	}
}

// RST-003: no FY folders at the cloud root -> exit 1 before any copy.
func TestRST003_NoFYFolders(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", false), lsjsonRule("aam_gcs:", jsonEmpty))
	if code := f.run(); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
	}
	if !strings.Contains(f.out.String(), "No financial-year folders were found in the backup.") {
		t.Errorf("missing no-FY message; out:\n%s", f.out.String())
	}
	if n := len(f.calls("copy")); n != 0 {
		t.Errorf("copy calls = %d, want 0", n)
	}
}

// RST-004: whole_drive has no FY prompt; the base is the cloud root.
func TestRST004_WholeDriveNoFYPrompt(t *testing.T) {
	f := newFixture(t, restoreConfig("whole_drive", false), cloudFYRules()...)
	f.answer("0\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 2 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	if got := copies[0].Argv[1]; got != restoreCloudRoot {
		t.Errorf("copy source = %q, want cloud root %q", got, restoreCloudRoot)
	}
	for _, c := range f.allCalls() {
		// Only the remote path argument: the temp dir and --log-file values can contain "FY" (the test name).
		for _, a := range c.Argv[1:min(2, len(c.Argv))] {
			if strings.Contains(a, "FY") {
				t.Errorf("FY folder used in argv %v; whole_drive must not list or use FY folders", c.Argv)
			}
		}
	}
}

// RST-005: NAS fy versions list. Only the FY26-27 version folder is offered (junk and FY25-26 are not).
func TestRST005_NASVersionsFYList(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", true), nasFYRules()...)
	// 2 = NAS, 1 = FY26-27, 3 = invalid (only two point-in-time choices), 2 = the FY26-27 version, folder 0, default dest, YES.
	f.answer("2\n1\n3\n2\n0\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 2 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	src := copies[0].Argv[1]
	if !strings.Contains(src, `\_versions\`) || !strings.HasSuffix(src, `\2026-11-20_0100_FY26-27`) {
		t.Errorf("copy source = %q, want the 2026-11-20_0100_FY26-27 folder under _versions", src)
	}
}

// RST-006: NAS whole_drive versions list. Stamps are listed newest first; junk is not a stamp.
func TestRST006_NASVersionsWholeDriveStamps(t *testing.T) {
	f := newFixture(t, restoreConfig("whole_drive", true), lsjsonRule("_versions", jsonVersionsWhole))
	// 2 = NAS, 2 = newest stamp (2026-11-27_0100), folder 0, default dest, YES.
	f.answer("2\n2\n0\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 2 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	src := copies[0].Argv[1]
	if !strings.HasSuffix(src, `\_versions\2026-11-27_0100`) {
		t.Errorf("copy source = %q, want the newest stamp 2026-11-27_0100 (newest first)", src)
	}
}

// RST-007: NAS port 445 closed -> exit 1 with the NAS-off message, no copy.
func TestRST007_NASUnreachable(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", true), nasFYRules()...)
	f.win.ScriptDial(restoreNASPort, false)
	f.answer("2\n1\n")
	if code := f.run(); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
	}
	if !strings.Contains(f.out.String(), "The NAS is off or not reachable.") {
		t.Errorf("missing NAS-off message; out:\n%s", f.out.String())
	}
	if n := len(f.calls("copy")); n != 0 {
		t.Errorf("copy calls = %d, want 0", n)
	}
}

// RST-008: typed path validation. Four invalid paths are re-asked; Clients\A is accepted.
func TestRST008_TypedPathValidation(t *testing.T) {
	f := newFixture(t, restoreConfig("whole_drive", false), cloudFYRules()...)
	f.answer("p\n" + `..\x` + "\n" + `C:\x` + "\n" + `\x` + "\n" + `a:b` + "\n" + `Clients\A` + "\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 2 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	if got := copies[0].Argv[1]; got != restoreCloudRoot+"/Clients/A" {
		t.Errorf("copy source = %q, want %s/Clients/A", got, restoreCloudRoot)
	}
	for _, c := range f.calls("lsjson") {
		// Only the remote path argument: --log-file values live under C:\Users\...
		for _, a := range c.Argv[1:min(2, len(c.Argv))] {
			for _, bad := range []string{"/x", `\x`, "..", "C:", "a:b"} {
				if strings.Contains(a, bad) {
					t.Errorf("rejected path reached rclone: argv %v", c.Argv)
				}
			}
		}
	}
}

// RST-009: typed path not found (restore_list exit 3) is re-asked; the next valid path is accepted.
func TestRST009_TypedPathNotFoundReasks(t *testing.T) {
	rules := append([]testsupport.Rule{{Cmd: "lsjson", ArgsContain: []string{"Nope"}, Exit: 3}}, cloudFYRules()...)
	f := newFixture(t, restoreConfig("whole_drive", false), rules...)
	f.answer("p\nNope\n" + `Clients\A` + "\n\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 2 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	if got := copies[0].Argv[1]; got != restoreCloudRoot+"/Clients/A" {
		t.Errorf("copy source = %q, want %s/Clients/A", got, restoreCloudRoot)
	}
	for _, c := range f.calls("copy") {
		if strings.Contains(strings.Join(c.Argv, " "), "Nope") {
			t.Errorf("copy used the not-found path: %v", c.Argv)
		}
	}
}

// RST-010: destination refusals (non-empty folder, inside source.path, UNC) are re-asked; a fresh folder is accepted.
func TestRST010_DestinationRefusalsReasked(t *testing.T) {
	f := newFixture(t, restoreConfig("whole_drive", false), cloudFYRules()...)
	nonEmpty := filepath.Join(f.base, "full")
	if err := os.MkdirAll(nonEmpty, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nonEmpty, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(f.sourceDir, "restore-here")
	unc := `\\server\share\restore`
	fresh := filepath.Join(f.base, "fresh")
	f.answer("0\n" + nonEmpty + "\n" + inside + "\n" + unc + "\n" + fresh + "\nYES\n")
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	if !strings.Contains(f.out.String(), "Never restore into the live data.") {
		t.Errorf("missing inside-source refusal; out:\n%s", f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 3 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	if got := copies[0].Argv[2]; got != fresh {
		t.Errorf("copy dest = %q, want %q", got, fresh)
	}
	if _, err := os.Stat(inside); !os.IsNotExist(err) {
		t.Errorf("refused destination inside source was created (stat err = %v)", err)
	}
	if b, err := os.ReadFile(filepath.Join(nonEmpty, "keep.txt")); err != nil || string(b) != "keep" {
		t.Errorf("non-empty destination was modified: %q, %v", b, err)
	}
}

// RST-011: free space boundary. One byte short of B + MinFreeRuntimeBytes refuses; exactly equal continues.
func TestRST011_FreeSpaceBoundary(t *testing.T) {
	need := restoreSizeBytes + restoreMinFree
	cases := []struct {
		name     string
		free     int64
		wantExit int
	}{
		{"one_byte_short", need - 1, 1},
		{"exact", need, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, restoreConfig("whole_drive", false), cloudFYRules()...)
			f.win.free = tc.free
			f.answer("0\n\nYES\n")
			if code := f.run(); code != tc.wantExit {
				t.Fatalf("exit = %d, want %d; out:\n%s", code, tc.wantExit, f.out.String())
			}
			wantCopies := 0
			if tc.wantExit == 0 {
				wantCopies = 1
			} else if !strings.Contains(f.out.String(), "Not enough free space") {
				t.Errorf("missing free-space message; out:\n%s", f.out.String())
			}
			if n := len(f.calls("copy")); n != wantCopies {
				t.Errorf("copy calls = %d, want %d", n, wantCopies)
			}
		})
	}
}

// RST-012: confirmation must be exactly YES.
func TestRST012_ConfirmMustBeExactYES(t *testing.T) {
	f := newFixture(t, restoreConfig("whole_drive", false), cloudFYRules()...)
	f.answer("0\n\nyes\n")
	if code := f.run(); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
	}
	if n := len(f.calls("copy")); n != 0 {
		t.Errorf("copy calls = %d, want 0", n)
	}
}

// RST-013: rclone copy errors -> exit 1, at most 10 final-attempt error messages printed.
func TestRST013_CopyErrorsPrintedMax10(t *testing.T) {
	var logs []map[string]any
	for i := 1; i <= 12; i++ {
		logs = append(logs, map[string]any{
			"time":   "2026-11-28T18:00:01+05:30",
			"level":  "error",
			"msg":    fmt.Sprintf("restore failure %02d", i),
			"object": fmt.Sprintf("dir/file%02d.txt", i),
		})
	}
	f := newFixture(t, restoreConfig("whole_drive", false), testsupport.Rule{Cmd: "copy", Exit: 1, Log: logs})
	f.answer("0\n\nYES\n")
	if code := f.run(); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
	}
	out := f.out.String()
	if !strings.Contains(out, "Some files were not restored") {
		t.Errorf("missing final not-restored message; out:\n%s", out)
	}
	if n := strings.Count(out, "restore failure "); n < 1 || n > 10 {
		t.Errorf("printed %d error messages, want between 1 and 10", n)
	}
}

// RST-014: q at each prompt -> exit 1, no copy.
func TestRST014_QuitAtEachPrompt(t *testing.T) {
	cases := []struct {
		name    string
		answers string
	}{
		{"target", "q\n"},
		{"fy", "1\nq\n"},
		{"point_in_time_nas", "2\n1\nq\n"},
		{"folder", "1\n1\nq\n"},
		{"destination", "1\n1\n0\nq\n"},
		{"confirm", "1\n1\n0\n\nq\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, restoreConfig("fy", true), append(cloudFYRules(), nasFYRules()...)...)
			f.answer(tc.answers)
			if code := f.run(); code != 1 {
				t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
			}
			if !strings.Contains(f.out.String(), "Nothing was restored.") {
				t.Errorf("missing quit message; out:\n%s", f.out.String())
			}
			if n := len(f.calls("copy")); n != 0 {
				t.Errorf("copy calls = %d, want 0", n)
			}
		})
	}
}

// RST-015: five invalid answers -> exit 1. Four invalid answers followed by a valid one still proceed.
func TestRST015_FiveInvalidAnswers(t *testing.T) {
	t.Run("five_invalid", func(t *testing.T) {
		f := newFixture(t, restoreConfig("fy", true), cloudFYRules()...)
		f.answer("x\nx\nx\nx\nx\n")
		if code := f.run(); code != 1 {
			t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
		}
		if n := len(f.calls("copy")); n != 0 {
			t.Errorf("copy calls = %d, want 0", n)
		}
	})
	t.Run("four_invalid_then_valid", func(t *testing.T) {
		f := newFixture(t, restoreConfig("fy", true), cloudFYRules()...)
		f.answer("x\nx\nx\nx\n" + ansCloudFYHappy)
		if code := f.run(); code != 0 {
			t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
		}
	})
}

// RST-016: rclone version mismatch -> exit 1 before any prompt.
func TestRST016_VersionMismatchBeforePrompts(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", false), testsupport.Rule{Cmd: "version", Stdout: "rclone v1.75.0\n"})
	f.answer(ansCloudFYHappy)
	before := f.in.Len()
	if code := f.run(); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, f.out.String())
	}
	if !strings.Contains(f.out.String(), "Backup tool version mismatch (AAM-TOOL-01)") {
		t.Errorf("missing version mismatch message; out:\n%s", f.out.String())
	}
	if f.in.Len() != before {
		t.Errorf("input was consumed (%d bytes) although the version check failed before prompts", before-f.in.Len())
	}
	if n := len(f.calls("lsjson")) + len(f.calls("copy")); n != 0 {
		t.Errorf("lsjson/copy calls = %d, want 0", n)
	}
}

// RST-017: not elevated -> RunElevated("restore"); exit 0 when started, exit 3 when declined or failed.
func TestRST017_NotElevatedSelfElevates(t *testing.T) {
	cases := []struct {
		name     string
		runErr   error
		wantExit int
	}{
		{"started", nil, 0},
		{"declined", errors.New("uac declined"), 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, restoreConfig("fy", false), cloudFYRules()...)
			f.win.elevated = false
			f.win.runElevErr = tc.runErr
			f.answer("\n")
			if code := f.run(); code != tc.wantExit {
				t.Fatalf("exit = %d, want %d; out:\n%s", code, tc.wantExit, f.out.String())
			}
			if len(f.win.runElevArgs) != 1 || len(f.win.runElevArgs[0]) != 1 || f.win.runElevArgs[0][0] != "restore" {
				t.Errorf("RunElevated args = %v, want [[restore]]", f.win.runElevArgs)
			}
			if !strings.Contains(f.out.String(), "Restore needs administrator rights.") {
				t.Errorf("missing elevation message; out:\n%s", f.out.String())
			}
			if n := len(f.allCalls()); n != 0 {
				t.Errorf("rclone calls = %d, want 0 before the elevated copy runs", n)
			}
		})
	}
}

// RST-018: cloud point in time prints the newest-copy notice and the runbook pointer.
func TestRST018_CloudNoticePrinted(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", true), cloudFYRules()...)
	f.answer(ansCloudFYHappy)
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	out := f.out.String()
	if !strings.Contains(out, noticeCloud) || !strings.Contains(out, "gcs-noncurrent-restore.md") {
		t.Errorf("missing cloud notice; out:\n%s", out)
	}
}

// RST-019: cloud env names reach rclone; no secret value in argv or commands.jsonl.
func TestRST019_EnvAndArgvNoSecret(t *testing.T) {
	f := newFixture(t, restoreConfig("fy", true), cloudFYRules()...)
	f.answer(ansCloudFYHappy)
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	copies := f.calls("copy")
	if len(copies) != 1 {
		t.Fatalf("copy calls = %d, want 1", len(copies))
	}
	for _, want := range []string{
		"RCLONE_CONFIG_AAM_GCS_TYPE",
		"RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS",
		"RCLONE_CONFIG_AAM_GCS_BUCKET_POLICY_ONLY",
	} {
		if !containsStr(copies[0].EnvNames, want) {
			t.Errorf("copy env names lack %s", want)
		}
	}
	raw, err := os.ReadFile(f.callsPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(restoreSentinel)) {
		t.Errorf("secret value found in recorded rclone argv")
	}
	found := 0
	walkErr := filepath.Walk(f.base, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || info.Name() != "commands.jsonl" {
			return err
		}
		found++
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if bytes.Contains(b, []byte(restoreSentinel)) {
			t.Errorf("secret value found in %s", p)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	if found == 0 {
		t.Errorf("no commands.jsonl written under the restore folders")
	}
}

// INT-RST-001: real rclone copy of a folder into a folder that already holds a file; the existing file is never overwritten.
// Restore.Run cannot target a local folder (NAS is UNC, cloud is GCS), so this drives rclone.BuildRestore with the real tool.
func TestINTRST001_RealRcloneCopyNeverOverwrites(t *testing.T) {
	exe := os.Getenv("AAM_INT_RCLONE")
	if exe == "" {
		t.Skip("INT-RST-001 needs AAM_INT_RCLONE (path to rclone.exe v1.76.0)")
	}
	base := t.TempDir()
	src := filepath.Join(base, "src")
	dest := filepath.Join(base, "dest")
	runDir := filepath.Join(base, "run")
	for _, d := range []string{src, dest, runDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("from-src"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "b.txt"), []byte("new-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "a.txt"), []byte("existing-dest"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := rclone.BuildRestore(rclone.KindSMB, src, "", dest, runDir, rclone.TreeOpts{})
	if err != nil {
		t.Fatal(err)
	}
	tool := rclone.NewTool(exe, time.Now, 5*time.Second, nil)
	res, err := tool.Run(context.Background(), rclone.Request{Step: "restore", Args: args, RunDir: runDir, Limit: 5 * time.Minute})
	if err != nil {
		t.Fatalf("tool.Run: %v", err)
	}
	if res.Exit != 0 {
		t.Fatalf("rclone exit = %d, want 0", res.Exit)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "a.txt")); string(b) != "existing-dest" {
		t.Errorf("existing dest file was overwritten: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "b.txt")); string(b) != "new-file" {
		t.Errorf("new file not restored: %q", b)
	}
}

// bareElevateEnv is an Env with no Config, no Tool and no input: what a standard user gets when config.toml cannot
// be read. Only the elevation surface of fakeWin is used on these paths, so the embedded fakewin stays nil.
func bareElevateEnv(win *fakeWin) (Env, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return Env{In: strings.NewReader("\n"), Out: out, Win: win}, out
}

// RST-020: not elevated with no Config and no Tool -> Run elevates first (RunElevated "restore", exit 0 when started),
// without the "not set up correctly" refusal. The elevated copy loads config.toml itself.
func TestD215_NotElevatedNoConfigElevatesFirst(t *testing.T) {
	win := &fakeWin{elevated: false}
	e, out := bareElevateEnv(win)
	if code := Run(context.Background(), e); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, out.String())
	}
	if len(win.runElevArgs) != 1 || len(win.runElevArgs[0]) != 1 || win.runElevArgs[0][0] != "restore" {
		t.Errorf("RunElevated args = %v, want exactly one call with [restore]", win.runElevArgs)
	}
	if !strings.Contains(out.String(), elevateMessage) {
		t.Errorf("missing elevation message; out:\n%s", out.String())
	}
	if strings.Contains(out.String(), "not set up correctly") {
		t.Errorf("refused as not set up correctly before elevating; out:\n%s", out.String())
	}
}

// RST-021: not elevated with no Config and no Tool, RunElevated fails -> exit 3 with the declined/failed message.
func TestD215_NotElevatedNoConfigElevationFails(t *testing.T) {
	win := &fakeWin{elevated: false, runElevErr: errors.New("uac declined")}
	e, out := bareElevateEnv(win)
	if code := Run(context.Background(), e); code != exitNotElevated {
		t.Fatalf("exit = %d, want %d; out:\n%s", code, exitNotElevated, out.String())
	}
	if len(win.runElevArgs) != 1 {
		t.Errorf("RunElevated calls = %d, want 1", len(win.runElevArgs))
	}
	if !strings.Contains(out.String(), elevateFailMessage) {
		t.Errorf("missing declined/failed message; out:\n%s", out.String())
	}
}

// RST-022: elevated with no Config -> exit 1 "not set up correctly"; nothing is elevated and no prompt is shown.
func TestD215_ElevatedNoConfigNotSetUp(t *testing.T) {
	win := &fakeWin{elevated: true}
	e, out := bareElevateEnv(win)
	if code := Run(context.Background(), e); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "Restore is not set up correctly.") {
		t.Errorf("missing not-set-up message; out:\n%s", out.String())
	}
	if len(win.runElevArgs) != 0 {
		t.Errorf("RunElevated calls = %d, want 0 when already elevated", len(win.runElevArgs))
	}
}

// RST-023: no WinOps -> exit 1 "not set up correctly" before anything else, whatever the other fields are.
func TestD215_NoWinOpsNotSetUp(t *testing.T) {
	out := &bytes.Buffer{}
	if code := Run(context.Background(), Env{Out: out}); code != 1 {
		t.Fatalf("exit = %d, want 1; out:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "Restore is not set up correctly.") {
		t.Errorf("missing not-set-up message; out:\n%s", out.String())
	}
}

// m3: 'q' or EOF at the elevation prompt aborts without launching UAC.
func TestM3_QuitAtElevationPrompt(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"q", "q\n"},
		{"eof", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			win := &fakeWin{elevated: false}
			out := &bytes.Buffer{}
			e := Env{In: strings.NewReader(tc.in), Out: out, Win: win}
			if code := Run(context.Background(), e); code != exitFail {
				t.Fatalf("exit = %d, want %d; out:\n%s", code, exitFail, out.String())
			}
			if len(win.runElevArgs) != 0 {
				t.Errorf("RunElevated called %d times, want 0", len(win.runElevArgs))
			}
		})
	}
}
