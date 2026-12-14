//go:build sim

package labinstall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/sim/fakekey"
	"aam/internal/sim/labfile"
	"aam/internal/sim/scenario"
)

func inputs(t *testing.T) Inputs {
	t.Helper()
	sc, err := scenario.Load(filepath.Join("..", "scenarios", "L00c_demo_cut.toml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p, err := labfile.NewPlan(sc.Lane.Name, sc.LabIndex(), labfile.Roots{
		Lab: filepath.Join(dir, "aam_sim_lab"), Src: filepath.Join(dir, "aam_sim_src"), Dest: filepath.Join(dir, "aam_sim_dest"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.Secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.CloudKey, fakekey.New(p.Lane), 0o600); err != nil {
		t.Fatal(err)
	}
	return Inputs{
		Plan: p, Scenario: sc, Exe: Exe(p),
		MailUser: "aamlab-l00c@lab.invalid", MailPassword: "Aa1xmail", NASPassword: "Aa1xnas", AdminPassword: "Aa1xadmin-pass",
		Alerts: []string{"office@lab.local", "partner@lab.local"},
	}
}

type call struct {
	cmd      Cmd
	fileBody string // the --file contents at the time of the call
}

func recorder(calls *[]call, fail map[string]int) Runner {
	return func(c Cmd) (Result, error) {
		cl := call{cmd: c}
		for i, a := range c.Args {
			if (a == "--file" || a == "--answers") && i+1 < len(c.Args) {
				b, _ := os.ReadFile(c.Args[i+1])
				cl.fileBody = string(b)
			}
		}
		*calls = append(*calls, cl)
		if code, ok := fail[c.Step]; ok {
			return Result{Exit: code, Output: "Unknown command \"--lab-file\"."}, nil
		}
		return Result{}, nil
	}
}

func TestInstallSequence(t *testing.T) {
	in := inputs(t)
	var calls []call
	var before, after int
	err := Install(recorder(&calls, nil), in, true, Hooks{
		BeforeInstall: func() error { before = len(calls); return nil },
		AfterInstall:  func(error) { after = len(calls) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, c := range calls {
		steps = append(steps, c.cmd.Step)
	}
	want := []string{"lab build check", "set-secret gcs_key_json", "set-secret smtp_password", "set-secret nas_password", "install", "set-password admin"}
	if strings.Join(steps, ",") != strings.Join(want, ",") {
		t.Fatalf("steps %v, want %v", steps, want)
	}
	if before != 4 || after != 5 {
		t.Fatalf("hooks around install: before after %d calls, after after %d", before, after)
	}
	for i, c := range calls {
		if c.cmd.Exe != Exe(in.Plan) {
			t.Errorf("%s: exe %s", c.cmd.Step, c.cmd.Exe)
		}
		if len(c.cmd.Args) < 3 || c.cmd.Args[0] != "--lab-file" || c.cmd.Args[1] != in.Plan.LabFile {
			t.Errorf("%s: args %v do not start with --lab-file <lab file>", c.cmd.Step, c.cmd.Args)
		}
		wantEnv := i != 0 // the lab build check runs without the variable: the flag alone must be understood
		if got := len(c.cmd.Env) == 1 && c.cmd.Env[0] == EnvVar+"="+in.Plan.LabFile; got != wantEnv {
			t.Errorf("%s: env %v", c.cmd.Step, c.cmd.Env)
		}
		for _, a := range c.cmd.Args {
			for _, s := range []string{in.MailPassword, in.NASPassword, in.AdminPassword} {
				if strings.Contains(a, s) {
					t.Errorf("%s: a secret on the command line", c.cmd.Step)
				}
			}
		}
	}
	if calls[0].cmd.Args[2] != "version" {
		t.Errorf("check verb %v", calls[0].cmd.Args)
	}
	if fakekey.IsFake([]byte(calls[1].fileBody)) != nil {
		t.Error("gcs key passed is not the fake key")
	}
	if calls[2].fileBody != in.MailPassword || calls[3].fileBody != in.NASPassword {
		t.Errorf("secret files %q %q (no line end expected)", calls[2].fileBody, calls[3].fileBody)
	}
	for _, n := range []string{"smtp_password", "nas_password"} {
		if _, err := os.Stat(SecretFile(in.Plan, n)); !os.IsNotExist(err) {
			t.Errorf("%s file left behind", n)
		}
	}
	ins := calls[4].cmd.Args
	if !contains(ins, "--answers") || !contains(ins, "--quiet") || !strings.Contains(calls[4].fileBody, `"nas_path"`) {
		t.Errorf("install args %v body %q", ins, calls[4].fileBody)
	}
	if string(calls[5].cmd.Stdin) != in.AdminPassword+"\n"+in.AdminPassword+"\n" {
		t.Errorf("set-password stdin %q", calls[5].cmd.Stdin)
	}
}

func TestInstallResumeHasNoAnswers(t *testing.T) {
	in := inputs(t)
	var calls []call
	if err := Install(recorder(&calls, nil), in, false, Hooks{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		if c.cmd.Step == "install" && contains(c.cmd.Args, "--answers") {
			t.Fatalf("resume install with answers: %v", c.cmd.Args)
		}
	}
}

// TestReleaseBuildRefused: a release build fails the check ("--lab-file" is an unknown command there), and
// nothing else runs.
func TestReleaseBuildRefused(t *testing.T) {
	in := inputs(t)
	var calls []call
	called := false
	err := Install(recorder(&calls, map[string]int{"lab build check": 2}), in, true, Hooks{BeforeInstall: func() error { called = true; return nil }})
	if err == nil || !strings.Contains(err.Error(), "not a lab build") {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 1 || called {
		t.Fatalf("%d commands ran after a failed check (install hook called %v)", len(calls), called)
	}
	// A runner that cannot start the program is refused the same way.
	calls = nil
	err = Install(func(Cmd) (Result, error) { return Result{}, errors.New("not found") }, in, true, Hooks{})
	if err == nil {
		t.Fatal("start failure accepted")
	}
}

func TestInstallStopsAtFailure(t *testing.T) {
	in := inputs(t)
	var calls []call
	var afterErr error
	err := Install(recorder(&calls, map[string]int{"install": 1}), in, true, Hooks{AfterInstall: func(e error) { afterErr = e }})
	if err == nil || afterErr == nil {
		t.Fatalf("err %v after %v", err, afterErr)
	}
	if calls[len(calls)-1].cmd.Step != "install" {
		t.Fatal("set-password ran after a failed install")
	}
}

func TestInputsRefused(t *testing.T) {
	cases := map[string]func(*Inputs){
		"exe outside bin":                func(in *Inputs) { in.Exe = `C:\AAMBackup\aam.exe` },
		"remote scenario, stand-in plan": func(in *Inputs) { in.Scenario.Lab.NAS = "remote" },
		"remote plan, stand-in scenario": func(in *Inputs) {
			_ = in.Plan.UseRemoteNAS(`\\HOST\aam_nas\aam_sim_x`, "u")
		},
		"mail user":        func(in *Inputs) { in.MailUser = "aamlab-L00c" },
		"no admin pass":    func(in *Inputs) { in.AdminPassword = "" },
		"admin pass lines": func(in *Inputs) { in.AdminPassword = "a\nb" },
		"lab file space":   func(in *Inputs) { in.Plan.LabFile = `C:\aam sim\lab.toml` },
	}
	for name, mut := range cases {
		in := inputs(t)
		mut(&in)
		var calls []call
		if err := Install(recorder(&calls, nil), in, true, Hooks{}); err == nil || len(calls) != 0 {
			t.Errorf("%s: err %v, %d commands", name, err, len(calls))
		}
	}
}

// TestAnswersAreValidForTheProduct: the answers file the driver writes is read by the product's own
// setup.Answers and gives a config that config.Validate accepts (with the NAS address not local, as in the
// lab build, which drops TEST-NET-1 from this machine's addresses in config.DefaultEnv and the nas target).
func TestAnswersAreValidForTheProduct(t *testing.T) {
	in := inputs(t)
	b, err := Answers(in)
	if err != nil {
		t.Fatal(err)
	}
	var a setup.Answers
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		t.Fatal(err)
	}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg := a.ToConfig()
	env := config.Env{
		PathExists: func(string) (bool, error) { return true, nil },
		LocalNames: func() []string { return []string{"localhost"} },
		LocalIPs:   func() []net.IP { return nil },
	}
	for _, p := range config.Validate(&cfg, env) {
		if p.Severity == config.SevError {
			t.Errorf("config error: %s: %s", p.Key, p.Msg)
		}
	}
	if cfg.NAS == nil || cfg.NAS.Path != `\\`+in.Plan.NASIP+`\`+in.Plan.ShareName+`\main` || cfg.NAS.Schedule != "daily 21:30" ||
		cfg.NAS.MaxHours != 3 || !cfg.NAS.WOL.Enabled || !cfg.NAS.ShutdownAfterBackup || cfg.Cloud.Schedule != "daily 23:30" ||
		cfg.Source.Mode != "fy" || cfg.Source.Path != in.Plan.Source ||
		cfg.Cloud.MaxHours != 3 || cfg.NAS.VersionsRetentionDays != 90 {
		t.Fatalf("config %+v nas %+v", cfg, cfg.NAS)
	}
	// The fake key passes set-secret's check.
	k, _ := os.ReadFile(in.Plan.CloudKey)
	if _, err := secrets.ValidateGCSKey(k); err != nil {
		t.Fatal(err)
	}
}

func TestWindowHours(t *testing.T) {
	for _, c := range []struct {
		at, end string
		want    int
	}{{"23:00", "06:00", 7}, {"21:30", "04:00", 7}, {"23:30", "02:30", 3}, {"10:00", "10:00", 23}, {"23:00", "", 0}, {"x", "06:00", 0}} {
		if got := windowHours(c.at, c.end); got != c.want {
			t.Errorf("windowHours(%q, %q) = %d, want %d", c.at, c.end, got, c.want)
		}
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// labWin is the minimal Windows fake for running the product's own CLI in-process.
type labWin struct{}

func (labWin) IsWindowsService() (bool, error)     { return false, nil }
func (labWin) IsElevated() bool                    { return true }
func (labWin) CurrentUser() string                 { return `HOST\admin` }
func (labWin) ServiceState(string) (string, error) { return "stopped", nil }
func (labWin) EventLog(int, string, string) error  { return nil }
func (labWin) RunService(context.Context) int      { return 0 }

// The exact set-secret argv the installer builds (`set-secret <name> --file <file>`) must parse in the product.
func TestSetSecretArgvParsesInProduct(t *testing.T) {
	in := inputs(t)
	root := t.TempDir()
	p := paths.New(filepath.Join(root, "root"), filepath.Join(root, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	var verbs []string
	run := func(c Cmd) (Result, error) {
		if len(c.Args) > 3 && c.Args[2] == "set-secret" {
			verbs = append(verbs, c.Args[3])
			var errb bytes.Buffer
			code := cli.Run(cli.Env{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: &errb, Paths: p, Win: labWin{}}, c.Args[2:])
			return Result{Exit: code, Output: errb.String()}, nil
		}
		return Result{}, nil
	}
	if err := Install(run, in, true, Hooks{}); err != nil {
		t.Fatalf("install sequence: %v", err)
	}
	if strings.Join(verbs, ",") != "gcs_key_json,smtp_password,nas_password" {
		t.Fatalf("set-secret calls %v", verbs)
	}
}
