package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// M2-C23 tests: `decide` (22 s6.4), `doctor` exit mapping (22 s6.1, CLI-037).
// File name sorts after cli_test.go so that the stub panics cannot hide the existing tests.

const decideActor = `cli:HOST\admin` // fakeWin.CurrentUser() is HOST\admin (cli_test.go)

// fakeDecide stands in for web.PrepareDecision (17) and runner.ApplyDecision (07 s6.18).
// ApplyDecision writes a real OPEN row through the store so that row-level assertions can be made.
type fakeDecide struct {
	prepErr  error
	applyErr error
	db       *store.DB
	prepared []cli.DecisionRequest
	applied  []cli.DecisionRequest
}

func (f *fakeDecide) PrepareDecision(_ context.Context, r cli.DecisionRequest) (cli.PreparedDecision, error) {
	f.prepared = append(f.prepared, r)
	if f.prepErr != nil {
		return cli.PreparedDecision{}, f.prepErr
	}
	return cli.PreparedDecision{Summary: "Use cloud as the backup target."}, nil
}

func (f *fakeDecide) ApplyDecision(ctx context.Context, r cli.DecisionRequest) (cli.ApplyResult, error) {
	f.applied = append(f.applied, r)
	if f.applyErr != nil {
		return cli.ApplyResult{}, f.applyErr
	}
	fy := r.FY
	if fy == "" {
		fy = "FY26-27"
	}
	id, err := f.db.CreateDecision(ctx, store.Decision{
		Kind: r.Kind, Target: r.Target, FY: fy, ParamsJSON: "{}",
		CreatedBy: r.Actor, State: "OPEN",
	})
	if err != nil {
		return cli.ApplyResult{}, err
	}
	return cli.ApplyResult{DecisionID: id}, nil
}

// readSpy records whether anything was read from Stdin (CLI-023: --yes must not prompt).
type readSpy struct{ read bool }

func (s *readSpy) Read(_ []byte) (int, error) {
	s.read = true
	return 0, io.EOF
}

type decideHarness struct {
	env  cli.Env
	out  *bytes.Buffer
	errb *bytes.Buffer
	fake *fakeDecide
	db   *store.DB
	tenv *tempenv.Env
}

func cfgForDecide(t *testing.T) string {
	return `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "whole_drive"
path = ` + strconv.Quote(t.TempDir()) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 22:00"
[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "a@example.test"
sender = "a@example.test"
alerts = ["ops@example.test"]
`
}

// newDecideHarness builds a temp env with a valid config and DB, elevated fakeWin, and a fakeDecide.
func newDecideHarness(t *testing.T, stdin io.Reader) *decideHarness {
	t.Helper()
	te := tempenv.New(t, tempenv.Options{ConfigTOML: cfgForDecide(t)})
	fake := &fakeDecide{db: te.DB}
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}
	return &decideHarness{
		env: cli.Env{
			Stdin:  stdin,
			Stdout: out,
			Stderr: errb,
			Paths:  te.Paths,
			Win:    fakeWin{elevated: true},
			Decide: fake,
		},
		out:  out,
		errb: errb,
		fake: fake,
		db:   te.DB,
		tenv: te,
	}
}

// runCLI calls cli.Run and turns a panic (the stubs panic) into a test failure for this test only.
func runCLI(t *testing.T, env cli.Env, args ...string) int {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("cli.Run(%v) panicked: %v", args, r)
		}
	}()
	return cli.Run(env, args)
}

func openDecisions(t *testing.T, db *store.DB) []store.Decision {
	t.Helper()
	open, err := db.ListOpenDecisions(context.Background())
	if err != nil {
		t.Fatalf("ListOpenDecisions: %v", err)
	}
	return open
}

// CLI-021: decide adopt_target, confirmation word ADOPT -> decision created, created_by = cli:DOMAIN\user, exit 0.
// (allow_deletes, the old example kind, is gone: P43.)
func TestCLI021_DecideAdoptTargetConfirmed(t *testing.T) {
	h := newDecideHarness(t, strings.NewReader("ADOPT\n"))

	code := runCLI(t, h.env, "decide", "adopt_target", "--target", "cloud")
	if code != cli.ExitOK {
		t.Fatalf("exit=%d, want %d (stdout=%q stderr=%q)", code, cli.ExitOK, h.out.String(), h.errb.String())
	}
	if len(h.fake.applied) != 1 {
		t.Fatalf("ApplyDecision calls=%d, want 1", len(h.fake.applied))
	}
	r := h.fake.applied[0]
	if r.Kind != "adopt_target" || r.Target != "cloud" || r.Actor != decideActor {
		t.Errorf("ApplyDecision request=%+v, want kind adopt_target, target cloud, actor %q", r, decideActor)
	}
	open := openDecisions(t, h.db)
	if len(open) != 1 {
		t.Fatalf("OPEN decisions=%d, want 1", len(open))
	}
	if open[0].Kind != "adopt_target" || open[0].CreatedBy != decideActor {
		t.Errorf("decision row kind=%q created_by=%q, want adopt_target / %q", open[0].Kind, open[0].CreatedBy, decideActor)
	}
	if !strings.Contains(h.out.String(), "Use cloud as the backup target.") {
		t.Errorf("stdout does not print the PrepareDecision summary: %q", h.out.String())
	}
	if !strings.Contains(h.out.String(), "Saved (decision") {
		t.Errorf("stdout missing success line 'Saved (decision <id>).': %q", h.out.String())
	}
}

// CLI-022: wrong confirmation word or empty input -> exit 1, no row, nothing applied.
func TestCLI022_DecideConfirmWrongWord(t *testing.T) {
	for _, input := range []string{"adopt\n", ""} {
		h := newDecideHarness(t, strings.NewReader(input))

		code := runCLI(t, h.env, "decide", "adopt_target", "--target", "cloud")
		if code != cli.ExitFail {
			t.Errorf("input %q: exit=%d, want %d", input, code, cli.ExitFail)
		}
		if len(h.fake.applied) != 0 {
			t.Errorf("input %q: ApplyDecision called %d times, want 0", input, len(h.fake.applied))
		}
		if n := len(openDecisions(t, h.db)); n != 0 {
			t.Errorf("input %q: OPEN decisions=%d, want 0", input, n)
		}
		if !strings.Contains(h.out.String()+h.errb.String(), "Not confirmed. AAM Backup changed nothing.") {
			t.Errorf("input %q: missing 'Not confirmed. AAM Backup changed nothing.' (stdout=%q stderr=%q)", input, h.out.String(), h.errb.String())
		}
	}
}

// CLI-023: decide --yes -> no confirmation prompt is read, row written, exit 0.
func TestCLI023_DecideYesSkipsPrompt(t *testing.T) {
	spy := &readSpy{}
	h := newDecideHarness(t, spy)

	code := runCLI(t, h.env, "decide", "adopt_target", "--target", "cloud", "--yes")
	if code != cli.ExitOK {
		t.Fatalf("exit=%d, want %d (stderr=%q)", code, cli.ExitOK, h.errb.String())
	}
	if spy.read {
		t.Errorf("--yes read from Stdin; the confirmation prompt must be skipped")
	}
	if strings.Contains(h.out.String(), "to confirm") {
		t.Errorf("--yes printed a confirmation prompt: %q", h.out.String())
	}
	if len(h.fake.applied) != 1 {
		t.Fatalf("ApplyDecision calls=%d, want 1", len(h.fake.applied))
	}
	if n := len(openDecisions(t, h.db)); n != 1 {
		t.Errorf("OPEN decisions=%d, want 1", n)
	}
}

// CLI-024 (M2 half: adopt_target; retire_folder/extend_final belong to M4): each kind prompts with its
// own word, and only that word confirms. ALLOW (allow_deletes, removed by P43) confirms nothing.
func TestCLI024_DecideWordPerKind(t *testing.T) {
	cases := []struct {
		kind, word, otherWord string
	}{
		{"adopt_target", "ADOPT", "ALLOW"},
		{"adopt_target", "ADOPT", "RETIRE"},
	}
	for _, c := range cases {
		// Right word confirms.
		h := newDecideHarness(t, strings.NewReader(c.word+"\n"))
		code := runCLI(t, h.env, "decide", c.kind, "--target", "cloud")
		if code != cli.ExitOK {
			t.Errorf("%s with %s: exit=%d, want %d (stderr=%q)", c.kind, c.word, code, cli.ExitOK, h.errb.String())
		}
		if !strings.Contains(h.out.String()+h.errb.String(), "Type "+c.word+" to confirm:") {
			t.Errorf("%s: prompt does not say 'Type %s to confirm:' (stdout=%q)", c.kind, c.word, h.out.String())
		}

		// The other kind's word does not confirm this kind.
		h2 := newDecideHarness(t, strings.NewReader(c.otherWord+"\n"))
		code = runCLI(t, h2.env, "decide", c.kind, "--target", "cloud")
		if code != cli.ExitFail {
			t.Errorf("%s with %s: exit=%d, want %d", c.kind, c.otherWord, code, cli.ExitFail)
		}
		if len(h2.fake.applied) != 0 {
			t.Errorf("%s with %s: ApplyDecision called, want no call", c.kind, c.otherWord)
		}
	}
}

// CLI-025: error mapping. ErrBadRequest -> 2; ErrStale, ErrClockWrong, ErrNotAllowed -> 1.
// Usage errors of 22 s6.4 step 1 (missing --target, unknown kind) -> 2 before any call.
func TestCLI025_DecideErrorMapping(t *testing.T) {
	cases := []struct {
		name     string
		prepErr  error
		applyErr error
		want     int
	}{
		{"prepare bad request", cli.ErrBadRequest, nil, cli.ExitUsage},
		{"prepare stale", cli.ErrStale, nil, cli.ExitFail},
		{"prepare clock wrong", cli.ErrClockWrong, nil, cli.ExitFail},
		{"prepare not allowed", cli.ErrNotAllowed, nil, cli.ExitFail},
		{"apply bad request", nil, cli.ErrBadRequest, cli.ExitUsage},
		{"apply stale (lost race)", nil, cli.ErrStale, cli.ExitFail},
		{"apply not allowed", nil, cli.ErrNotAllowed, cli.ExitFail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newDecideHarness(t, strings.NewReader(""))
			h.fake.prepErr = c.prepErr
			h.fake.applyErr = c.applyErr

			code := runCLI(t, h.env, "decide", "adopt_target", "--target", "cloud", "--yes")
			if code != c.want {
				t.Errorf("exit=%d, want %d (stderr=%q)", code, c.want, h.errb.String())
			}
			if h.out.Len()+h.errb.Len() == 0 {
				t.Errorf("no reason printed on failure")
			}
			if n := len(openDecisions(t, h.db)); n != 0 {
				t.Errorf("OPEN decisions=%d after a failed decide, want 0", n)
			}
		})
	}

	usage := [][]string{
		{"decide", "adopt_target"},                       // --target missing
		{"decide", "allow_deletes", "--target", "cloud"}, // removed kind (P43)
		{"decide", "bogus", "--target", "cloud"},         // unknown kind
		{"decide", "--target", "cloud"},                  // kind missing
	}
	for _, args := range usage {
		h := newDecideHarness(t, strings.NewReader(""))
		code := runCLI(t, h.env, append(args, "--yes")...)
		if code != cli.ExitUsage {
			t.Errorf("%v: exit=%d, want %d", args, code, cli.ExitUsage)
		}
		if len(h.fake.prepared) != 0 || len(h.fake.applied) != 0 {
			t.Errorf("%v: decision calls made on a usage error", args)
		}
	}
}

// CLI-026: without --from-run, PrepareDecision gets FromRunID 0 (newest row); with --from-run N it gets N.
func TestCLI026_DecideFromRunID(t *testing.T) {
	h := newDecideHarness(t, strings.NewReader(""))
	if code := runCLI(t, h.env, "decide", "adopt_target", "--target", "cloud", "--yes"); code != cli.ExitOK {
		t.Fatalf("no --from-run: exit=%d (stderr=%q)", code, h.errb.String())
	}
	if len(h.fake.prepared) != 1 {
		t.Fatalf("PrepareDecision calls=%d, want 1", len(h.fake.prepared))
	}
	if got := h.fake.prepared[0]; got.FromRunID != 0 || got.Actor != decideActor {
		t.Errorf("no --from-run: request=%+v, want FromRunID 0 and actor %q", got, decideActor)
	}

	h2 := newDecideHarness(t, strings.NewReader(""))
	if code := runCLI(t, h2.env, "decide", "adopt_target", "--target", "cloud", "--from-run", "42", "--yes"); code != cli.ExitOK {
		t.Fatalf("--from-run 42: exit=%d (stderr=%q)", code, h2.errb.String())
	}
	if len(h2.fake.prepared) != 1 || h2.fake.prepared[0].FromRunID != 42 {
		t.Errorf("--from-run 42: prepared=%+v, want FromRunID 42", h2.fake.prepared)
	}
}

// fakeDoctor stands in for doctor.Run (19 s3). Records the quick flag.
type fakeDoctor struct {
	checks []cli.DoctorCheck
	quick  bool
	calls  int
}

func (f *fakeDoctor) Run(_ context.Context, quick bool) []cli.DoctorCheck {
	f.calls++
	f.quick = quick
	return f.checks
}

// CLI-037: doctor exit code 1 when any check is FAIL, else 0 (WARN and SKIPPED do not fail); --json prints an array.
func TestCLI037_DoctorExitAndJSON(t *testing.T) {
	withFail := []cli.DoctorCheck{
		{Name: "check-a", Result: "PASS", Detail: "ok"},
		{Name: "check-b", Result: "FAIL", Detail: "broken"},
		{Name: "check-c", Result: "WARN", Detail: "meh"},
		{Name: "check-d", Result: "SKIPPED", Detail: "no nas"},
	}
	onlyWarn := []cli.DoctorCheck{
		{Name: "check-a", Result: "PASS", Detail: "ok"},
		{Name: "check-c", Result: "WARN", Detail: "meh"},
		{Name: "check-d", Result: "SKIPPED", Detail: "no nas"},
	}

	newEnv := func(t *testing.T, checks []cli.DoctorCheck) (cli.Env, *bytes.Buffer, *bytes.Buffer, *fakeDoctor) {
		t.Helper()
		te := tempenv.New(t, tempenv.Options{NoDB: true})
		fd := &fakeDoctor{checks: checks}
		out, errb := &bytes.Buffer{}, &bytes.Buffer{}
		return cli.Env{Stdout: out, Stderr: errb, Paths: te.Paths, Win: fakeWin{elevated: true}, Doctor: fd}, out, errb, fd
	}

	// One FAIL -> exit 1, one line per check.
	env, out, _, fd := newEnv(t, withFail)
	code := runCLI(t, env, "doctor")
	if code != cli.ExitFail {
		t.Errorf("with FAIL: exit=%d, want %d", code, cli.ExitFail)
	}
	if !strings.Contains(out.String(), "FAIL  check-b") {
		t.Errorf("with FAIL: output has no 'FAIL  check-b' line: %q", out.String())
	}
	if fd.calls != 1 {
		t.Errorf("doctor Run calls=%d, want 1", fd.calls)
	}

	// Only PASS/WARN/SKIPPED -> exit 0.
	env, _, _, _ = newEnv(t, onlyWarn)
	if code := runCLI(t, env, "doctor"); code != cli.ExitOK {
		t.Errorf("without FAIL: exit=%d, want %d", code, cli.ExitOK)
	}

	// --json on the no-FAIL set: JSON array with name/result/detail, exit 0.
	env, out, _, _ = newEnv(t, onlyWarn)
	if code := runCLI(t, env, "doctor", "--json"); code != cli.ExitOK {
		t.Errorf("--json without FAIL: exit=%d, want %d", code, cli.ExitOK)
	}
	var arr []struct {
		Name   string `json:"name"`
		Result string `json:"result"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(out.Bytes(), &arr); err != nil {
		t.Fatalf("--json output is not a JSON array: %v (out=%q)", err, out.String())
	}
	if len(arr) != 3 || arr[1].Name != "check-c" || arr[1].Result != "WARN" || arr[1].Detail != "meh" {
		t.Errorf("--json array=%+v, want 3 entries with check-c WARN meh second", arr)
	}

	// --json with a FAIL still prints the array and exits 1.
	env, out, _, _ = newEnv(t, withFail)
	if code := runCLI(t, env, "doctor", "--json"); code != cli.ExitFail {
		t.Errorf("--json with FAIL: exit=%d, want %d", code, cli.ExitFail)
	}
	if err := json.Unmarshal(out.Bytes(), &arr); err != nil || len(arr) != 4 {
		t.Errorf("--json with FAIL: not a 4-entry JSON array (err=%v out=%q)", err, out.String())
	}

	// --quick is passed through to the check runner (22 s6.1 doctor row).
	env, _, _, fd = newEnv(t, onlyWarn)
	_ = runCLI(t, env, "doctor", "--quick")
	if !fd.quick {
		t.Errorf("--quick not passed to doctor.Run")
	}
}
