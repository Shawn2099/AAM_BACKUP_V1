package setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/store"
	"aam/internal/winsys"
)

// 2.1 wave 2 I1: answers merge (B1, #60), unreadable config stops, firewall warning (B5), the new answers keys,
// the source_mode refusal (#19) and the root owner step (#55) in the install report.

// installRaw writes raw as the answers file and runs Install with win (f.fw when nil).
func (f *installFixture) installRaw(t *testing.T, win setup.WinOps, raw string) setup.Result {
	t.Helper()
	if win == nil {
		win = f.fw
	}
	ans := filepath.Join(f.base, "answers.json")
	if err := os.WriteFile(ans, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return setup.Install(context.Background(), setup.Deps{Win: win, Paths: f.p, Secrets: f.sec, Probes: okProbes, Now: fixedNow},
		setup.Options{AnswersPath: ans, Quiet: true})
}

func jsonOf(a setup.Answers) (string, error) {
	b, err := json.Marshal(a)
	return string(b), err
}

func fixedNow() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) }

func (f *installFixture) loadCfg(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *installFixture) firstInstall(t *testing.T) {
	t.Helper()
	if res := f.install(t, f.minimalAnswers(), okProbes); res.Exit != 0 {
		t.Fatalf("first install exit %d:\n%s", res.Exit, res.Report)
	}
}

func parse(t *testing.T, raw string) setup.Answers {
	t.Helper()
	a, err := setup.ParseAnswers([]byte(raw))
	if err != nil {
		t.Fatalf("ParseAnswers(%s): %v", raw, err)
	}
	return a
}

// baseConfig is an installed config with values a dashboard could have set.
func baseConfig() config.Config {
	c := config.Default()
	c.SchemaVersion = 1
	c.FirmName = "Firm"
	c.Source.Path = `D:\Data`
	c.Cloud.Bucket, c.Cloud.Prefix, c.Cloud.Schedule = "bucket", "office", "daily 22:00"
	c.Notifications.SMTPUsername, c.Notifications.Sender = "a@example.test", "a@example.test"
	c.Notifications.Alerts = []string{"ops@example.test"}
	c.Notifications.HealthcheckURL = "https://hc.example.test/ping/x"
	c.Network.Proxy = "http://proxy.example.test:3128"
	c.NightWindow.Start = "22:00"
	n := config.DefaultNAS()
	n.Path, n.Username, n.BWLimit, n.Schedule = `\\nas\share`, "nasuser", "8M", "daily 22:30"
	n.WOL = config.WOL{Enabled: true, MAC: "02:aa:51:00:00:0a", Broadcast: "192.0.2.255"}
	c.NAS = &n
	return c
}

// TestI1_ApplyTable: absent keeps, given sets, given empty clears where empty is a real value (B1).
func TestI1_ApplyTable(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want func(c *config.Config) // edits baseConfig into the expected result
		err  string
	}{
		{"empty file keeps everything", `{}`, func(*config.Config) {}, ""},
		{"empty values of required keys keep", `{"firm_name":"","source_path":"","cloud_bucket":"","smtp_host":"","smtp_port":0,"cloud_max_hours":0}`,
			func(*config.Config) {}, ""},
		{"one key", `{"dashboard_listen":"0.0.0.0:9443"}`, func(c *config.Config) { c.Dashboard.Listen = "0.0.0.0:9443" }, ""},
		{"prefix cleared", `{"cloud_prefix":""}`, func(c *config.Config) { c.Cloud.Prefix = "" }, ""},
		{"prefix null keeps", `{"cloud_prefix":null}`, func(*config.Config) {}, ""},
		{"healthcheck cleared", `{"healthcheck_url":""}`, func(c *config.Config) { c.Notifications.HealthcheckURL = "" }, ""},
		{"proxy cleared", `{"proxy":""}`, func(c *config.Config) { c.Network.Proxy = "" }, ""},
		{"proxy set", `{"proxy":"http://10.0.0.1:8080"}`, func(c *config.Config) { c.Network.Proxy = "http://10.0.0.1:8080" }, ""},
		{"window and nights", `{"window_start":"23:30","window_end":"07:00","time_limit_nights":5}`, func(c *config.Config) {
			c.NightWindow = config.WindowConfig{Start: "23:30", End: "07:00"}
			c.Notifications.TimeLimitNights = 5
		}, ""},
		{"backup times (P291)", `{"cloud_schedule":"daily 22:30","cloud_max_hours":8,"nas_schedule":"daily 22:00","nas_max_hours":2,"weekly_report":false,"monthly_report":false}`,
			func(c *config.Config) {
				c.Cloud.Schedule, c.Cloud.MaxHours = "daily 22:30", 8
				c.NAS.Schedule, c.NAS.MaxHours = "daily 22:00", 2
				c.Jobs.WeeklyReport, c.Jobs.MonthlyReport = false, false
			}, ""},
		{"reports null keeps", `{"weekly_report":null,"monthly_report":null}`, func(*config.Config) {}, ""},
		{"port 465 and own sender", `{"smtp_host":"mail.example.test","smtp_port":465,"sender":"backup@example.test"}`, func(c *config.Config) {
			c.Notifications.SMTPHost, c.Notifications.SMTPPort, c.Notifications.Sender = "mail.example.test", 465, "backup@example.test"
		}, ""},
		{"sender follows a new user", `{"smtp_username":"b@example.test"}`, func(c *config.Config) {
			c.Notifications.SMTPUsername, c.Notifications.Sender = "b@example.test", "b@example.test"
		}, ""},
		{"alerts replaced, reports cleared", `{"alerts":["x@example.test"],"reports":[]}`, func(c *config.Config) {
			c.Notifications.Alerts, c.Notifications.Reports = []string{"x@example.test"}, []string{}
		}, ""},
		{"source mode", `{"source_mode":"whole_drive"}`, func(c *config.Config) { c.Source.Mode = "whole_drive" }, ""},
		{"nas schedule keeps bwlimit", `{"nas_schedule":"daily 01:00"}`, func(c *config.Config) { c.NAS.Schedule = "daily 01:00" }, ""},
		{"nas removed", `{"nas_path":""}`, func(c *config.Config) { c.NAS = nil }, ""},
		{"nas user cleared", `{"nas_username":""}`, func(c *config.Config) { c.NAS.Username = "" }, ""},
		{"wake-up off", `{"nas_wake_mac":""}`, func(c *config.Config) { c.NAS.WOL = config.WOL{} }, ""},
		{"wake-up new broadcast", `{"nas_wake_broadcast":"192.0.2.127"}`, func(c *config.Config) { c.NAS.WOL.Broadcast = "192.0.2.127" }, ""},
		{"shutdown false given", `{"nas_shutdown_after_backup":false}`, func(*config.Config) {}, ""},
		{"nas removed but a nas value given", `{"nas_path":"","nas_schedule":"daily 01:00"}`, nil, "no NAS"},
		{"broadcast without mac", `{"nas_wake_mac":"","nas_wake_broadcast":"192.0.2.255"}`, nil, "give both nas_wake_mac and nas_wake_broadcast"},
		{"nas password without user", `{"nas_username":"","nas_password":"pw-123456"}`, nil, "nas_password needs nas_username"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := baseConfig()
			got, err := parse(t, tc.raw).Apply(base)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := baseConfig()
			tc.want(&want)
			if d := config.Diff(&want, &got); len(d) != 0 {
				t.Errorf("diff from want: %+v", d)
			}
			if !reflect.DeepEqual(base, baseConfig()) {
				t.Error("Apply changed its base")
			}
		})
	}
}

// oldToConfig is 2.0.3's ToConfig, the oracle of a first install: the same answers give the same config.
func oldToConfig(a setup.Answers) config.Config {
	cfg := config.Default()
	cfg.SchemaVersion = 1
	cfg.FirmName = a.FirmName
	if a.SourceMode != "" {
		cfg.Source.Mode = a.SourceMode
	}
	cfg.Source.Path = filepath.Clean(a.SourcePath)
	cfg.Cloud.Bucket = a.CloudBucket
	cfg.Cloud.Prefix = a.CloudPrefix
	if a.CloudSchedule != "" {
		cfg.Cloud.Schedule = a.CloudSchedule
	}
	if a.CloudMaxHours > 0 {
		cfg.Cloud.MaxHours = a.CloudMaxHours
	}
	if a.SMTPHost != "" {
		cfg.Notifications.SMTPHost = a.SMTPHost
	}
	if a.SMTPPort > 0 {
		cfg.Notifications.SMTPPort = a.SMTPPort
	}
	cfg.Notifications.SMTPUsername = a.SMTPUsername
	if a.Sender != "" {
		cfg.Notifications.Sender = a.Sender
	} else {
		cfg.Notifications.Sender = a.SMTPUsername
	}
	cfg.Notifications.Alerts = append([]string(nil), a.Alerts...)
	cfg.Notifications.Reports = append([]string(nil), a.Reports...)
	cfg.Notifications.HealthcheckURL = a.HealthcheckURL
	if a.DashboardListen != "" {
		cfg.Dashboard.Listen = a.DashboardListen
	}
	cfg.Dashboard.PublicURL = a.PublicURL
	if strings.TrimSpace(a.NASPath) != "" {
		n := config.DefaultNAS()
		n.Path = a.NASPath
		n.Username = a.NASUsername
		n.ShutdownAfterBackup = a.NASShutdownAfterBackup
		if a.NASSchedule != "" {
			n.Schedule = a.NASSchedule
		}
		if a.NASMaxHours > 0 {
			n.MaxHours = a.NASMaxHours
		}
		if a.NASRetentionDays > 0 {
			n.VersionsRetentionDays = a.NASRetentionDays
		}
		if a.NASWakeMAC != "" {
			n.WOL = config.WOL{Enabled: true, MAC: a.NASWakeMAC, Broadcast: a.NASWakeBroadcast}
		}
		cfg.NAS = &n
	}
	return cfg
}

// TestI1_FirstInstallSameAs203: on a first install (base = the defaults) the merge gives what 2.0.3 gave, for
// the wizard's JSON, the sample file and answers built in code; and the new keys at their defaults write no
// [window] or [network] table.
func TestI1_FirstInstallSameAs203(t *testing.T) {
	sample, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "answers.sample.json"))
	if err != nil {
		t.Fatal(err)
	}
	wizard := `{"firm_name":"F","source_mode":"fy","source_path":"E:\\Data\\","cloud_bucket":"b","gcs_key_file":"D:\\k.json",` +
		`"smtp_username":"a@example.test","smtp_password":"abcd efgh ijkl mnop","alerts":["a@example.test"],"admin_password":"pw-1234567890",` +
		`"nas_path":"\\\\nas\\share","nas_username":"u","nas_password":"p","nas_shutdown_after_backup":false}`
	for name, a := range map[string]setup.Answers{
		"sample": parse(t, string(sample)),
		"wizard": parse(t, wizard),
		"code":   nasAnswers(`D:\x`),
		"no nas": {FirmName: "x", SourcePath: `D:\x`, CloudBucket: "b", SMTPUsername: "a@example.test", Sender: "s@example.test"},
	} {
		want := oldToConfig(a)
		got, err := a.Apply(config.Default())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d := config.Diff(&want, &got); len(d) != 0 {
			t.Errorf("%s: first install differs from 2.0.3: %+v", name, d)
		}
		if got := a.ToConfig(); len(config.Diff(&want, &got)) != 0 {
			t.Errorf("%s: ToConfig differs from 2.0.3", name)
		}
	}

	f := newInstallFixture(t)
	f.firstInstall(t)
	body, err := os.ReadFile(f.p.Config())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"[window]", "[network]", "time_limit_nights"} {
		if strings.Contains(string(body), s) {
			t.Errorf("first install wrote %q with default values:\n%s", s, body)
		}
	}
}

// TestI1_RerunKeepsDashboardEdits is #60 LIFE-004 through the real Install: settings saved on the dashboard
// survive a re-run whose answers file holds one key; the change is in the report and in config_changes.
func TestI1_RerunKeepsDashboardEdits(t *testing.T) {
	f := newInstallFixture(t)
	f.firstInstall(t)
	ctx := context.Background()

	// A dashboard save (the web's own path is config.Save with actor web:admin).
	old := f.loadCfg(t)
	edited := *old
	edited.Cloud.Schedule = "daily 22:00"
	edited.Cloud.MaxHours = 5
	edited.NightWindow.Start = "22:00"
	edited.Notifications.Alerts = []string{"ops@example.test", "partner@example.test"}
	edited.Notifications.TimeLimitNights = 5
	if err := config.Save(ctx, f.p.Config(), old, &edited, "web:admin", nil, fixedNow()); err != nil {
		t.Fatal(err)
	}

	res := f.installRaw(t, nil, `{"dashboard_listen":"0.0.0.0:9443"}`)
	if res.Exit != 0 {
		t.Fatalf("re-run exit %d:\n%s", res.Exit, res.Report)
	}
	got := f.loadCfg(t)
	want := edited
	want.Dashboard.Listen = "0.0.0.0:9443"
	if d := config.Diff(&want, got); len(d) != 0 {
		t.Fatalf("re-run changed more than dashboard.listen: %+v", d)
	}
	if !strings.Contains(res.Report, `setting: changed (dashboard.listen: "0.0.0.0:8443" -> "0.0.0.0:9443")`) {
		t.Errorf("report lacks the changed key:\n%s", res.Report)
	}
	db := openTool(t, f.p)
	rows, err := db.ListConfigChanges(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Actor != "setup" || !strings.Contains(rows[0].DiffJSON, "dashboard.listen") || strings.Contains(rows[0].DiffJSON, "cloud.schedule") {
		t.Fatalf("config_changes = %+v, want one setup row with dashboard.listen", rows)
	}

	// The same file again changes nothing and records nothing.
	if res := f.installRaw(t, nil, `{"dashboard_listen":"0.0.0.0:9443"}`); res.Exit != 0 || strings.Contains(res.Report, "setting: changed") {
		t.Fatalf("unchanged re-run: exit %d\n%s", res.Exit, res.Report)
	}
	if rows, _ := db.ListConfigChanges(ctx, 10); len(rows) != 1 {
		t.Fatalf("unchanged re-run wrote a config_changes row: %d rows", len(rows))
	}
}

// TestI1_HealthcheckURLNotPrinted: the report shows that the healthcheck URL changed, never the URL.
func TestI1_HealthcheckURLNotPrinted(t *testing.T) {
	f := newInstallFixture(t)
	f.firstInstall(t)
	res := f.installRaw(t, nil, `{"healthcheck_url":"https://hc.example.test/ping/secret-token"}`)
	if res.Exit != 0 {
		t.Fatalf("exit %d:\n%s", res.Exit, res.Report)
	}
	if strings.Contains(res.Report, "secret-token") || !strings.Contains(res.Report, `notifications.healthcheck_url: "(empty)" -> "(set)"`) {
		t.Errorf("report:\n%s", res.Report)
	}
}

// TestI1_UnreadableConfigStops: a config.toml that does not load stops the install with nothing written; 2.0.3
// rewrote it from the defaults.
func TestI1_UnreadableConfigStops(t *testing.T) {
	f := newInstallFixture(t)
	f.firstInstall(t)
	damaged := []byte("schema_version = 1\nfirm_name = 'x'\n[source\n")
	if err := os.WriteFile(f.p.Config(), damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(f.p.Config() + ".bak")
	a := f.minimalAnswers()
	a.SMTPPassword = "qrstuvwxyzabcdef"
	res := f.install(t, a, okProbes)
	if res.Exit != 1 || !strings.Contains(res.Report, "config: failed (config.toml cannot be read") ||
		!strings.Contains(res.Report, "copy config.toml.bak over it") {
		t.Fatalf("exit %d, report:\n%s", res.Exit, res.Report)
	}
	if body, _ := os.ReadFile(f.p.Config()); string(body) != string(damaged) {
		t.Errorf("config.toml was rewritten:\n%s", body)
	}
	if _, err := os.Stat(f.p.Config() + ".bak"); !os.IsNotExist(err) {
		t.Errorf("a .bak was written: %v", err)
	}
	if v, err := f.sec.Get(secrets.NameSMTPPassword); err != nil || v != "abcdefghijklmnop" {
		t.Errorf("smtp password changed before the stop: %q %v", v, err)
	}
}

// netshFailWin fails the firewall rule (netsh exits 1).
type netshFailWin struct{ *fakeWin }

func (w netshFailWin) RunSystemTool(_ context.Context, name string, _ []string, _ time.Duration) winsys.ToolResult {
	if name == "netsh" {
		return winsys.ToolResult{Exit: 1, Stderr: "The requested operation requires elevation."}
	}
	return winsys.ToolResult{}
}

// TestI1_FirewallFailureWarns (B5, P197): the install goes on and ends with a warning.
func TestI1_FirewallFailureWarns(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.DashboardListen = "0.0.0.0:9443"
	b, _ := jsonOf(a)
	res := f.installRaw(t, netshFailWin{f.fw}, b)
	if res.Exit != 0 || !res.Warned {
		t.Fatalf("exit %d warned %v, want 0 and warned:\n%s", res.Exit, res.Warned, res.Report)
	}
	if !strings.Contains(res.Report, "firewall: warning (Setup could not make the firewall rule. Other computers can fail to open the dashboard. Add an inbound rule for TCP port 9443") {
		t.Errorf("report lacks the firewall warning:\n%s", res.Report)
	}
	if !strings.Contains(res.Report, "windows_objects: done") || f.fw.svcState != winsys.StateRunning {
		t.Errorf("install did not go on to the service:\n%s", res.Report)
	}
}

// ownerFailWin fails the #55 owner step (icacls /setowner).
type ownerFailWin struct{ *fakeWin }

func (w ownerFailWin) ApplyACL(_ context.Context, argvs [][]string) error {
	for _, a := range argvs {
		for _, s := range a {
			if s == "/setowner" {
				return errors.New("icacls exit 5: Access is denied.")
			}
		}
	}
	return nil
}

// TestI1_InstallRootOwnerStep (#55, S1's owed item): the install report carries the root_owner step; a failure
// is a warning with exit 0.
func TestI1_InstallRootOwnerStep(t *testing.T) {
	f := newInstallFixture(t)
	res := f.install(t, f.minimalAnswers(), okProbes)
	if res.Exit != 0 || res.Warned || !strings.Contains(res.Report, "root_owner: done ("+setup.RootOwnerNoteSet+")") {
		t.Fatalf("healthy: exit %d warned %v\n%s", res.Exit, res.Warned, res.Report)
	}
	b, _ := jsonOf(f.minimalAnswers())
	res = f.installRaw(t, ownerFailWin{f.fw}, b)
	if res.Exit != 0 || !res.Warned || !strings.Contains(res.Report, "root_owner: warning ("+setup.RootOwnerNoteFailed) {
		t.Fatalf("owner failure: exit %d warned %v\n%s", res.Exit, res.Warned, res.Report)
	}
}

// TestI1_ModeSwitchRefusalTable is the pure #19 rule of an answers re-run.
func TestI1_ModeSwitchRefusalTable(t *testing.T) {
	cases := []struct {
		name     string
		old, new string
		d        setup.DestLayout
		refused  bool
	}{
		{"no change", "fy", "fy", setup.DestLayout{Stored: "fy"}, false},
		{"stored other layout", "fy", "whole_drive", setup.DestLayout{Stored: "fy"}, true},
		{"stored other layout, reverse", "whole_drive", "fy", setup.DestLayout{Stored: "whole_drive"}, true},
		{"stored already the new layout", "fy", "whole_drive", setup.DestLayout{Stored: "whole_drive"}, false},
		{"none stored, used (2.0.3 upgrade)", "fy", "whole_drive", setup.DestLayout{Adopted: true}, true},
		{"none stored, never used", "fy", "whole_drive", setup.DestLayout{}, false},
		{"moved to a new place", "fy", "whole_drive", setup.DestLayout{Stored: "fy", Adopted: true, Moved: true}, false},
	}
	for _, tc := range cases {
		tc.d.Where = "the cloud storage b"
		err := setup.ModeSwitchRefusal(tc.old, tc.new, []setup.DestLayout{tc.d})
		if (err != nil) != tc.refused {
			t.Errorf("%s: err = %v, refused want %v", tc.name, err, tc.refused)
		}
		if err != nil && (!strings.Contains(err.Error(), "The cloud storage b has the other layout. AAM Backup did not change anything.") ||
			!strings.Contains(err.Error(), faults.CodeDST15)) {
			t.Errorf("%s: message %q", tc.name, err)
		}
	}
}

// TestI1_ModeSwitchRefusedThroughInstall: a re-run that switches the layout while the destination holds the
// other one is refused before anything is written; moving the destination in the same file is the way out.
func TestI1_ModeSwitchRefusedThroughInstall(t *testing.T) {
	f := newInstallFixture(t) // minimalAnswers: whole_drive
	f.firstInstall(t)
	ctx := context.Background()

	// Not used yet: nothing is stored and no marker is adopted, so the change is allowed (a wrong first answer).
	if res := f.installRaw(t, nil, `{"source_mode":"fy"}`); res.Exit != 0 {
		t.Fatalf("unused destination: exit %d\n%s", res.Exit, res.Report)
	}
	if res := f.installRaw(t, nil, `{"source_mode":"whole_drive"}`); res.Exit != 0 {
		t.Fatalf("back: exit %d\n%s", res.Exit, res.Report)
	}

	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: f.p.Root})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(tx *store.Tx) error { return tx.SetSetting(ctx, store.KeySourceMode("cloud"), "whole_drive") }); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	before, _ := os.ReadFile(f.p.Config())

	res := f.installRaw(t, nil, `{"source_mode":"fy"}`)
	if res.Exit != 1 || !strings.Contains(res.Report, "source_mode: failed (Someone changed the source layout from FY folders to the whole folder (or the reverse). The cloud storage aam-test has the other layout. AAM Backup did not change anything.") {
		t.Fatalf("exit %d, report:\n%s", res.Exit, res.Report)
	}
	if after, _ := os.ReadFile(f.p.Config()); string(after) != string(before) {
		t.Error("config.toml changed on a refused switch")
	}

	// The way out: a new, empty prefix in the same answers file.
	if res := f.installRaw(t, nil, `{"source_mode":"fy","cloud_prefix":"fy-layout"}`); res.Exit != 0 {
		t.Fatalf("switch with a new prefix: exit %d\n%s", res.Exit, res.Report)
	}
	if c := f.loadCfg(t); c.Source.Mode != "fy" || c.Cloud.Prefix != "fy-layout" {
		t.Fatalf("config after the way out: %+v %+v", c.Source, c.Cloud)
	}
}

// TestI1_OneKeyOnFirstInstallRefused: required keys stay required on a first install.
func TestI1_OneKeyOnFirstInstallRefused(t *testing.T) {
	f := newInstallFixture(t)
	res := f.installRaw(t, nil, `{"dashboard_listen":"0.0.0.0:9443","admin_password":"`+testAdminPW+`"}`)
	if res.Exit != 1 || !strings.Contains(res.Report, "answers missing required fields") {
		t.Fatalf("exit %d:\n%s", res.Exit, res.Report)
	}
	if _, err := os.Stat(f.p.Config()); !os.IsNotExist(err) {
		t.Errorf("config.toml written: %v", err)
	}
}

// TestI1_OneKeyRerunOnNASInstall: a one-key re-run probes the NAS with the merged config and the stored
// password, and keeps both dashboard logins.
func TestI1_OneKeyRerunOnNASInstall(t *testing.T) {
	f := newInstallFixture(t)
	a := nasAnswers(f.src)
	a.ViewerPassword = testViewerPW
	b, _ := jsonOf(a)
	if res := f.installRaw(t, nil, b); res.Exit != 0 {
		t.Fatalf("first install exit %d:\n%s", res.Exit, res.Report)
	}
	ctx := context.Background()
	db := openTool(t, f.p)
	admin, _, _ := db.GetSetting(ctx, store.KeyAdminHash)
	viewer, _, _ := db.GetSetting(ctx, store.KeyViewerHash)
	if admin == "" || viewer == "" {
		t.Fatal("first install stored no logins")
	}

	var got setup.ProbeInput
	capture := func(_ context.Context, _ setup.ProbeDeps, in setup.ProbeInput) setup.ProbeReport {
		got = in
		return setup.ProbeReport{Report: "cloud probe ok\n"}
	}
	ans := filepath.Join(f.base, "answers.json")
	if err := os.WriteFile(ans, []byte(`{"cloud_schedule":"daily 23:30"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res := setup.Install(ctx, setup.Deps{Win: f.fw, Paths: f.p, Secrets: f.sec, Probes: capture, Now: fixedNow},
		setup.Options{AnswersPath: ans, Quiet: true})
	if res.Exit != 0 {
		t.Fatalf("re-run exit %d:\n%s", res.Exit, res.Report)
	}
	if !got.NASEnabled || got.NASPath != a.NASPath || got.NASUser != a.NASUsername || got.NASPassword != a.NASPassword ||
		got.WoLMAC != a.NASWakeMAC || !got.ShutdownAfterBackup {
		t.Errorf("probe input %+v, want the installed NAS", got)
	}
	if v, _, _ := db.GetSetting(ctx, store.KeyAdminHash); v != admin {
		t.Error("admin login changed")
	}
	if v, _, _ := db.GetSetting(ctx, store.KeyViewerHash); v != viewer {
		t.Error("viewer login changed")
	}
	if c := f.loadCfg(t); c.NAS == nil || c.NAS.Schedule != a.NASSchedule || c.Cloud.Schedule != "daily 23:30" {
		t.Errorf("config after the re-run: %+v", c)
	}
}

// TestI1_NewKeysThroughInstall: the 2.1 keys of an answers file reach config.toml (K1 rules: port 465, a
// sender other than the user on a non-Gmail server, proxy, night window, time-limit nights).
func TestI1_NewKeysThroughInstall(t *testing.T) {
	f := newInstallFixture(t)
	f.firstInstall(t)
	res := f.installRaw(t, nil, `{"smtp_host":"mail.example.test","smtp_port":465,"smtp_username":"login-name",`+
		`"sender":"backup@example.test","proxy":"http://10.0.0.1:8080","window_start":"22:00","window_end":"07:00","time_limit_nights":5}`)
	if res.Exit != 0 {
		t.Fatalf("exit %d:\n%s", res.Exit, res.Report)
	}
	c := f.loadCfg(t)
	n := c.Notifications
	if n.SMTPHost != "mail.example.test" || n.SMTPPort != 465 || n.SMTPUsername != "login-name" || n.Sender != "backup@example.test" ||
		n.TimeLimitNights != 5 || c.Network.Proxy != "http://10.0.0.1:8080" || c.NightWindow != (config.WindowConfig{Start: "22:00", End: "07:00"}) {
		t.Fatalf("config: %+v %+v %+v", n, c.Network, c.NightWindow)
	}
	// Back to the defaults: Save drops the 2.1 keys, so 2.0.3 could load the file again.
	if res := f.installRaw(t, nil, `{"proxy":"","window_start":"23:00","window_end":"06:00","time_limit_nights":3}`); res.Exit != 0 {
		t.Fatalf("exit %d:\n%s", res.Exit, res.Report)
	}
	body, _ := os.ReadFile(f.p.Config())
	for _, s := range []string{"[window]", "[network]", "time_limit_nights"} {
		if strings.Contains(string(body), s) {
			t.Errorf("default value written: %q", s)
		}
	}
}

// TestI1_ModeSwitchAfter203Upgrade: an install upgraded from 2.0.3 has an adopted marker but no stored layout
// until its first good night; the switch is still refused there.
func TestI1_ModeSwitchAfter203Upgrade(t *testing.T) {
	f := newInstallFixture(t) // whole_drive
	f.firstInstall(t)
	ctx := context.Background()
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: f.p.Root})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(tx *store.Tx) error { return tx.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), "marker-1") }); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	res := f.installRaw(t, nil, `{"source_mode":"fy"}`)
	if res.Exit != 1 || !strings.Contains(res.Report, "source_mode: failed (Someone changed the source layout") ||
		!strings.Contains(res.Report, `Set source_mode to "whole_drive" again`) {
		t.Fatalf("exit %d:\n%s", res.Exit, res.Report)
	}
}

// TestP291_DefaultTimesChangeNothing: the wizard's Backup Times page writes a key only when its value is not the
// program's default, and an explicit default gives the same config as a missing key (a first install with the
// default values gives the same config.toml as before the page existed).
func TestP291_DefaultTimesChangeNothing(t *testing.T) {
	base := `{"firm_name":"F","source_path":"E:\\Data\\","cloud_bucket":"example-bucket","smtp_username":"a@example.test","alerts":["a@example.test"],` +
		`"nas_path":"\\\\nas\\share\\x"`
	plain := parse(t, base+`}`)
	explicit := parse(t, base+`,"cloud_schedule":"daily 23:00","cloud_max_hours":7,"nas_schedule":"daily 23:00","nas_max_hours":3,`+
		`"window_start":"23:00","window_end":"06:00","weekly_report":true,"monthly_report":true}`)
	want, err := plain.Apply(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	got, err := explicit.Apply(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if d := config.Diff(&want, &got); len(d) != 0 {
		t.Errorf("explicit defaults differ from missing keys: %+v", d)
	}
	if errs := config.Validate(&got, config.Env{}); len(errs) > 0 {
		for _, p := range errs {
			if p.Severity != config.SevWarning {
				t.Errorf("explicit defaults do not validate: %+v", p)
			}
		}
	}
}
