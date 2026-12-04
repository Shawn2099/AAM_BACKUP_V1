package setup_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

// nasAnswers is a complete answers set with a NAS, as the lab harness writes it.
func nasAnswers(src string) setup.Answers {
	return setup.Answers{
		FirmName:               "Lab Firm",
		AdminPassword:          testAdminPW,
		SourceMode:             "whole_drive",
		SourcePath:             src,
		CloudBucket:            "aam-lab",
		SMTPHost:               "127.0.0.1",
		SMTPPort:               18600,
		SMTPUsername:           "office@lab.invalid",
		Alerts:                 []string{"partner@lab.invalid"},
		SMTPPassword:           "abcdefghijklmnop",
		NASPath:                `\\192.0.2.10\aam_sim_L00_nas\main`,
		NASUsername:            "aam_sim_nas_L00",
		NASPassword:            "nas-pass-1",
		NASSchedule:            "daily 02:00",
		NASMaxHours:            5,
		NASWakeMAC:             "02:aa:51:00:00:0a",
		NASWakeBroadcast:       "192.0.2.255",
		NASShutdownAfterBackup: true,
	}
}

// pureEnv is a validation environment with no local names or addresses and every path present.
func pureEnv() config.Env {
	return config.Env{
		PathExists: func(string) (bool, error) { return true, nil },
		LocalNames: func() []string { return []string{"localhost"} },
		LocalIPs:   func() []net.IP { return nil },
	}
}

func TestAnswersNASToConfig(t *testing.T) {
	a := nasAnswers(t.TempDir())
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg := a.ToConfig()
	if cfg.NAS == nil {
		t.Fatal("no [nas] table")
	}
	n := cfg.NAS
	if n.Path != a.NASPath || n.Username != a.NASUsername || n.Schedule != "daily 02:00" || n.MaxHours != 5 ||
		!n.WOL.Enabled || n.WOL.MAC != a.NASWakeMAC || n.WOL.Broadcast != a.NASWakeBroadcast || !n.ShutdownAfterBackup ||
		n.VersionsRetentionDays != 90 {
		t.Fatalf("nas = %+v", *n)
	}
	for _, p := range config.Validate(&cfg, pureEnv()) {
		if p.Severity == config.SevError {
			t.Errorf("config error: %s: %s", p.Key, p.Msg)
		}
	}
	// The password never reaches config.toml.
	b, _ := json.Marshal(cfg)
	if strings.Contains(string(b), a.NASPassword) {
		t.Fatal("NAS password in the config")
	}
}

func TestAnswersNoNAS(t *testing.T) {
	a := nasAnswers(t.TempDir())
	a.NASPath, a.NASUsername, a.NASPassword, a.NASSchedule, a.NASMaxHours = "", "", "", "", 0
	a.NASWakeMAC, a.NASWakeBroadcast, a.NASShutdownAfterBackup = "", "", false
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg := a.ToConfig(); cfg.NAS != nil {
		t.Fatalf("NAS without nas_path: %+v", *cfg.NAS)
	}
}

// TestAnswersNASDefaultsMatchConfig: a NAS with only a path gets the same defaults as a [nas] table with only
// a path in config.toml.
func TestAnswersNASDefaultsMatchConfig(t *testing.T) {
	a := nasAnswers(t.TempDir())
	a.NASSchedule, a.NASMaxHours, a.NASWakeMAC, a.NASWakeBroadcast, a.NASShutdownAfterBackup = "", 0, "", "", false
	got := a.ToConfig().NAS

	p := filepath.Join(t.TempDir(), "config.toml")
	body := "schema_version = 1\nfirm_name = 'x'\n[source]\nmode = 'whole_drive'\npath = 'D:\\x'\n" +
		"[cloud]\nbucket = 'b'\n[notifications]\nsmtp_username = 'a@lab.invalid'\nsender = 'a@lab.invalid'\n" +
		"[nas]\npath = '" + a.NASPath + "'\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	want := cfg.NAS
	if want == nil || got.Schedule != want.Schedule || got.MaxHours != want.MaxHours ||
		got.VersionsRetentionDays != want.VersionsRetentionDays || got.WOL != want.WOL || got.ShutdownAfterBackup != want.ShutdownAfterBackup {
		t.Fatalf("answers defaults %+v, config defaults %+v", got, want)
	}
}

func TestAnswersNASValidateRefuses(t *testing.T) {
	src := t.TempDir()
	cases := map[string]func(*setup.Answers){
		"nas fields without path": func(a *setup.Answers) { a.NASPath = "" },
		"path not UNC":            func(a *setup.Answers) { a.NASPath = `D:\nas` },
		"max hours 24":            func(a *setup.Answers) { a.NASMaxHours = 24 },
		"max hours negative":      func(a *setup.Answers) { a.NASMaxHours = -1 },
		"mac without broadcast":   func(a *setup.Answers) { a.NASWakeBroadcast = "" },
		"broadcast without mac":   func(a *setup.Answers) { a.NASWakeMAC = "" },
		"password without user":   func(a *setup.Answers) { a.NASUsername = "" },
		"no firm":                 func(a *setup.Answers) { a.FirmName = " " },
		"retention 6":             func(a *setup.Answers) { a.NASRetentionDays = 6 },
		"retention 3651":          func(a *setup.Answers) { a.NASRetentionDays = 3651 },
		"retention negative":      func(a *setup.Answers) { a.NASRetentionDays = -1 },
		"cloud hours 24":          func(a *setup.Answers) { a.CloudMaxHours = 24 },
		"cloud hours negative":    func(a *setup.Answers) { a.CloudMaxHours = -1 },
	}
	for name, mut := range cases {
		a := nasAnswers(src)
		mut(&a)
		if err := a.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestReadAnswersNASAndSecrets(t *testing.T) {
	dir := t.TempDir()
	a := nasAnswers(dir)
	b, _ := json.Marshal(a)
	p := filepath.Join(dir, "answers.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := setup.ReadAnswers(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.NASPath != a.NASPath || got.NASPassword != a.NASPassword || got.NASWakeMAC != a.NASWakeMAC {
		t.Fatalf("read back %+v", got)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("answers file not removed")
	}

	st := secrets.Open(filepath.Join(dir, "secrets.dpapi"), fakeCipher{})
	if err := st.Create(); err != nil {
		t.Fatal(err)
	}
	if err := got.ApplySecrets(st); err != nil {
		t.Fatal(err)
	}
	v, err := st.Get(secrets.NameNASPassword)
	if err != nil || v != a.NASPassword {
		t.Fatalf("nas password stored = %q, %v", v, err)
	}

	// A bad NAS answer is refused at read.
	a.NASMaxHours = 30
	b, _ = json.Marshal(a)
	_ = os.WriteFile(p, b, 0o600)
	if _, err := setup.ReadAnswers(p); err == nil {
		t.Fatal("nas_max_hours 30 accepted")
	}
}

// TestInstallWithNASAnswers: an answers file sets up the NAS leg: [nas] in config.toml and the NAS password
// in the secrets store.
func TestInstallWithNASAnswers(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	src := filepath.Join(base, "Data")
	_ = os.MkdirAll(src, 0o750)
	a := nasAnswers(src)
	b, _ := json.Marshal(a)
	ansPath := filepath.Join(base, "answers.json")
	_ = os.WriteFile(ansPath, b, 0o600)
	fw := &fakeWin{elevated: true, users: map[string]bool{}, svcState: winsys.StateStopped}
	sec := secrets.Open(p.Secrets(), fakeCipher{})
	res := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec, Probes: okProbes}, setup.Options{AnswersPath: ansPath})
	if res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	cfg, err := config.Load(p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NAS == nil || cfg.NAS.Path != a.NASPath || !cfg.NAS.WOL.Enabled || !cfg.NAS.ShutdownAfterBackup {
		t.Fatalf("config nas = %+v", cfg.NAS)
	}
	if v, err := sec.Get(secrets.NameNASPassword); err != nil || v != a.NASPassword {
		t.Fatalf("nas password = %q, %v", v, err)
	}
}

// TestAnswersCloudHoursAndRetention: the new keys reach config; left at zero they leave config's defaults.
func TestAnswersCloudHoursAndRetention(t *testing.T) {
	a := nasAnswers(t.TempDir())
	a.CloudMaxHours, a.NASRetentionDays = 3, 30
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg := a.ToConfig()
	if cfg.Cloud.MaxHours != 3 || cfg.NAS.VersionsRetentionDays != 30 {
		t.Fatalf("cloud hours %d, retention %d", cfg.Cloud.MaxHours, cfg.NAS.VersionsRetentionDays)
	}
	a.CloudMaxHours, a.NASRetentionDays = 0, 0
	cfg = a.ToConfig()
	if cfg.Cloud.MaxHours != config.Default().Cloud.MaxHours || cfg.NAS.VersionsRetentionDays != config.DefaultNAS().VersionsRetentionDays {
		t.Fatalf("defaults not kept: %d, %d", cfg.Cloud.MaxHours, cfg.NAS.VersionsRetentionDays)
	}
	// nas_retention_days without a NAS is refused like every nas_* key.
	b := setup.Answers{FirmName: "x", SourcePath: `D:\x`, CloudBucket: "b", NASRetentionDays: 30}
	if err := b.Validate(); err == nil {
		t.Fatal("nas_retention_days without nas_path accepted")
	}
}

// P213: answers without source_mode mean year folders.
func TestAnswersSourceModeDefaultsToFY(t *testing.T) {
	a := setup.Answers{FirmName: "x", SourcePath: `D:\x`, CloudBucket: "b"}
	if got := a.ToConfig().Source.Mode; got != "fy" {
		t.Fatalf("source mode = %q, want fy", got)
	}
	a.SourceMode = "whole_drive"
	if got := a.ToConfig().Source.Mode; got != "whole_drive" {
		t.Fatalf("explicit source mode = %q, want whole_drive", got)
	}
}
