package config

// ---------------------------------------------------------------------------
// M5-C14 config tests: listen and public_url forms, the change diff, the risky and restart key
// classes, Effective, and the recorder form of Save (01 s3.2, s6.5, s6.7, s6.8; M5.md row C14).
// Covered here: CFG-026, 043, 049, 050, 051, 052, 054, 055, 056, 057, 058, 060, 061.
// CFG-212 (RotateSessionKey) lives in the secrets package: see secrets/secrets_c14_test.go.
// c14Save is the test name of the spec 01 s3.2 Save.
// ---------------------------------------------------------------------------

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// c14Save is the spec 01 s3.2 Save, called by the tests under this name.
func c14Save(ctx context.Context, path string, oldCfg, newCfg *Config, actor string, rec Recorder, now time.Time) error {
	return Save(ctx, path, oldCfg, newCfg, actor, rec, now)
}

// ---- fixtures and helpers ------------------------------------------------------------------------------

// c14MinTOML is a valid whole_drive config with cloud and mail only (the config tests' minimal file).
const c14MinTOML = `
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

// c14Load writes toml to a temp file and loads it with the production loader.
func c14Load(t *testing.T, toml string) *Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load of the fixture: %v", err)
	}
	return cfg
}

// c14Base is the minimal config with the values the diff tests set explicitly.
func c14Base(t *testing.T) *Config {
	t.Helper()
	cfg := c14Load(t, c14MinTOML)
	cfg.Cloud.MaxHours = 6
	cfg.Guards.MaxDeletePercent = 1000 // 10 %
	cfg.Jobs.WeeklyReport = false
	cfg.Notifications.Alerts = []string{"a@b.in"}
	cfg.FY.OverlapActivateOn = MMDD{Month: 12, Day: 31}
	cfg.NAS = nil
	// The fixture must be a valid config; otherwise a Save test would fail for the wrong reason.
	if errs := c14Errors(cfg); len(errs) != 0 {
		t.Fatalf("fixture is not valid: %+v", errs)
	}
	return cfg
}

// c14Find returns the change for key and whether it is listed.
func c14Find(ch []Change, key string) (Change, bool) {
	for _, c := range ch {
		if c.Key == key {
			return c, true
		}
	}
	return Change{}, false
}

// c14Rec is a fake Recorder. fail(n) decides the error of the n-th call (1-based); nil fail means no error.
type c14Rec struct {
	calls []ConfigChangeRecord
	fail  func(n int) error
}

func (r *c14Rec) RecordConfigChange(ctx context.Context, rc ConfigChangeRecord) error {
	r.calls = append(r.calls, rc)
	if r.fail != nil {
		return r.fail(len(r.calls))
	}
	return nil
}

// c14Errors returns the error-severity problems of Validate for cfg.
func c14Errors(cfg *Config) []Problem {
	var out []Problem
	for _, p := range Validate(cfg, DefaultEnv()) {
		if p.Severity == SevError {
			out = append(out, p)
		}
	}
	return out
}

// ---- CFG-026: dashboard.listen forms -------------------------------------------------------------------

// CFG-026: `:0` err, `:1` ok, `0.0.0.0:65535` ok, `:65536` err, `8443` err, `x:y` err.
func TestCFG026_DashboardListenForms(t *testing.T) {
	cases := []struct {
		listen string
		ok     bool
	}{
		{":0", false}, {":1", true}, {"0.0.0.0:65535", true}, {":65536", false}, {"8443", false}, {"x:y", false},
	}
	for _, tc := range cases {
		t.Run(tc.listen, func(t *testing.T) {
			cfg := c14Load(t, c14MinTOML)
			cfg.Dashboard.Listen = tc.listen
			hit := false
			for _, p := range c14Errors(cfg) {
				if p.Key == "dashboard.listen" {
					hit = true
				}
			}
			if !hit != tc.ok {
				t.Fatalf("dashboard.listen %q valid = %v, want %v", tc.listen, !hit, tc.ok)
			}
		})
	}
}

// ---- CFG-043: dashboard.public_url forms ----------------------------------------------------------------

// CFG-043: "" ok, `https://h:8443` ok, `https://h/x` err, `http://h` err.
func TestCFG043_PublicURLForms(t *testing.T) {
	cases := []struct {
		url string
		ok  bool
	}{
		{"", true}, {"https://h:8443", true}, {"https://h/x", false}, {"http://h", false},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			cfg := c14Load(t, c14MinTOML)
			cfg.Dashboard.PublicURL = tc.url
			hit := false
			for _, p := range c14Errors(cfg) {
				if p.Key == "dashboard.public_url" {
					hit = true
				}
			}
			if !hit != tc.ok {
				t.Fatalf("dashboard.public_url %q valid = %v, want %v", tc.url, !hit, tc.ok)
			}
		})
	}
}

// ---- CFG-049: Diff rendering ------------------------------------------------------------------------------

// CFG-049: int, percent 12.5, bool, list, MMDD, nas added, nas removed. Exact Old and New strings;
// `nas` absent -> present on add; on removal no nas.* line is listed.
func TestCFG049_DiffRendering(t *testing.T) {
	t.Run("scalar_and_list_values", func(t *testing.T) {
		oldCfg := c14Base(t)
		newCfg := c14Base(t)
		newCfg.Cloud.MaxHours = 7
		newCfg.Guards.MaxDeletePercent = 1250 // 12.5 %
		newCfg.Jobs.WeeklyReport = true
		newCfg.Notifications.Alerts = []string{"a@b.in", "c@d.in"}
		newCfg.FY.OverlapActivateOn = MMDD{Month: 12, Day: 15}
		ch := Diff(oldCfg, newCfg)

		want := map[string][2]string{
			"cloud.max_hours":           {"6", "7"},
			"guards.max_delete_percent": {"10", "12.5"},
			"jobs.weekly_report":        {"false", "true"},
			"notifications.alerts":      {`["a@b.in"]`, `["a@b.in","c@d.in"]`},
			"fy.overlap_activate_on":    {"12-31", "12-15"},
		}
		for key, w := range want {
			c, ok := c14Find(ch, key)
			if !ok {
				t.Errorf("Diff does not list %s", key)
				continue
			}
			if c.Old != w[0] || c.New != w[1] {
				t.Errorf("%s: Old %q New %q, want Old %q New %q", key, c.Old, c.New, w[0], w[1])
			}
		}
		if _, ok := c14Find(ch, "firm_name"); ok {
			t.Errorf("Diff lists firm_name, which did not change")
		}
	})

	t.Run("nas_added", func(t *testing.T) {
		oldCfg := c14Base(t)
		newCfg := c14Base(t)
		newCfg.NAS = &NAS{Path: `\\nas01\backups\aam`, Username: "aam", Schedule: "daily 20:00", MaxHours: 8}
		c, ok := c14Find(Diff(oldCfg, newCfg), "nas")
		if !ok || c.Old != "absent" || c.New != "present" {
			t.Errorf("nas change = %+v (listed %v), want Old absent New present", c, ok)
		}
	})

	t.Run("nas_removed_lists_no_nas_keys", func(t *testing.T) {
		oldCfg := c14Base(t)
		oldCfg.NAS = &NAS{Path: `\\nas01\backups\aam`, Username: "aam", Schedule: "daily 20:00", MaxHours: 8}
		newCfg := c14Base(t)
		ch := Diff(oldCfg, newCfg)
		c, ok := c14Find(ch, "nas")
		if !ok || c.Old != "present" || c.New != "absent" {
			t.Errorf("nas change = %+v (listed %v), want Old present New absent", c, ok)
		}
		for _, x := range ch {
			if strings.HasPrefix(x.Key, "nas.") {
				t.Errorf("removal lists %s; the nas.* keys must not be listed one by one", x.Key)
			}
		}
	})
}

// ---- CFG-050: empty diff, Save writes nothing -------------------------------------------------------------

// CFG-050: the same config gives an empty diff; Save with old == new writes no file, no .bak and makes no
// Recorder call.
func TestCFG050_DiffEmptySaveWritesNothing(t *testing.T) {
	cfg := c14Base(t)
	if ch := Diff(cfg, cfg); len(ch) != 0 {
		t.Fatalf("Diff of identical configs = %v, want empty", ch)
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	before := []byte("schema_version = 1 # untouched\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	rec := &c14Rec{}
	if err := c14Save(context.Background(), path, cfg, cfg, "web:admin", rec, time.Now()); err != nil {
		t.Fatalf("Save with no change: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(before) {
		t.Errorf("config file changed on a no-change save")
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf(".bak exists after a no-change save (err %v)", err)
	}
	if len(rec.calls) != 0 {
		t.Errorf("Recorder called %d times on a no-change save, want 0", len(rec.calls))
	}
}

// ---- CFG-051 / CFG-052: risky and restart key classes -----------------------------------------------------

// CFG-051: each of the 10 risky keys is listed; cloud.max_hours (and firm_name) is not.
func TestCFG051_RiskyKeys(t *testing.T) {
	risky := []string{
		"source.mode", "source.path", "cloud.bucket", "cloud.prefix", "nas",
		"nas.path", "nas.username", "guards.max_delete_files", "guards.max_delete_percent",
		"guards.min_delete_floor_files",
	}
	for _, k := range risky {
		got := RiskyKeys([]Change{{Key: k}})
		if !reflect.DeepEqual(got, []string{k}) {
			t.Errorf("RiskyKeys(%s) = %v, want [%s]", k, got, k)
		}
	}
	var all []Change
	for _, k := range risky {
		all = append(all, Change{Key: k})
	}
	if got := RiskyKeys(all); len(got) != len(risky) {
		t.Errorf("RiskyKeys over the 10 risky keys = %d keys, want 10", len(got))
	}
	if got := RiskyKeys([]Change{{Key: "cloud.max_hours"}, {Key: "firm_name"}}); len(got) != 0 {
		t.Errorf("RiskyKeys of cloud.max_hours and firm_name = %v, want none", got)
	}
}

// CFG-052: dashboard.listen and the nas presence are restart keys; nas.max_hours is not.
func TestCFG052_RestartKeys(t *testing.T) {
	if got := RestartKeys([]Change{{Key: "dashboard.listen"}}); !reflect.DeepEqual(got, []string{"dashboard.listen"}) {
		t.Errorf("RestartKeys(dashboard.listen) = %v, want it listed", got)
	}
	if got := RestartKeys([]Change{{Key: "nas"}}); !reflect.DeepEqual(got, []string{"nas"}) {
		t.Errorf("RestartKeys(nas) = %v, want it listed", got)
	}
	if got := RestartKeys([]Change{{Key: "nas.max_hours"}}); len(got) != 0 {
		t.Errorf("RestartKeys(nas.max_hours) = %v, want none", got)
	}
}

// ---- CFG-054: Effective -------------------------------------------------------------------------------------

// CFG-054: NAS presence follows running when running has no NAS (nil) and keeps running's NAS when the
// disk has none; both present -> disk. dashboard.listen is kept from running; the rest from disk.
func TestCFG054_Effective(t *testing.T) {
	nasA := &NAS{Path: `\\nas-a\backups\aam`, Username: "aam", Schedule: "daily 20:00", MaxHours: 8}
	nasB := &NAS{Path: `\\nas-b\backups\aam`, Username: "aam", Schedule: "daily 20:00", MaxHours: 8}

	t.Run("running_nil_disk_nas_gives_nil", func(t *testing.T) {
		running := c14Base(t)
		disk := c14Base(t)
		disk.NAS = nasA
		if got := Effective(running, disk); got == nil || got.NAS != nil {
			t.Errorf("Effective().NAS = %+v, want nil", got)
		}
	})
	t.Run("running_nas_disk_nil_keeps_running", func(t *testing.T) {
		running := c14Base(t)
		running.NAS = nasA
		disk := c14Base(t)
		got := Effective(running, disk)
		if got == nil || got.NAS == nil || got.NAS.Path != nasA.Path {
			t.Errorf("Effective().NAS = %+v, want the running NAS %s", got, nasA.Path)
		}
	})
	t.Run("both_present_uses_disk", func(t *testing.T) {
		running := c14Base(t)
		running.NAS = nasA
		disk := c14Base(t)
		disk.NAS = nasB
		got := Effective(running, disk)
		if got == nil || got.NAS == nil || got.NAS.Path != nasB.Path {
			t.Errorf("Effective().NAS = %+v, want the disk NAS %s", got, nasB.Path)
		}
	})
	t.Run("listen_kept_from_running_rest_from_disk", func(t *testing.T) {
		running := c14Base(t)
		running.Dashboard.Listen = "0.0.0.0:8443"
		disk := c14Base(t)
		disk.Dashboard.Listen = "0.0.0.0:9443"
		disk.FirmName = "Renamed Firm"
		got := Effective(running, disk)
		if got == nil {
			t.Fatalf("Effective returned nil")
		}
		if got.Dashboard.Listen != "0.0.0.0:8443" {
			t.Errorf("listen = %q, want the running value 0.0.0.0:8443", got.Dashboard.Listen)
		}
		if got.FirmName != "Renamed Firm" {
			t.Errorf("firm_name = %q, want the disk value", got.FirmName)
		}
	})
}

// ---- CFG-055..058, 060, 061: Save with the recorder ----------------------------------------------------------

// CFG-055: happy path. tmp gone; .bak = the old bytes; the new file loads back; the Recorder got one
// record with the diff, the schedule floor of backup/cloud for the changed cloud.schedule, actor and clock,
// and ClearDBRestored.
func TestCFG055_SaveHappyPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	oldBytes := []byte("schema_version = 1 # the old file\n")
	if err := os.WriteFile(path, oldBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	oldCfg := c14Base(t)
	newCfg := c14Base(t)
	newCfg.FirmName = "Renamed Firm"
	newCfg.Cloud.Schedule = "daily 19:00"
	now := time.Date(2027, time.January, 15, 8, 0, 0, 0, time.UTC)
	rec := &c14Rec{}

	if err := c14Save(context.Background(), path, oldCfg, newCfg, "web:admin", rec, now); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("config.toml.tmp still present after Save (err %v)", err)
	}
	if got, err := os.ReadFile(path + ".bak"); err != nil || string(got) != string(oldBytes) {
		t.Errorf(".bak = %q (err %v), want the old bytes", got, err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load of the saved file: %v", err)
	}
	if loaded.FirmName != "Renamed Firm" || loaded.Cloud.Schedule != "daily 19:00" {
		t.Errorf("saved file = firm %q schedule %q, want the new values", loaded.FirmName, loaded.Cloud.Schedule)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("Recorder calls = %d, want 1", len(rec.calls))
	}
	call := rec.calls[0]
	if _, ok := c14Find(call.Diff, "cloud.schedule"); !ok {
		t.Errorf("Recorder diff lacks cloud.schedule: %+v", call.Diff)
	}
	if _, ok := c14Find(call.Diff, "firm_name"); !ok {
		t.Errorf("Recorder diff lacks firm_name: %+v", call.Diff)
	}
	if !reflect.DeepEqual(call.ScheduleJobs, []JobTarget{{Job: "backup", Target: "cloud"}}) {
		t.Errorf("Recorder ScheduleJobs = %+v, want [backup/cloud]", call.ScheduleJobs)
	}
	if call.Actor != "web:admin" || !call.At.Equal(now) || !call.ClearDBRestored {
		t.Errorf("Recorder record = actor %q at %v clear %v, want web:admin at %v clear true",
			call.Actor, call.At, call.ClearDBRestored, now)
	}
}

// CFG-056: an invalid new config (sender differs from smtp_username) answers *Invalid; config.toml is
// unchanged, no .bak, and the Recorder is not called.
func TestCFG056_SaveInvalidNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	before := []byte("schema_version = 1 # before\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	oldCfg := c14Base(t)
	newCfg := c14Base(t)
	newCfg.Notifications.Sender = "other@example.in"
	rec := &c14Rec{}
	err := c14Save(context.Background(), path, oldCfg, newCfg, "web:admin", rec, time.Now())
	var inv *Invalid
	if !errors.As(err, &inv) {
		t.Fatalf("Save err = %v, want *Invalid", err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(before) {
		t.Errorf("config file changed after an invalid save")
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf(".bak created after an invalid save (err %v)", err)
	}
	if len(rec.calls) != 0 {
		t.Errorf("Recorder called %d times after an invalid save, want 0", len(rec.calls))
	}
}

// CFG-057: the Recorder fails. Save returns the error; config.toml is unchanged; no .bak is written; the
// tmp file is removed. The record is written before the rename (step 5 before 7).
func TestCFG057_SaveRecorderFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	before := []byte("schema_version = 1 # before\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	oldCfg := c14Base(t)
	newCfg := c14Base(t)
	newCfg.FirmName = "Renamed Firm"
	rec := &c14Rec{fail: func(int) error { return errors.New("database is locked") }}
	err := c14Save(context.Background(), path, oldCfg, newCfg, "web:admin", rec, time.Now())
	if len(rec.calls) != 1 {
		t.Fatalf("Recorder calls = %d, want 1 (the record is attempted before the rename)", len(rec.calls))
	}
	if err == nil {
		t.Fatalf("Save succeeded although the Recorder failed")
	}
	if got, _ := os.ReadFile(path); string(got) != string(before) {
		t.Errorf("config.toml changed although the record failed")
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf(".bak written although the record failed (err %v)", err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("config.toml.tmp left behind (err %v)", err)
	}
}

// CFG-058: the rename fails after the record is committed. The real failure: config.toml is a directory,
// so the .bak copy and the rename cannot replace it. Save answers ErrNotApplied; the Recorder gets a
// second record with actor system:rename_failed, one rename_failed change, no schedule floor and
// ClearDBRestored false; the first record is not undone.
func TestCFG058_SaveRenameFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.Mkdir(path, 0o750); err != nil {
		t.Fatal(err)
	}
	oldCfg := c14Base(t)
	newCfg := c14Base(t)
	newCfg.Cloud.Schedule = "daily 19:00"
	rec := &c14Rec{}
	err := c14Save(context.Background(), path, oldCfg, newCfg, "web:admin", rec, time.Now())
	if !errors.Is(err, ErrNotApplied) {
		t.Fatalf("Save err = %v, want ErrNotApplied", err)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("Recorder calls = %d, want 2 (the change and the rename_failed row)", len(rec.calls))
	}
	first, second := rec.calls[0], rec.calls[1]
	if first.Actor != "web:admin" || len(first.Diff) == 0 {
		t.Errorf("first record = actor %q diff %d, want the untouched web:admin change", first.Actor, len(first.Diff))
	}
	if second.Actor != "system:rename_failed" {
		t.Errorf("second record actor = %q, want system:rename_failed", second.Actor)
	}
	if len(second.Diff) != 1 || second.Diff[0].Key != "rename_failed" {
		t.Errorf("second record diff = %+v, want one change with key rename_failed", second.Diff)
	}
	if len(second.ScheduleJobs) != 0 {
		t.Errorf("second record ScheduleJobs = %+v, want none", second.ScheduleJobs)
	}
	if second.ClearDBRestored {
		t.Errorf("second record ClearDBRestored = true, want false")
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Errorf("the blocking directory at config.toml was touched (err %v)", err)
	}
}

// CFG-060: Save then Load gives back the Windows path E:\Data and the other values written.
func TestCFG060_SaveLoadRoundTripWindowsPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	oldCfg := c14Base(t)
	newCfg := c14Base(t)
	newCfg.Source.Path = `E:\Data`
	newCfg.FirmName = "Round Trip Firm"
	if err := c14Save(context.Background(), path, oldCfg, newCfg, "web:admin", &c14Rec{}, time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Source.Path != `E:\Data` {
		t.Errorf("source.path = %q after the round trip, want E:\\Data", loaded.Source.Path)
	}
	if loaded.FirmName != "Round Trip Firm" || loaded.Cloud.Bucket != "aam-v2-test-bucket" {
		t.Errorf("round trip lost values: firm %q bucket %q", loaded.FirmName, loaded.Cloud.Bucket)
	}
}

// CFG-061: two saves keep one .bak, and it holds the file as it was before the second save.
func TestCFG061_BakKeepsOneCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg1 := c14Base(t)
	cfg1.FirmName = "First"
	ctx := context.Background()
	if err := c14Save(ctx, path, nil, cfg1, "setup", &c14Rec{}, time.Now()); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	afterFirst, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg2 := c14Base(t)
	cfg2.FirmName = "Second"
	if err := c14Save(ctx, path, cfg1, cfg2, "web:admin", &c14Rec{}, time.Now()); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf(".bak missing after the second save: %v", err)
	}
	if string(bak) != string(afterFirst) {
		t.Errorf(".bak is not the state before the second save")
	}
}
