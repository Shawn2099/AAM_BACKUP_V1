package setup_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/mail"
	"aam/internal/setup"
	"aam/internal/testsupport"
	"aam/internal/testsupport/fakewin"
	"aam/internal/winsys"
)

// I2: the checks of the wizard and the dashboard (setup/check.go), each group with fakes.

const chkMailPW = "mail-pw-SECRET-1234"

// chkRig is a machine where every check passes. A test changes one thing and reads one line.
type chkRig struct {
	t      *testing.T
	d      setup.CheckDeps
	fw     *fakewin.FW
	base   string // everything a check could write to lives under here
	share  string // local folder that testNASPath maps to
	src    string
	in     setup.CheckInput
	mailTo [][]string
	mailEr mail.Result
	udp    []string
	mu     sync.Mutex
}

func newChkRig(t *testing.T) *chkRig {
	t.Helper()
	r := &chkRig{t: t, base: t.TempDir(), mailEr: mail.Result{Outcome: mail.SENT}}
	r.share = filepath.Join(r.base, "share")
	r.src = filepath.Join(r.base, "Data")
	for _, d := range []string{r.share, r.src} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.src, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.fw = fakewin.New(t, nil)
	r.fw.SetARP(testNASIP, testNASMAC)
	r.d = setup.CheckDeps{
		Probe: setup.ProbeDeps{
			Dial:    r.fw.Dial,
			WNet:    r.fw,
			ARP:     r.fw,
			RunTool: r.fw.RunSystemTool,
			LookupIP: func(context.Context, string) ([]net.IP, error) {
				return []net.IP{net.ParseIP(testNASIP)}, nil
			},
			LocalCIDRs:   func() ([]string, error) { return []string{testNICCIDR}, nil },
			ComputerName: testPCName,
			FS:           mappedFS{unc: testNASPath, dir: r.share, base: &setup.OSCanaryFS{}},
			Log:          discardLog,
		},
		IsElevated: func() bool { return true },
		OSVersion:  func() string { return "Windows 11 10.0.26300" },
		DiskFree:   func(string) (int64, error) { return 50 << 30, nil },
		LongPaths:  func() (bool, error) { return true, nil },
		VSSStart:   func() (string, error) { return "manual", nil },
		ListenFree: func(int) (bool, error) { return true, nil },
		Clock:      func(context.Context) clockcheck.Result { return clockcheck.Result{Kind: clockcheck.KindOK} },
		SendMail: func(_ context.Context, _ mail.Settings, pw string, m mail.Mail) mail.Result {
			r.mu.Lock()
			defer r.mu.Unlock()
			if pw != chkMailPW {
				return mail.Result{Outcome: mail.FAILED_PERM, AuthRejected: true}
			}
			r.mailTo = append(r.mailTo, m.To)
			return r.mailEr
		},
		SendUDP: func(addr string, _ []byte) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.udp = append(r.udp, addr)
			return nil
		},
		SystemDrive: "C:",
		WindowsUser: `PC\admin`,
	}
	cfg := config.Default()
	cfg.Source.Path = r.src
	cfg.Cloud.Bucket = "aam-test-bucket"
	cfg.Cloud.Prefix = "check-test"
	cfg.Notifications.SMTPHost = "smtp.example.test"
	cfg.Notifications.SMTPPort = 587
	cfg.Notifications.SMTPUsername = "ops@example.test"
	cfg.Notifications.Sender = "ops@example.test"
	cfg.Notifications.Alerts = []string{"a@example.test", "b@example.test"}
	cfg.NAS = &config.NAS{Path: testNASPath, Username: "nas-user",
		WOL: config.WOL{Enabled: true, MAC: testNASMAC, Broadcast: "192.168.1.255"}}
	r.in = setup.CheckInput{Cfg: cfg, Secrets: setup.CheckSecrets{
		SMTPPassword: chkMailPW, NASPassword: "nas-pw-SECRET-77", GCSKeyJSON: validGCSKey}}
	return r
}

func (r *chkRig) run(groups ...string) []setup.CheckResult {
	r.t.Helper()
	return setup.RunChecks(context.Background(), r.d, groups, r.in)
}

func lineOf(t *testing.T, rs []setup.CheckResult, id string) setup.CheckResult {
	t.Helper()
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no line %q in %v", id, rs)
	return setup.CheckResult{}
}

func (r *chkRig) shutdownCalls() int {
	n := 0
	for _, c := range r.fw.Calls("Tool") {
		if c.Name == "shutdown" {
			n++
		}
	}
	return n
}

func TestI2_FormatCheckLine(t *testing.T) {
	cases := []struct {
		in   setup.CheckResult
		want string
	}{
		{setup.CheckResult{ID: "disk", State: setup.CheckPass, Message: "50000 MB free on C:"}, "disk\tPASS\t50000 MB free on C:\t"},
		{setup.CheckResult{ID: "mail", State: setup.CheckFail, Message: "a\tb\nc", Fix: " fix  it "}, "mail\tFAIL\ta b c\tfix it"},
		{setup.CheckResult{ID: "nas", State: setup.CheckNotTested, Message: "No NAS is set"}, "nas\tNOT_TESTED\tNo NAS is set\t"},
	}
	for _, c := range cases {
		got := setup.FormatCheckLine(c.in)
		if got != c.want || strings.Count(got, "\t") != 3 || strings.ContainsAny(got, "\r\n") {
			t.Errorf("FormatCheckLine(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestI2_PreinstallTable(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *chkRig)
		id     string
		want   setup.CheckState
	}{
		{"all good: admin", func(*chkRig) {}, "admin", setup.CheckPass},
		{"not elevated", func(r *chkRig) { r.d.IsElevated = func() bool { return false } }, "admin", setup.CheckFail},
		{"windows 10", func(r *chkRig) { r.d.OSVersion = func() string { return "Windows 10 10.0.14393" } }, "windows", setup.CheckPass},
		{"windows 8", func(r *chkRig) { r.d.OSVersion = func() string { return "Windows 6.3.9600" } }, "windows", setup.CheckFail},
		{"disk 1 GB", func(r *chkRig) { r.d.DiskFree = func(string) (int64, error) { return 1 << 30, nil } }, "disk", setup.CheckWarn},
		{"disk 100 MB", func(r *chkRig) { r.d.DiskFree = func(string) (int64, error) { return 100 << 20, nil } }, "disk", setup.CheckFail},
		{"disk unreadable", func(r *chkRig) { r.d.DiskFree = func(string) (int64, error) { return 0, errors.New("x") } }, "disk", setup.CheckWarn},
		{"port free", func(*chkRig) {}, "port", setup.CheckPass},
		{"port used", func(r *chkRig) { r.d.ListenFree = func(int) (bool, error) { return false, errors.New("in use") } }, "port", setup.CheckFail},
		{"port used, upgrade", func(r *chkRig) {
			r.d.ListenFree = func(int) (bool, error) { return false, errors.New("in use") }
			r.in.Upgrade = true
		}, "port", setup.CheckNotTested},
		{"source ok", func(*chkRig) {}, "source", setup.CheckPass},
		{"source missing", func(r *chkRig) { r.in.Cfg.Source.Path = filepath.Join(r.base, "nope") }, "source", setup.CheckFail},
		{"source is a file", func(r *chkRig) { r.in.Cfg.Source.Path = filepath.Join(r.src, "a.txt") }, "source", setup.CheckFail},
		{"source empty", func(r *chkRig) {
			r.in.Cfg.Source.Path = filepath.Join(r.base, "empty")
			_ = os.MkdirAll(r.in.Cfg.Source.Path, 0o750)
		}, "source", setup.CheckWarn},
		{"clock ok", func(*chkRig) {}, "clock", setup.CheckPass},
		{"clock 10 min off", func(r *chkRig) {
			r.d.Clock = func(context.Context) clockcheck.Result {
				return clockcheck.Result{Kind: clockcheck.KindOff, SkewS: 600}
			}
		}, "clock", setup.CheckWarn},
		{"clock 2 h off", func(r *chkRig) {
			r.d.Clock = func(context.Context) clockcheck.Result {
				return clockcheck.Result{Kind: clockcheck.KindSkewed, SkewS: -7200}
			}
		}, "clock", setup.CheckFail},
		{"clock unverified", func(r *chkRig) {
			r.d.Clock = func(context.Context) clockcheck.Result { return clockcheck.Result{Kind: clockcheck.KindUnverified} }
		}, "clock", setup.CheckWarn},
		{"long paths off", func(r *chkRig) { r.d.LongPaths = func() (bool, error) { return false, nil } }, "longpaths", setup.CheckWarn},
		{"vss disabled", func(r *chkRig) { r.d.VSSStart = func() (string, error) { return "disabled", nil } }, "vss", setup.CheckFail},
		{"vss missing", func(r *chkRig) { r.d.VSSStart = func() (string, error) { return "", winsys.ErrNotInstalled } }, "vss", setup.CheckFail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newChkRig(t)
			c.mutate(r)
			rows := r.run(setup.GroupPreinstall)
			if len(rows) != 8 {
				t.Fatalf("%d lines, want 8: %v", len(rows), rows)
			}
			if got := lineOf(t, rows, c.id); got.State != c.want {
				t.Errorf("%s = %s (%q), want %s", c.id, got.State, got.Message, c.want)
			}
			// a FAIL line always says what to do
			for _, row := range rows {
				if row.State == setup.CheckFail && row.Fix == "" {
					t.Errorf("%s FAIL has no fix", row.ID)
				}
			}
		})
	}
}

func TestI2_MailTable(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *chkRig)
		want   setup.CheckState
		text   string
	}{
		{"sent", func(*chkRig) {}, setup.CheckPass, "SENT to 2 email addresses"},
		{"no mail server", func(r *chkRig) { r.in.Cfg.Notifications.SMTPHost = "" }, setup.CheckNotTested, "No email server"},
		{"no password", func(r *chkRig) { r.in.Secrets.SMTPPassword = "" }, setup.CheckNotTested, "No email password"},
		{"no recipient", func(r *chkRig) { r.in.Cfg.Notifications.Alerts = nil }, setup.CheckNotTested, "No alert email address"},
		{"login refused", func(r *chkRig) { r.in.Secrets.SMTPPassword = "wrong" }, setup.CheckFail, "did not accept the login"},
		{"host not found", func(r *chkRig) {
			r.mailEr = mail.Result{Outcome: mail.FAILED_TEMP, Err: "dial tcp: lookup smtp.example.test: no such host"}
		}, setup.CheckFail, "did not find the email server smtp.example.test"},
		{"port blocked", func(r *chkRig) {
			r.mailEr = mail.Result{Outcome: mail.FAILED_TEMP, Err: "dial tcp 1.2.3.4:587: i/o timeout"}
		}, setup.CheckFail, "No answer from smtp.example.test on port 587"},
		{"tls refused", func(r *chkRig) {
			r.mailEr = mail.Result{Outcome: mail.FAILED_PERM, Err: "starttls: x509: certificate signed by unknown authority"}
		}, setup.CheckFail, "secure connection"},
		{"sender refused", func(r *chkRig) {
			r.mailEr = mail.Result{Outcome: mail.FAILED_PERM, SMTPCode: 553, Err: "5.7.1 sender not owned by user"}
		}, setup.CheckFail, "send email as"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newChkRig(t)
			c.mutate(r)
			got := lineOf(t, r.run(setup.GroupMail), "mail")
			if got.State != c.want || !strings.Contains(got.Message, c.text) {
				t.Errorf("mail = %s %q, want %s containing %q", got.State, got.Message, c.want, c.text)
			}
			if strings.Contains(setup.FormatCheckLine(got), chkMailPW) || strings.Contains(setup.FormatCheckLine(got), "wrong") {
				t.Error("a password reached the output line")
			}
		})
	}
	t.Run("recipients and subject", func(t *testing.T) {
		r := newChkRig(t)
		r.run(setup.GroupMail)
		if len(r.mailTo) != 1 || strings.Join(r.mailTo[0], ",") != "a@example.test,b@example.test" {
			t.Errorf("mail went to %v", r.mailTo)
		}
	})
}

func TestI2_NASTable(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *chkRig)
		want   setup.CheckState
		text   string
	}{
		{"login and write", func(*chkRig) {}, setup.CheckPass, "Test file written and removed"},
		{"no NAS", func(r *chkRig) { r.in.Cfg.NAS = nil }, setup.CheckNotTested, "No NAS"},
		{"no password", func(r *chkRig) { r.in.Secrets.NASPassword = "" }, setup.CheckNotTested, "No NAS password"},
		{"wrong password", func(r *chkRig) { r.fw.ScriptAdd(testShare, 1326) }, setup.CheckFail, "did not accept the user name or password"},
		{"login clash", func(r *chkRig) { r.fw.ScriptAdd(testShare, 1219, 1219) }, setup.CheckFail, "already connected"},
		{"server not found", func(r *chkRig) {
			r.in.Cfg.NAS.WOL.Enabled = false
			r.fw.ScriptDial(testNASDial, false)
		}, setup.CheckFail, "did not find the NAS"},
		// "Check Now" connects without waking the NAS: a Wake-on-LAN NAS that sleeps in the day is no failure.
		{"server asleep, wake-up on", func(r *chkRig) { r.fw.ScriptDial(testNASDial, false) }, setup.CheckWarn, "The NAS can be asleep"},
		// The dashboard has no Windows user to name: no "tested as" sentence, and no WARN for it.
		{"no NAS user, no Windows user", func(r *chkRig) {
			r.in.Cfg.NAS.Username = ""
			r.d.WindowsUser = ""
		}, setup.CheckPass, "Test file written and removed"},
		{"share missing", func(r *chkRig) { r.fw.ScriptAdd(testShare, 67) }, setup.CheckFail, "no share named aam"},
		{"no write right", func(r *chkRig) {
			r.d.Probe.FS = &recordingFS{inner: r.d.Probe.FS, createErr: fs.ErrPermission}
		}, setup.CheckFail, "cannot write"},
		{"path is this server", func(r *chkRig) {
			r.d.Probe.LocalCIDRs = func() ([]string, error) { return []string{testNASIP + "/24"}, nil }
		}, setup.CheckFail, "on the main server"},
		{"no NAS user", func(r *chkRig) { r.in.Cfg.NAS.Username = "" }, setup.CheckWarn, `AAM Backup tested the NAS as PC\admin`},
		{"test file left", func(r *chkRig) {
			r.d.Probe.FS = &recordingFS{inner: r.d.Probe.FS, removeErr: errors.New("busy")}
		}, setup.CheckWarn, "could not delete the test file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newChkRig(t)
			c.mutate(r)
			got := lineOf(t, r.run(setup.GroupNAS), "nas")
			if got.State != c.want || !strings.Contains(got.Message, c.text) {
				t.Errorf("nas = %s %q, want %s containing %q", got.State, got.Message, c.want, c.text)
			}
			if strings.Contains(setup.FormatCheckLine(got), "nas-pw-SECRET") {
				t.Error("the NAS password reached the output line")
			}
		})
	}
}

func TestI2_WakeAndReach(t *testing.T) {
	t.Run("NAS down: packet sent", func(t *testing.T) {
		r := newChkRig(t)
		r.fw.ScriptDial(testNASDial, false)
		got := lineOf(t, r.run(setup.GroupWolSend), "wol_send")
		if got.State != setup.CheckPass || len(r.udp) != 3 || r.udp[0] != "192.168.1.255:9" {
			t.Errorf("wol_send = %s %q, udp %v", got.State, got.Message, r.udp)
		}
	})
	t.Run("NAS already on: no packet, WARN", func(t *testing.T) {
		r := newChkRig(t)
		got := lineOf(t, r.run(setup.GroupWolSend), "wol_send")
		if got.State != setup.CheckWarn || len(r.udp) != 0 || !strings.Contains(got.Message, "already on") {
			t.Errorf("wol_send = %s %q, udp %v", got.State, got.Message, r.udp)
		}
	})
	t.Run("not configured", func(t *testing.T) {
		r := newChkRig(t)
		r.in.Cfg.NAS.WOL = config.WOL{}
		if got := lineOf(t, r.run(setup.GroupWolSend), "wol_send"); got.State != setup.CheckNotTested {
			t.Errorf("wol_send = %s", got.State)
		}
	})
	t.Run("reach polling", func(t *testing.T) {
		r := newChkRig(t)
		r.fw.ScriptDial(testNASDial, false, true)
		if got := lineOf(t, r.run(setup.GroupNASReach), "nas_reach"); got.State != setup.CheckFail {
			t.Errorf("first poll = %s, want FAIL (not answering yet)", got.State)
		}
		if got := lineOf(t, r.run(setup.GroupNASReach), "nas_reach"); got.State != setup.CheckPass {
			t.Errorf("second poll = %s, want PASS", got.State)
		}
	})
}

// The NAS shutdown never runs unless asked for in so many words, never for this machine.
func TestI2_ShutdownOnlyWhenAsked(t *testing.T) {
	t.Run("every group, no opt-in: no shutdown, line says not chosen", func(t *testing.T) {
		r := newChkRig(t)
		rows := r.run(setup.CheckGroups...)
		if n := r.shutdownCalls(); n != 0 {
			t.Fatalf("%d shutdown calls without the opt-in", n)
		}
		if got := lineOf(t, rows, "nas_shutdown"); got.State != setup.CheckNotTested || !strings.Contains(got.Message, "You did not choose this test") {
			t.Errorf("nas_shutdown = %s %q", got.State, got.Message)
		}
	})
	t.Run("opt-in but the group is not asked for: no shutdown", func(t *testing.T) {
		r := newChkRig(t)
		r.in.AllowShutdown = true
		r.run(setup.DefaultCheckGroups...)
		r.run(setup.GroupWolSend, setup.GroupNASReach)
		if n := r.shutdownCalls(); n != 0 {
			t.Fatalf("%d shutdown calls from other groups", n)
		}
	})
	t.Run("opt-in, host is this machine: none", func(t *testing.T) {
		r := newChkRig(t)
		r.in.AllowShutdown = true
		r.d.Probe.LocalCIDRs = func() ([]string, error) { return []string{testNASIP + "/24"}, nil }
		got := lineOf(t, r.run(setup.GroupNASShutdown), "nas_shutdown")
		if got.State != setup.CheckFail || r.shutdownCalls() != 0 {
			t.Errorf("state %s, %d calls", got.State, r.shutdownCalls())
		}
	})
	t.Run("opt-in, host cannot be checked: none", func(t *testing.T) {
		r := newChkRig(t)
		r.in.AllowShutdown = true
		r.d.Probe.LookupIP = func(context.Context, string) ([]net.IP, error) { return nil, errors.New("dns") }
		got := lineOf(t, r.run(setup.GroupNASShutdown), "nas_shutdown")
		if got.State != setup.CheckNotTested || r.shutdownCalls() != 0 {
			t.Errorf("state %s, %d calls", got.State, r.shutdownCalls())
		}
	})
	t.Run("opt-in, remote NAS accepts", func(t *testing.T) {
		r := newChkRig(t)
		r.in.AllowShutdown = true
		r.fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
		got := lineOf(t, r.run(setup.GroupNASShutdown), "nas_shutdown")
		if got.State != setup.CheckPass || r.shutdownCalls() != 1 {
			t.Fatalf("state %s, %d calls", got.State, r.shutdownCalls())
		}
		for _, c := range r.fw.Calls("Tool") {
			if c.Name == "shutdown" && !strings.Contains(strings.Join(c.Args, " "), `\\nas.test /s`) {
				t.Errorf("shutdown argv = %v", c.Args)
			}
		}
	})
	t.Run("opt-in, remote NAS refuses", func(t *testing.T) {
		r := newChkRig(t)
		r.in.AllowShutdown = true // unscripted shutdown answers exit 5
		got := lineOf(t, r.run(setup.GroupNASShutdown), "nas_shutdown")
		if got.State != setup.CheckFail || !strings.Contains(got.Message, "did not accept the turn-off command") {
			t.Errorf("state %s %q", got.State, got.Message)
		}
	})
}

func TestI2_GCS(t *testing.T) {
	run := func(t *testing.T, rules []testsupport.Rule, mutate func(r *chkRig)) (setup.CheckResult, string) {
		t.Helper()
		r := newChkRig(t)
		_, exe, calls, _ := newGCSFixture(t, validGCSKey, rules)
		r.d.Probe.RcloneExe = exe
		if mutate != nil {
			mutate(r)
		}
		return lineOf(t, r.run(setup.GroupGCS), "gcs"), calls
	}
	t.Run("ok", func(t *testing.T) {
		got, _ := run(t, okGCSRules(), nil)
		if got.State != setup.CheckPass || !strings.Contains(got.Message, "wrote and deleted a test file") {
			t.Errorf("gcs = %s %q", got.State, got.Message)
		}
	})
	t.Run("not tested without a bucket or a key", func(t *testing.T) {
		got, _ := run(t, okGCSRules(), func(r *chkRig) { r.in.Cfg.Cloud.Bucket = "" })
		if got.State != setup.CheckNotTested {
			t.Errorf("no bucket: %s", got.State)
		}
		got, _ = run(t, okGCSRules(), func(r *chkRig) { r.in.Secrets.GCSKeyJSON = "" })
		if got.State != setup.CheckNotTested {
			t.Errorf("no key: %s", got.State)
		}
	})
	t.Run("key is not a key file", func(t *testing.T) {
		got, _ := run(t, okGCSRules(), func(r *chkRig) { r.in.Secrets.GCSKeyJSON = `{"hello":1}` })
		if got.State != setup.CheckFail || !strings.Contains(got.Message, "not a Google service account key") {
			t.Errorf("gcs = %s %q", got.State, got.Message)
		}
	})
	t.Run("bucket not found", func(t *testing.T) {
		got, _ := run(t, []testsupport.Rule{{Cmd: "lsjson", Exit: 1, Stderr: "googleapi: Error 404: The specified bucket does not exist., notFound"}}, nil)
		if got.State != setup.CheckFail || !strings.Contains(got.Message, "did not find the cloud storage aam-test-bucket") {
			t.Errorf("gcs = %s %q", got.State, got.Message)
		}
	})
	t.Run("no write permission", func(t *testing.T) {
		got, _ := run(t, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 0, Stdout: "[]"},
			{Cmd: "copyto", Exit: 1, Stderr: "googleapi: Error 403: Caller does not have storage.objects.create access"},
		}, nil)
		if got.State != setup.CheckFail || !strings.Contains(got.Message, "cannot write") {
			t.Errorf("gcs = %s %q", got.State, got.Message)
		}
	})
	t.Run("test object left", func(t *testing.T) {
		got, _ := run(t, []testsupport.Rule{
			{Cmd: "lsjson", Exit: 0, Stdout: "[]"}, {Cmd: "copyto", Exit: 0},
			{Cmd: "deletefile", Exit: 1, Stderr: "googleapi: Error 403: Forbidden"},
		}, nil)
		if got.State != setup.CheckWarn {
			t.Errorf("gcs = %s %q", got.State, got.Message)
		}
	})
	t.Run("rclone missing", func(t *testing.T) {
		got, _ := run(t, okGCSRules(), func(r *chkRig) { r.d.Probe.RcloneExe = filepath.Join(r.base, "no-rclone.exe") })
		if got.State != setup.CheckFail || !strings.Contains(got.Message, "could not start the copy tool") {
			t.Errorf("gcs = %s %q", got.State, got.Message)
		}
	})
	// M1: the cloud test goes out through network.proxy.
	t.Run("proxy reaches rclone", func(t *testing.T) {
		for _, proxy := range []string{"http://127.0.0.1:3128", ""} {
			_, calls := run(t, okGCSRules(), func(r *chkRig) { r.in.Cfg.Network.Proxy = proxy })
			seen := false
			for _, c := range testsupport.Calls(t, calls) {
				for _, n := range c.EnvNames {
					if n == "HTTPS_PROXY" {
						seen = true
					}
				}
			}
			if seen != (proxy != "") {
				t.Errorf("proxy %q: HTTPS_PROXY in the rclone environment = %v", proxy, seen)
			}
		}
	})
}

// The setup cloud canary (RunGCSProbe) uses the proxy, and the install passes it (M1 gap).
func TestI2_InstallCanaryUsesProxy(t *testing.T) {
	g, exe, calls, scratch := newGCSFixture(t, validGCSKey, okGCSRules())
	setup.RunGCSProbe(context.Background(), setup.ProbeDeps{RcloneExe: exe, Log: discardLog, Proxy: "http://127.0.0.1:3128"}, g, scratch)
	found := false
	for _, c := range testsupport.Calls(t, calls) {
		for _, n := range c.EnvNames {
			found = found || n == "HTTPS_PROXY"
		}
	}
	if !found {
		t.Error("RunGCSProbe ran rclone without the proxy")
	}

	f := newInstallFixture(t)
	var got setup.ProbeDeps
	capture := func(_ context.Context, pd setup.ProbeDeps, _ setup.ProbeInput) setup.ProbeReport {
		got = pd
		return setup.ProbeReport{Report: "cloud probe ok\n"}
	}
	a := f.minimalAnswers()
	a.Proxy = "http://10.1.2.3:3128"
	if res := f.install(t, a, capture); res.Exit != 0 {
		t.Fatalf("install exit %d:\n%s", res.Exit, res.Report)
	}
	if got.Proxy != "http://10.1.2.3:3128" {
		t.Errorf("install gave the probes proxy %q", got.Proxy)
	}
}

// treeHash is one hash of every path, mode and byte under dir.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			lines = append(lines, "D "+rel)
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("F %s %x", rel, sha256.Sum256(b)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(lines, "\n"))))
}

// "Writes nothing": whatever the groups find, the files of the machine are the same afterwards: the data root,
// the source folder, the NAS share (the test file is written and removed again), the answers and the key file.
func TestI2_WritesNothing(t *testing.T) {
	r := newChkRig(t)
	root := filepath.Join(r.base, "root")
	if err := os.MkdirAll(filepath.Join(root, "logs"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"config.toml": "schema_version = 1\n", "aam.db": "db", "secrets.dpapi": "sec", "answers.json": `{"firm_name":"x"}`,
		"key.json": validGCSKey,
	} {
		if err := os.WriteFile(filepath.Join(r.base, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, exe, _, _ := newGCSFixture(t, validGCSKey, okGCSRules())
	r.d.Probe.RcloneExe = exe
	r.fw.ScriptDial(testNASDial, true, false, false, true) // reach checks, then the wake group sees it down
	scratchRemoved := false
	r.d.Scratch = func() (string, func(), error) {
		d, err := os.MkdirTemp("", "aam-i2-scratch-*")
		return d, func() { scratchRemoved = os.RemoveAll(d) == nil }, err
	}

	before := treeHash(t, r.base)
	for _, allow := range []bool{false, true} {
		r.in.AllowShutdown = allow
		r.fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
		rows := r.run(setup.CheckGroups...)
		if len(rows) == 0 {
			t.Fatal("no lines")
		}
		if after := treeHash(t, r.base); after != before {
			t.Fatalf("the file tree changed (allow shutdown %v)", allow)
		}
	}
	if !scratchRemoved {
		t.Error("the cloud test left its scratch folder")
	}
	if len(r.fw.Calls("WNet")) == 0 {
		t.Error("the NAS group did not run")
	}
}

func TestI2_CheckInputFromAnswers(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key.json")
	if err := os.WriteFile(key, []byte(validGCSKey), 0o600); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "Data")
	_ = os.MkdirAll(src, 0o750)
	raw := fmt.Sprintf(`{"firm_name":"F","source_path":%q,"cloud_bucket":"b","gcs_key_file":%q,"smtp_username":"u@example.test","smtp_password":"abcdefghijklmnop","alerts":["a@example.test"],"proxy":"http://10.0.0.1:3128"}`,
		src, key)
	answers := filepath.Join(dir, "answers.json")
	if err := os.WriteFile(answers, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	stored := func(name string) (string, error) { return "stored-" + name, nil }
	before := treeHash(t, dir)
	in, err := setup.CheckInputFromAnswers([]byte(raw), filepath.Join(dir, "config.toml"), stored)
	if err != nil {
		t.Fatal(err)
	}
	if after := treeHash(t, dir); after != before {
		t.Error("reading the answers changed a file (the answers file is shredded by the install, not by a check)")
	}
	if in.Cfg.Source.Path != src || in.Cfg.Network.Proxy != "http://10.0.0.1:3128" || in.Upgrade {
		t.Errorf("effective config / upgrade flag wrong: %+v upgrade=%v", in.Cfg.Source, in.Upgrade)
	}
	if in.Secrets.SMTPPassword != "abcdefghijklmnop" || in.Secrets.GCSKeyJSON != validGCSKey || in.Secrets.NASPassword != "stored-nas_password" {
		t.Errorf("secrets: answers win, stored fill the gaps: %+v", in.Secrets)
	}
	// a first install needs the three keys; an answers file with a typo is refused
	if _, err := setup.CheckInputFromAnswers([]byte(`{"proxy":"http://10.0.0.1:3128"}`), filepath.Join(dir, "config.toml"), nil); err == nil {
		t.Error("a first-install answers file without firm, source and bucket was accepted")
	}
	if _, err := setup.CheckInputFromAnswers([]byte(`{"smtp_pasword":"x"}`), filepath.Join(dir, "config.toml"), nil); err == nil {
		t.Error("an unknown key was accepted")
	}
}

// The port line says in plain words that another program uses the port. The Go listen error is for
// programmers and must not reach the person.
func TestI2_PortUsedHasNoGoError(t *testing.T) {
	r := newChkRig(t)
	r.d.ListenFree = func(int) (bool, error) {
		return false, errors.New("listen tcp :8443: bind: Only one usage of each socket address is normally permitted.")
	}
	got := lineOf(t, r.run(setup.GroupPreinstall), "port")
	if got.State != setup.CheckFail || !strings.Contains(got.Message, "is used by another program") {
		t.Fatalf("port = %s %q", got.State, got.Message)
	}
	if strings.Contains(got.Message, "listen tcp") || strings.Contains(got.Message, "bind") || strings.Contains(got.Message, "socket") {
		t.Errorf("the Go listen error reached the person: %q", got.Message)
	}
}
