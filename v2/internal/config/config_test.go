package config_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"aam/internal/config"
)

const minWholeDriveTOML = `
schema_version = 1
firm_name = "Test Firm"

[source]
mode = "whole_drive"
path = 'E:\Data'

[cloud]
bucket = "aam-v2-test-bucket"

[notifications]
smtp_username = "bot@example.in"
sender = "bot@example.in"
alerts = ["admin@example.in"]
`

const fullConfigTOML = `
schema_version = 1
firm_name = "Acme & Co"

[source]
mode = "fy"
path = 'D:\Clients'

[fy]
overlap_activate_on = "12-15"
old_year_deadline = "05-15"

[cloud]
bucket = "acme-backups-01"
prefix = "firm/data"
schedule = "daily 19:30"
max_hours = 8
bwlimit = "4M"
seed_bwlimit = "08:00,2M 20:00,off"

[nas]
path = '\\nas01\backups\aam'
username = 'NAS\svc'
schedule = "daily 02:00"
max_hours = 5
bwlimit = "off"
versions_retention_days = 120
shutdown_after_backup = true

[nas.wol]
enabled = true
mac = "00:11:22:33:44:55"
broadcast = "192.168.1.255"

[guards]
max_delete_files = 1000
max_delete_percent = 12.5
min_delete_floor_files = 30

[rclone]
no_output_minutes = 60

[jobs]
weekly_audit = "weekly sun 06:00"
audit_max_hours = 10
weekly_report = false
monthly_report = true

[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "bot@acme.in"
sender = "bot@acme.in"
alerts = ["a@acme.in"]
reports = ["r@acme.in"]
healthcheck_url = "https://hc-ping.com/1234"

[dashboard]
listen = "127.0.0.1:8443"
public_url = "https://backup.acme.in"
`

func writeTempConfig(t *testing.T, content []byte) string {
	t.Helper()
	p := t.TempDir() + "/config.toml"
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return p
}

// TestCFG001_MinimalWholeDrive verifies minimal valid whole_drive cloud-only config and defaults.
func TestCFG001_MinimalWholeDrive(t *testing.T) {
	p := writeTempConfig(t, []byte(minWholeDriveTOML))
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Cloud.Schedule != "daily 23:00" {
		t.Errorf("Cloud.Schedule = %q, want daily 23:00", cfg.Cloud.Schedule)
	}
	if cfg.Cloud.MaxHours != 7 {
		t.Errorf("Cloud.MaxHours = %d, want 7", cfg.Cloud.MaxHours)
	}
	if cfg.Notifications.SMTPPort != 587 {
		t.Errorf("SMTPPort = %d, want 587", cfg.Notifications.SMTPPort)
	}
	if cfg.Dashboard.Listen != "0.0.0.0:8443" {
		t.Errorf("Dashboard.Listen = %q, want 0.0.0.0:8443", cfg.Dashboard.Listen)
	}
	if cfg.Guards.MaxDeletePercent != 1000 {
		t.Errorf("MaxDeletePercent = %d, want 1000", cfg.Guards.MaxDeletePercent)
	}
	if cfg.Rclone.NoOutputMinutes != 45 {
		t.Errorf("NoOutputMinutes = %d, want 45", cfg.Rclone.NoOutputMinutes)
	}
}

// TestCFG002_FullConfig verifies all fields load from a full config.toml.
func TestCFG002_FullConfig(t *testing.T) {
	p := writeTempConfig(t, []byte(fullConfigTOML))
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.FirmName != "Acme & Co" || cfg.Source.Mode != "fy" || cfg.NAS == nil {
		t.Fatalf("unexpected loaded top-level fields: %+v", cfg)
	}
	if cfg.FY.OverlapActivateOn.String() != "12-15" || cfg.FY.OldYearDeadline.String() != "05-15" {
		t.Errorf("FY dates = %s / %s", cfg.FY.OverlapActivateOn, cfg.FY.OldYearDeadline)
	}
	if cfg.Guards.MaxDeletePercent != 1250 {
		t.Errorf("MaxDeletePercent = %d, want 1250", cfg.Guards.MaxDeletePercent)
	}
	if !cfg.NAS.WOL.Enabled || cfg.NAS.WOL.MAC != "00:11:22:33:44:55" {
		t.Errorf("NAS.WOL = %+v", cfg.NAS.WOL)
	}
}

// TestCFG003_CFG004_UnknownKeys verifies unknown keys report key and line number.
func TestCFG003_CFG004_UnknownKeys(t *testing.T) {
	tomlText := `schema_version = 1
firm_name = "Test"
[source]
mode = "whole_drive"
path = 'E:\Data'
[cloud]
buckt = "x"
bucket = "abc"
[notifications]
smtp_username = "a@b.in"
sender = "a@b.in"
unknown_two = "y"
`
	p := writeTempConfig(t, []byte(tomlText))
	_, err := config.Load(p)
	var inv *config.Invalid
	if !errors.As(err, &inv) {
		t.Fatalf("expected *config.Invalid, got %T (%v)", err, err)
	}
	if len(inv.Problems) != 2 {
		t.Fatalf("got %d problems, want 2: %+v", len(inv.Problems), inv.Problems)
	}
	if inv.Problems[0].Code != "unknown_key" || inv.Problems[0].Key != "cloud.buckt" || inv.Problems[0].Line != 7 {
		t.Errorf("problem[0] = %+v, want unknown_key cloud.buckt line 7", inv.Problems[0])
	}
	if inv.Problems[1].Code != "unknown_key" || inv.Problems[1].Key != "notifications.unknown_two" || inv.Problems[1].Line != 12 {
		t.Errorf("problem[1] = %+v, want unknown_key notifications.unknown_two line 12", inv.Problems[1])
	}
}

// TestCFG005_SecretKeysInConfig verifies all 6 secret key names are flagged and ordered first.
func TestCFG005_SecretKeysInConfig(t *testing.T) {
	secretNames := []string{"password", "smtp_password", "nas_password", "gcs_key", "gcs_key_json", "session_key"}
	for _, name := range secretNames {
		tomlText := `schema_version = 1
firm_name = "Test"
[source]
mode = "whole_drive"
path = 'E:\Data'
[cloud]
buckt = "x"
bucket = "abc"
[notifications]
smtp_username = "a@b.in"
sender = "a@b.in"
` + name + ` = "secret"
`
		p := writeTempConfig(t, []byte(tomlText))
		_, err := config.Load(p)
		var inv *config.Invalid
		if !errors.As(err, &inv) || len(inv.Problems) < 2 {
			t.Fatalf("secret %s: expected >=2 problems, got %v", name, err)
		}
		first := inv.Problems[0]
		if first.Code != "secret_in_config" {
			t.Errorf("secret %s: first problem code = %q, want secret_in_config", name, first.Code)
		}
		if !strings.Contains(first.Msg, config.ErrSecretInConfig.Error()) {
			t.Errorf("secret %s: msg %q missing ErrSecretInConfig text", name, first.Msg)
		}
	}
}

// TestCFG006_TypeMismatch verifies type mismatch reports Code "type" with Key and Line.
func TestCFG006_TypeMismatch(t *testing.T) {
	tomlText := strings.ReplaceAll(minWholeDriveTOML, `bucket = "aam-v2-test-bucket"`, "bucket = \"aam-v2-test-bucket\"\nmax_hours = \"6\"")
	p := writeTempConfig(t, []byte(tomlText))
	_, err := config.Load(p)
	var inv *config.Invalid
	if !errors.As(err, &inv) || len(inv.Problems) == 0 {
		t.Fatalf("expected *config.Invalid, got %v", err)
	}
	if inv.Problems[0].Code != "type" || inv.Problems[0].Key != "cloud.max_hours" || inv.Problems[0].Line == 0 {
		t.Errorf("got %+v, want Code=type Key=cloud.max_hours Line>0", inv.Problems[0])
	}
}

// TestCFG007_SyntaxError verifies unclosed string reports Code "syntax" with Line.
func TestCFG007_SyntaxError(t *testing.T) {
	tomlText := `schema_version = 1
firm_name = "unclosed
`
	p := writeTempConfig(t, []byte(tomlText))
	_, err := config.Load(p)
	var inv *config.Invalid
	if !errors.As(err, &inv) || len(inv.Problems) == 0 {
		t.Fatalf("expected *config.Invalid, got %v", err)
	}
	if inv.Problems[0].Code != "syntax" || inv.Problems[0].Line == 0 {
		t.Errorf("got %+v, want Code=syntax Line>0", inv.Problems[0])
	}
}

// TestCFG008_CFG009_BOMAndUTF16 verifies UTF-8 BOM is accepted and UTF-16 BOM is rejected.
func TestCFG008_CFG009_BOMAndUTF16(t *testing.T) {
	utf8BOM := append([]byte{0xEF, 0xBB, 0xBF}, []byte(minWholeDriveTOML)...)
	p := writeTempConfig(t, utf8BOM)
	if _, err := config.Load(p); err != nil {
		t.Fatalf("UTF-8 BOM Load() failed: %v", err)
	}

	for _, bom := range [][]byte{{0xFF, 0xFE, 'a', 0}, {0xFE, 0xFF, 0, 'a'}} {
		p16 := writeTempConfig(t, bom)
		_, err := config.Load(p16)
		var inv *config.Invalid
		if !errors.As(err, &inv) || len(inv.Problems) == 0 || inv.Problems[0].Code != "syntax" || !strings.Contains(inv.Problems[0].Msg, "UTF-8") {
			t.Errorf("UTF-16 BOM got err=%v, want syntax UTF-8 error", err)
		}
	}
}

// P213: source.mode is optional and defaults to year folders.
func TestSourceModeDefaultsToFY(t *testing.T) {
	p := writeTempConfig(t, []byte(strings.Replace(minWholeDriveTOML, "mode = \"whole_drive\"\n", "", 1)))
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.Source.Mode != "fy" {
		t.Fatalf("source.mode = %q, want fy", cfg.Source.Mode)
	}
	if got := config.Default().Source.Mode; got != "fy" {
		t.Fatalf("Default source.mode = %q, want fy", got)
	}
}

// TestCFG010_RequiredKeys verifies missing required keys report Code "required".
func TestCFG010_RequiredKeys(t *testing.T) {
	// Empty file misses all 7 required keys.
	p := writeTempConfig(t, []byte(""))
	_, err := config.Load(p)
	var inv *config.Invalid
	if !errors.As(err, &inv) {
		t.Fatalf("expected *config.Invalid, got %v", err)
	}
	gotKeys := map[string]bool{}
	for _, prob := range inv.Problems {
		if prob.Code == "required" {
			gotKeys[prob.Key] = true
		}
	}
	for _, req := range []string{
		"schema_version", "firm_name", "source.path",
		"cloud.bucket", "notifications.smtp_username", "notifications.sender",
	} {
		if !gotKeys[req] {
			t.Errorf("missing required problem for %q", req)
		}
	}
}

// TestCFG012_NASAbsent verifies NAS is nil when [nas] is absent.
func TestCFG012_NASAbsent(t *testing.T) {
	p := writeTempConfig(t, []byte(minWholeDriveTOML))
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.NAS != nil {
		t.Fatalf("NAS = %+v, want nil", cfg.NAS)
	}
}

func validWholeDriveCfg(t *testing.T) *config.Config {
	t.Helper()
	p := writeTempConfig(t, []byte(minWholeDriveTOML))
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	return cfg
}

// TestCFG016_017_018_Bounds verifies schema_version, firm_name, and cloud.max_hours bounds.
func TestCFG016_017_018_Bounds(t *testing.T) {
	env := config.Env{PathExists: func(string) (bool, error) { return true, nil }}

	for _, sv := range []struct {
		v  int
		ok bool
	}{{0, false}, {1, true}, {2, false}} {
		c := validWholeDriveCfg(t)
		c.SchemaVersion = sv.v
		probs := config.Validate(c, env)
		if (len(probs) == 0) != sv.ok {
			t.Errorf("schema_version=%d probs=%+v, want ok=%v", sv.v, probs, sv.ok)
		}
	}

	for _, fn := range []struct {
		v  string
		ok bool
	}{
		{"", false},
		{"a", true},
		{strings.Repeat("अ", 80), true},
		{strings.Repeat("अ", 81), false},
		{"ab\tcd", false},
	} {
		c := validWholeDriveCfg(t)
		c.FirmName = fn.v
		probs := config.Validate(c, env)
		if (len(probs) == 0) != fn.ok {
			t.Errorf("firm_name len=%d probs=%+v, want ok=%v", len([]rune(fn.v)), probs, fn.ok)
		}
	}

	for _, mh := range []struct {
		v  int
		ok bool
	}{{0, false}, {1, true}, {23, true}, {24, false}} {
		c := validWholeDriveCfg(t)
		c.Cloud.MaxHours = mh.v
		probs := config.Validate(c, env)
		hasErr := false
		for _, p := range probs {
			if p.Severity == config.SevError {
				hasErr = true
			}
		}
		if !hasErr != mh.ok {
			t.Errorf("cloud.max_hours=%d probs=%+v, want ok=%v", mh.v, probs, mh.ok)
		}
	}
}

// TestCFG027_028_033_CloudAndSourceRules verifies bucket, prefix, and source.path rules.
func TestCFG027_028_033_CloudAndSourceRules(t *testing.T) {
	env := config.Env{PathExists: func(string) (bool, error) { return true, nil }}

	for _, b := range []struct {
		v  string
		ok bool
	}{
		{"ab", false},
		{"abc", true},
		{strings.Repeat("a", 63), true},
		{strings.Repeat("a", 64), false},
		{"Abc", false},
		{"-ab", false},
		{"ab-", false},
		{"a..b", false},
		{"192.168.1.1", false},
		{"a_b.c", true},
	} {
		c := validWholeDriveCfg(t)
		c.Cloud.Bucket = b.v
		probs := config.Validate(c, env)
		if (len(probs) == 0) != b.ok {
			t.Errorf("bucket=%q probs=%+v, want ok=%v", b.v, probs, b.ok)
		}
	}

	for _, p := range []struct {
		v  string
		ok bool
	}{
		{"", true},
		{strings.Repeat("a", 200), true},
		{strings.Repeat("a", 201), false},
		{"/a", false},
		{"a/", false},
		{"a/../b", false},
		{`a\b`, false},
		{"a/b", true},
	} {
		c := validWholeDriveCfg(t)
		c.Cloud.Prefix = p.v
		probs := config.Validate(c, env)
		if (len(probs) == 0) != p.ok {
			t.Errorf("prefix=%q probs=%+v, want ok=%v", p.v, probs, p.ok)
		}
	}

	for _, sp := range []struct {
		v  string
		ok bool
	}{
		{`E:\Data`, true},
		{`E:\`, true},
		{`\\srv\s`, false},
		{`E:/Data`, false},
		{`Data`, false},
		{`E:\Data\`, false},
		{`E:\a\..\b`, false},
	} {
		c := validWholeDriveCfg(t)
		c.Source.Path = sp.v
		probs := config.Validate(c, env)
		if (len(probs) == 0) != sp.ok {
			t.Errorf("source.path=%q probs=%+v, want ok=%v", sp.v, probs, sp.ok)
		}
	}
}

// TestCFG041_BWLimit verifies bwlimit rates and timetables.
func TestCFG041_BWLimit(t *testing.T) {
	env := config.Env{PathExists: func(string) (bool, error) { return true, nil }}
	for _, bw := range []struct {
		v  string
		ok bool
	}{
		{"", true},
		{"off", true},
		{"4M", true},
		{"1.5k", true},
		{"08:00,4M 20:00,off", true},
		{"20:00,off 08:00,4M", false},
		{"08:00,4X", false},
		{"8:00,4M", false},
		{"08:00,4M  20:00,off", false},
	} {
		c := validWholeDriveCfg(t)
		c.Cloud.BWLimit = bw.v
		probs := config.Validate(c, env)
		if (len(probs) == 0) != bw.ok {
			t.Errorf("bwlimit=%q probs=%+v, want ok=%v", bw.v, probs, bw.ok)
		}
	}
}

// TestCFG045_PathMissingWarning verifies PathExists false/error produces a warning, not an error.
func TestCFG045_PathMissingWarning(t *testing.T) {
	p := writeTempConfig(t, []byte(minWholeDriveTOML))
	for _, env := range []config.Env{
		{PathExists: func(string) (bool, error) { return false, nil }},
		{PathExists: func(string) (bool, error) { return false, errors.New("disk offline") }},
	} {
		_, warns, err := config.LoadAndValidate(p, env)
		if err != nil {
			t.Fatalf("LoadAndValidate returned error %v, want warning only", err)
		}
		if len(warns) != 1 || warns[0].Severity != config.SevWarning || warns[0].Code != "path_missing" {
			t.Errorf("warns = %+v, want 1 path_missing warning", warns)
		}
	}
}

// TestCFG048_ValidateReturnsAllProblems verifies Validate does not short-circuit.
func TestCFG048_ValidateReturnsAllProblems(t *testing.T) {
	c := validWholeDriveCfg(t)
	c.SchemaVersion = 2
	c.FirmName = ""
	c.Source.Mode = "bad"
	c.Cloud.Bucket = "X"
	c.Cloud.MaxHours = 99
	probs := config.Validate(c, config.Env{PathExists: func(string) (bool, error) { return true, nil }})
	if len(probs) < 5 {
		t.Fatalf("got %d problems, want >= 5 (no short-circuit): %+v", len(probs), probs)
	}
}
