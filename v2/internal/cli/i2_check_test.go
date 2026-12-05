package cli

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/paths"
	"aam/internal/setup"
	"aam/internal/testsupport/fakewin"
	"aam/internal/winsys"
)

// I2: `aam check` through the real dispatcher (Run), with fake Windows, network and mail.

type checkRig struct {
	env     Env
	out     *bytes.Buffer
	errb    *bytes.Buffer
	base    string
	root    string
	answers string
	fw      *fakewin.FW
}

func newCheckRig(t *testing.T, elevated bool, answersJSON func(src string) string) *checkRig {
	t.Helper()
	base := t.TempDir()
	src := filepath.Join(base, "Data")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Before an install neither the data root nor the program folder exists.
	root := filepath.Join(base, "root")
	r := &checkRig{
		base: base, root: root, out: &bytes.Buffer{}, errb: &bytes.Buffer{}, fw: fakewin.New(t, nil),
		answers: filepath.Join(base, "answers.json"),
	}
	if answersJSON != nil {
		if err := os.WriteFile(r.answers, []byte(answersJSON(src)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.env = Env{
		Stdout: r.out, Stderr: r.errb, Stdin: strings.NewReader(""),
		Paths: paths.New(root, filepath.Join(base, "bin")),
		Now:   func() time.Time { return time.Date(2026, time.December, 5, 9, 0, 0, 0, time.FixedZone("IST", 19800)) },
		Win:   &restoreWin{elevated: elevated},
	}
	r.fw.SetARP("192.168.1.50", "AA:BB:CC:DD:EE:FF")
	prev := checkDepsFor
	checkDepsFor = func(env Env, proxy string) setup.CheckDeps {
		return setup.CheckDeps{
			Probe: setup.ProbeDeps{
				Dial: r.fw.Dial, WNet: r.fw, ARP: r.fw, RunTool: r.fw.RunSystemTool,
				LookupIP:     func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.50")}, nil },
				LocalCIDRs:   func() ([]string, error) { return []string{"192.168.1.20/24"}, nil },
				ComputerName: "AAM-TEST-PC",
				FS:           &setup.OSCanaryFS{},
			},
			IsElevated: env.Win.IsElevated,
			OSVersion:  func() string { return "Windows 11 10.0.26300" },
			DiskFree:   func(string) (int64, error) { return 50 << 30, nil },
			LongPaths:  func() (bool, error) { return true, nil },
			VSSStart:   func() (string, error) { return "manual", nil },
			ListenFree: func(int) (bool, error) { return true, nil },
			Clock:      func(context.Context) clockcheck.Result { return clockcheck.Result{Kind: clockcheck.KindOK} },
		}
	}
	t.Cleanup(func() { checkDepsFor = prev })
	return r
}

func plainAnswers(src string) string {
	return fmt.Sprintf(`{"firm_name":"Test Firm","source_path":%q,"cloud_bucket":"aam-test","smtp_username":"ops@example.test","alerts":["ops@example.test"]}`, src)
}

func (r *checkRig) run(args ...string) int {
	return Run(r.env, append([]string{"check"}, args...))
}

// Not elevated, nothing installed: the verb runs, says so in a line and exit code 0, and leaves no log, no data
// folder and the answers file where it was.
func TestI2_CheckBeforeInstallWritesNothing(t *testing.T) {
	r := newCheckRig(t, false, plainAnswers)
	before, _ := os.ReadFile(r.answers)
	code := r.run("--answers", r.answers, "--only", "preinstall")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, r.errb.String())
	}
	if r.errb.Len() != 0 {
		t.Errorf("stderr = %q, want empty", r.errb.String())
	}
	if _, err := os.Stat(r.root); !os.IsNotExist(err) {
		t.Errorf("the data root exists after a check (err %v)", err)
	}
	if got, err := os.ReadFile(r.answers); err != nil || !bytes.Equal(got, before) {
		t.Errorf("the answers file was changed or removed (%v)", err)
	}
	if !strings.Contains(r.out.String(), "admin\tFAIL\tSetup does not run with administrator rights\tClose the setup. Start it again with Run as administrator.\n") {
		t.Errorf("no FAIL line for the missing right:\n%s", r.out.String())
	}
}

// The exact output of a healthy preinstall group: four tab-separated fields per line, in this order.
func TestI2_CheckOutputTable(t *testing.T) {
	r := newCheckRig(t, true, plainAnswers)
	if code := r.run("--answers", r.answers, "--only", "preinstall"); code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, r.errb.String())
	}
	src := filepath.Join(r.base, "Data")
	want := strings.Join([]string{
		"admin\tPASS\tAAM Backup runs with administrator rights\t",
		"windows\tPASS\tWindows 11 10.0.26300\t",
		"disk\tPASS\t51200 MB free on C:\t",
		"port\tPASS\tPort 8443 is free\t",
		"source\tPASS\tThe folder " + src + " exists\t",
		"clock\tPASS\tThe clock agrees with internet time\t",
		"longpaths\tPASS\tLong paths are turned on\t",
		"vss\tPASS\tThe Volume Shadow Copy service is present\t",
	}, "\n") + "\n"
	if r.out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", r.out.String(), want)
	}
	for _, l := range strings.Split(strings.TrimSuffix(r.out.String(), "\n"), "\n") {
		if strings.Count(l, "\t") != 3 {
			t.Errorf("line %q has not four fields", l)
		}
	}
}

// Groups that cannot run say NOT_TESTED and the exit code is still 0 (a skipped test is not a failure).
func TestI2_CheckNotTestedLines(t *testing.T) {
	r := newCheckRig(t, true, plainAnswers)
	if code := r.run("--answers", r.answers, "--only", "mail,nas,wol-send,nas-reach,nas-shutdown,gcs"); code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, r.errb.String())
	}
	got := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(r.out.String()), "\n") {
		f := strings.Split(l, "\t")
		got[f[0]] = f[1]
	}
	for _, id := range []string{"mail", "nas", "wol_send", "nas_reach", "nas_shutdown", "gcs"} {
		if got[id] != "NOT_TESTED" {
			t.Errorf("%s = %q, want NOT_TESTED\n%s", id, got[id], r.out.String())
		}
	}
}

func TestI2_CheckExitCodes(t *testing.T) {
	cases := []struct {
		name    string
		answers func(src string) string
		args    []string
		want    int
		stdout  bool // some stdout expected
	}{
		{"unknown group", plainAnswers, []string{"--only", "everything"}, ExitUsage, false},
		{"positional argument", plainAnswers, []string{"extra"}, ExitUsage, false},
		{"unknown flag", plainAnswers, []string{"--nope"}, ExitUsage, false},
		{"help", plainAnswers, []string{"--help"}, ExitOK, true},
		{"answers file missing", nil, []string{"--answers", "nope.json"}, ExitFail, false},
		{"answers with a typo", func(string) string { return `{"smtp_pasword":"x"}` }, []string{"--answers", "@"}, ExitFail, false},
		{"first install without the required keys", func(string) string { return `{"proxy":"http://10.0.0.1:3128"}` }, []string{"--answers", "@"}, ExitFail, false},
		{"no answers and no installed config", nil, nil, ExitFail, false},
		{"a FAIL line is still exit 0", plainAnswers, []string{"--answers", "@", "--only", "preinstall"}, ExitOK, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newCheckRig(t, false, c.answers)
			args := append([]string(nil), c.args...)
			for i, a := range args {
				if a == "@" {
					args[i] = r.answers
				}
			}
			if code := r.run(args...); code != c.want {
				t.Errorf("exit %d, want %d (stdout %q stderr %q)", code, c.want, r.out.String(), r.errb.String())
			}
			if c.stdout != (r.out.Len() > 0) {
				t.Errorf("stdout = %q", r.out.String())
			}
		})
	}
}

// The NAS shutdown through the verb: only the group nas-shutdown plus the flag shuts the NAS down.
func TestI2_CheckShutdownNeedsGroupAndFlag(t *testing.T) {
	nasAnswers := func(src string) string {
		return fmt.Sprintf(`{"firm_name":"F","source_path":%q,"cloud_bucket":"b","nas_path":"\\\\nas.test\\aam\\backups","nas_username":"nas-user","nas_password":"nas-pw-123456"}`, src)
	}
	shutdownCalls := func(r *checkRig) int {
		n := 0
		for _, c := range r.fw.Calls("Tool") {
			if c.Name == "shutdown" {
				n++
			}
		}
		return n
	}
	cases := []struct {
		args  []string
		calls int
		line  string
	}{
		{[]string{"--only", "nas-shutdown"}, 0, "nas_shutdown\tNOT_TESTED"},
		{[]string{"--only", "preinstall,nas,wol-send,nas-reach,gcs,mail", "--i-know-it-shuts-down"}, 0, ""},
		{[]string{"--i-know-it-shuts-down"}, 0, ""},
		{[]string{"--only", "nas-shutdown", "--i-know-it-shuts-down"}, 1, "nas_shutdown\tPASS"},
	}
	for _, c := range cases {
		r := newCheckRig(t, true, nasAnswers)
		r.fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
		if code := r.run(append([]string{"--answers", r.answers}, c.args...)...); code != ExitOK {
			t.Fatalf("%v: exit %d stderr %q", c.args, code, r.errb.String())
		}
		if got := shutdownCalls(r); got != c.calls {
			t.Errorf("%v: %d shutdown calls, want %d", c.args, got, c.calls)
		}
		if c.line != "" && !strings.Contains(r.out.String(), c.line) {
			t.Errorf("%v: output lacks %q:\n%s", c.args, c.line, r.out.String())
		}
	}
}

// Without an answers file the installed config is checked (the dashboard's and the post-install form).
func TestI2_CheckInstalledConfig(t *testing.T) {
	r := newCheckRig(t, true, nil)
	if err := os.MkdirAll(r.root, 0o750); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(r.base, "Data")
	writeTestFile(t, r.env.Paths.Config(), fmt.Sprintf("schema_version = 1\nfirm_name = \"F\"\n[source]\nmode = \"fy\"\npath = %q\n[cloud]\nbucket = \"b\"\nprefix = \"p/\"\n"+
		"[notifications]\nsmtp_host = \"smtp.example.test\"\nsmtp_port = 587\nsmtp_username = \"u@example.test\"\nsender = \"u@example.test\"\nalerts = [\"u@example.test\"]\n", src))
	if code := r.run("--only", "preinstall"); code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, r.errb.String())
	}
	// installed: the dashboard port is held by AAM itself
	if !strings.Contains(r.out.String(), "port\tNOT_TESTED\t") || !strings.Contains(r.out.String(), "source\tPASS\t") {
		t.Errorf("output:\n%s", r.out.String())
	}
}

// The verb is in the table and the command list.
func TestI2_CheckIsListed(t *testing.T) {
	if _, ok := verbByName("check"); !ok {
		t.Fatal("check has no row in verbTable")
	}
	var b bytes.Buffer
	printUsage(&b)
	if !strings.Contains(b.String(), "  check ") {
		t.Errorf("usage does not list check:\n%s", b.String())
	}
}

// The doctor's supplied-certificate row reads the real tls folder through web.LoadSuppliedCert.
func TestI2_DoctorSuppliedCertSeam(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := os.MkdirAll(p.TLSDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	o := liveDoctorOps{paths: p, now: time.Now}
	if present, reason := o.suppliedCert(time.Now()); present || reason != "" {
		t.Errorf("empty tls folder: present=%v reason=%q", present, reason)
	}
	writeTestFile(t, filepath.Join(p.TLSDir(), "supplied-cert.pem"), "not a certificate")
	writeTestFile(t, filepath.Join(p.TLSDir(), "supplied-key.pem"), "not a key")
	if present, reason := o.suppliedCert(time.Now()); !present || reason == "" {
		t.Errorf("bad pair: present=%v reason=%q, want present with a reason", present, reason)
	}
}
