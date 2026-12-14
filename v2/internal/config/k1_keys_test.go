package config

// ---------------------------------------------------------------------------
// 2.1 wave 2, K1: the four new keys (window.start, window.end, notifications.time_limit_nights,
// network.proxy), the changed mail rules (port 465, sender, login name), Window(), NotFor203, and the
// rollback promise: a 2.1 build loads and saves a 2.0.3 config.toml byte for byte (plan section 3).
// ---------------------------------------------------------------------------

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/core/schedule"
)

// golden203 is a config.toml in the pilot's shape (no client values) exactly as AAM 2.0.3 saves it: it was
// written by the 2.0.3 marshalConfig (config package and go.mod unchanged since tag v2.0.3) before any 2.1
// change. Never regenerate it with 2.1 code: it is the 2.0.3 side of the comparison.
const golden203 = "testdata/config_203.toml"

// new21Markers are the texts a 2.1-only key or table puts into config.toml.
var new21Markers = []string{"[window]", "[network]", "time_limit_nights", "start =", "end =", "proxy ="}

func k1ReadGolden(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(golden203)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func k1NoNewKeys(t *testing.T, body []byte) {
	t.Helper()
	for _, m := range new21Markers {
		if bytes.Contains(body, []byte(m)) {
			t.Errorf("saved file holds %q, which 2.0.3 refuses:\n%s", m, body)
		}
	}
}

// pureEnv is an Env with no host lookups, so Validate is deterministic.
var pureEnv = Env{}

// The 2.0.3 file loads, validates without errors, gives the 2.1 defaults, and a Save through the real Save
// (first write, nil old config) writes exactly the same bytes.
func TestK1Golden203LoadSaveByteIdentical(t *testing.T) {
	want := k1ReadGolden(t)
	cfg, err := Load(golden203)
	if err != nil {
		t.Fatalf("2.0.3 file does not load: %v", err)
	}
	for _, p := range Validate(cfg, pureEnv) {
		if p.Severity == SevError {
			t.Errorf("2.0.3 file has a 2.1 validation error: %+v", p)
		}
		if p.Code == "outside_window" {
			t.Errorf("2.0.3 file warns about the window: %+v", p)
		}
	}
	if cfg.NightWindow != (WindowConfig{Start: "23:00", End: "06:00"}) || cfg.Notifications.TimeLimitNights != 3 || cfg.Network.Proxy != "" {
		t.Fatalf("2.1 keys are not their defaults: %+v %d %+v", cfg.NightWindow, cfg.Notifications.TimeLimitNights, cfg.Network)
	}
	if got := NotFor203(cfg); len(got) != 0 {
		t.Fatalf("NotFor203 of the 2.0.3 file = %v, want none", got)
	}

	body, err := marshalConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, want) {
		t.Fatalf("marshalConfig differs from the 2.0.3 bytes:\n--- got\n%s\n--- want\n%s", body, want)
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(context.Background(), path, nil, cfg, "test", nil, time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("saved config.toml differs from the 2.0.3 bytes:\n--- got\n%s\n--- want\n%s", got, want)
	}
	k1NoNewKeys(t, got)
}

// A dashboard edit of an existing key on a 2.0.3 file writes no 2.1 key or table: the only changed line is
// the edited one.
func TestK1UnrelatedEditWritesNo21Key(t *testing.T) {
	want := k1ReadGolden(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	oldCfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	newCfg, _ := Load(path)
	newCfg.FirmName = "Other Associates"
	if err := Save(context.Background(), path, oldCfg, newCfg, "test", nil, time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, _ := os.ReadFile(path)
	k1NoNewKeys(t, got)
	exp := bytes.Replace(want, []byte("firm_name = 'Example Associates'"), []byte("firm_name = 'Other Associates'"), 1)
	if !bytes.Equal(got, exp) {
		t.Fatalf("edit changed more than firm_name:\n%s", got)
	}
}

// Each 2.1 key set alone is written alone (with its table), reloads to the same value, and is dropped again
// when it is set back to its default.
func TestK1NewKeyWrittenOnlyWhenNotDefault(t *testing.T) {
	cases := []struct {
		name  string
		set   func(c *Config)
		lines []string // must be in the file
		not   []string // must not be in the file
	}{
		{"window.start", func(c *Config) { c.NightWindow.Start = "22:00" }, []string{"[window]\nstart = '22:00'\n"}, []string{"end =", "[network]", "time_limit_nights"}},
		{"window.end", func(c *Config) { c.NightWindow.End = "04:00" }, []string{"[window]\nend = '04:00'\n"}, []string{"start =", "[network]", "time_limit_nights"}},
		{"both window keys", func(c *Config) { c.NightWindow = WindowConfig{Start: "21:30", End: "05:00"} }, []string{"[window]\nstart = '21:30'\nend = '05:00'\n"}, []string{"[network]", "time_limit_nights"}},
		{"time_limit_nights", func(c *Config) { c.Notifications.TimeLimitNights = 5 }, []string{"support = ['support@example.net']\ntime_limit_nights = 5\n"}, []string{"[window]", "[network]"}},
		{"network.proxy", func(c *Config) { c.Network.Proxy = "http://proxy.example.local:3128" }, []string{"[network]\nproxy = 'http://proxy.example.local:3128'\n"}, []string{"[window]", "time_limit_nights"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(golden203)
			if err != nil {
				t.Fatal(err)
			}
			tc.set(cfg)
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := Save(context.Background(), path, nil, cfg, "test", nil, time.Now()); err != nil {
				t.Fatalf("Save: %v", err)
			}
			body, _ := os.ReadFile(path)
			for _, l := range tc.lines {
				if !bytes.Contains(body, []byte(l)) {
					t.Errorf("file lacks %q:\n%s", l, body)
				}
			}
			for _, l := range tc.not {
				if bytes.Contains(body, []byte(l)) {
					t.Errorf("file holds %q:\n%s", l, body)
				}
			}
			back, err := Load(path)
			if err != nil {
				t.Fatalf("reload: %v", err)
			}
			if !reflect.DeepEqual(back, cfg) {
				t.Fatalf("reload differs:\n got %+v\nwant %+v", back, cfg)
			}
			if len(NotFor203(back)) == 0 {
				t.Fatalf("NotFor203 is empty for a config with %s set", tc.name)
			}

			// Set back to the defaults: the file is the 2.0.3 bytes again.
			def := Default()
			back.NightWindow, back.Network = def.NightWindow, def.Network
			back.Notifications.TimeLimitNights = def.Notifications.TimeLimitNights
			if err := Save(context.Background(), path, cfg, back, "test", nil, time.Now()); err != nil {
				t.Fatalf("Save back: %v", err)
			}
			again, _ := os.ReadFile(path)
			if !bytes.Equal(again, k1ReadGolden(t)) {
				t.Fatalf("set back to defaults, the file is not the 2.0.3 bytes:\n%s", again)
			}
		})
	}
}

// Load: absent keys give the defaults; present keys are read; an unknown key in a new table is refused
// (strict load, like every table).
func TestK1LoadNewKeys(t *testing.T) {
	cfg := c14Load(t, c14MinTOML)
	if cfg.NightWindow.Start != "23:00" || cfg.NightWindow.End != "06:00" || cfg.Notifications.TimeLimitNights != 3 || cfg.Network.Proxy != "" {
		t.Fatalf("absent keys: %+v %d %q", cfg.NightWindow, cfg.Notifications.TimeLimitNights, cfg.Network.Proxy)
	}
	full := c14MinTOML + "time_limit_nights = 7\n\n[window]\nstart = \"22:15\"\nend = \"05:30\"\n\n[network]\nproxy = \"http://10.0.0.5:8080\"\n"
	cfg = c14Load(t, full)
	if cfg.NightWindow != (WindowConfig{Start: "22:15", End: "05:30"}) || cfg.Notifications.TimeLimitNights != 7 || cfg.Network.Proxy != "http://10.0.0.5:8080" {
		t.Fatalf("present keys: %+v %d %q", cfg.NightWindow, cfg.Notifications.TimeLimitNights, cfg.Network.Proxy)
	}
	for _, bad := range []string{
		c14MinTOML + "\n[window]\nbegin = \"22:00\"\n",
		c14MinTOML + "\n[network]\nproxy_user = \"x\"\n",
		c14MinTOML + "\n[network]\nproxy = 3128\n",
		c14MinTOML + "time_limit_nights = \"3\"\n",
	} {
		p := filepath.Join(t.TempDir(), "config.toml")
		_ = os.WriteFile(p, []byte(bad), 0o600)
		if _, err := Load(p); err == nil {
			t.Errorf("Load accepted:\n%s", bad)
		}
	}
}

// k1Valid is a valid config on a non-Gmail server, so the mail rules can be tested per host.
func k1Valid() *Config {
	c := validTestConfig()
	return c
}

func k1Errs(c *Config, key string) []Problem {
	var out []Problem
	for _, p := range Validate(c, pureEnv) {
		if p.Severity == SevError && p.Key == key {
			out = append(out, p)
		}
	}
	return out
}

func TestK1WindowRules(t *testing.T) {
	cases := []struct {
		start, end string
		badStart   bool
		badEnd     bool
	}{
		{"23:00", "06:00", false, false},
		{"18:00", "03:00", false, false},
		{"23:30", "07:00", false, false},
		{"20:17", "04:44", false, false},
		{"17:59", "06:00", true, false},
		{"23:31", "06:00", true, false},
		{"00:00", "06:00", true, false},
		{"23:00", "02:59", false, true},
		{"23:00", "07:01", false, true},
		{"23:00", "08:00", false, true},
		{"23", "6:00", true, true},
		{"", "", true, true},
		{"23:00 ", "06:00", true, false},
		{"24:00", "06:60", true, true},
		{"2a:00", "0b:00", true, true},
	}
	for _, tc := range cases {
		c := k1Valid()
		c.NightWindow = WindowConfig{Start: tc.start, End: tc.end}
		if got := len(k1Errs(c, "window.start")) > 0; got != tc.badStart {
			t.Errorf("start %q: error %v, want %v", tc.start, got, tc.badStart)
		}
		if got := len(k1Errs(c, "window.end")) > 0; got != tc.badEnd {
			t.Errorf("end %q: error %v, want %v", tc.end, got, tc.badEnd)
		}
	}
}

func TestK1TimeLimitNightsRule(t *testing.T) {
	for n, bad := range map[int]bool{0: true, 1: false, 3: false, 14: false, 15: true, -1: true} {
		c := k1Valid()
		c.Notifications.TimeLimitNights = n
		if got := len(k1Errs(c, "notifications.time_limit_nights")) > 0; got != bad {
			t.Errorf("time_limit_nights %d: error %v, want %v", n, got, bad)
		}
	}
}

func TestK1ProxyRule(t *testing.T) {
	cases := map[string]bool{ // value -> valid
		"":                                true,
		"http://proxy.example.local:3128": true,
		"http://10.0.0.5:8080":            true,
		"http://[fd00::1]:3128":           true,
		"http://PROXY:80":                 true,
		"https://proxy:3128":              false,
		"socks5://proxy:1080":             false,
		"http://proxy":                    false, // no port
		"http://proxy:":                   false,
		"http://proxy:0":                  false,
		"http://proxy:65536":              false,
		"http://proxy:03128":              false,
		"http://user:pw@proxy:3128":       false,
		"http://user@proxy:3128":          false,
		"http://proxy:3128/":              false,
		"http://proxy:3128/path":          false,
		"http://proxy:3128?x=1":           false,
		"http://proxy:3128?":              false,
		"http://proxy:3128#f":             false,
		" http://proxy:3128":              false,
		"http://proxy:3128 ":              false,
		"proxy:3128":                      false,
		"http://:3128":                    false,
		"http://bad_host:3128":            false,
	}
	for v, ok := range cases {
		c := k1Valid()
		c.Network.Proxy = v
		if got := len(k1Errs(c, "network.proxy")) == 0; got != ok {
			t.Errorf("proxy %q: valid %v, want %v", v, got, ok)
		}
	}
}

// Mail rules per host (2.1, B11): port 465 is allowed; on smtp.gmail.com the 2.0.3 rules stay (user is an
// address, sender equals user); elsewhere the user is any login name and the sender any address.
func TestK1MailRules(t *testing.T) {
	cases := []struct {
		name             string
		host             string
		port             int
		user, sender     string
		badPort, badUser bool
		badSender        bool
	}{
		{"gmail 587 same", "smtp.gmail.com", 587, "a@x.com", "a@x.com", false, false, false},
		{"gmail 465", "smtp.gmail.com", 465, "a@x.com", "a@x.com", false, false, false},
		{"gmail sender differs", "smtp.gmail.com", 587, "a@x.com", "b@x.com", false, false, true},
		{"gmail upper case host", "SMTP.Gmail.com", 587, "a@x.com", "b@x.com", false, false, true},
		{"gmail user not an address", "smtp.gmail.com", 587, "alice", "a@x.com", false, true, false},
		{"other sender differs", "mail.example.com", 587, "a@x.com", "b@x.com", false, false, false},
		{"other login name", "mail.example.com", 465, "backup-user", "backup@example.com", false, false, false},
		{"other domain login", "mail.example.com", 25, `EXAMPLE\backup`, "backup@example.com", false, false, false},
		{"other empty user", "mail.example.com", 587, "", "backup@example.com", false, true, false},
		{"other user spaces", "mail.example.com", 587, " backup", "backup@example.com", false, true, false},
		{"other user control", "mail.example.com", 587, "back\tup", "backup@example.com", false, true, false},
		{"other user too long", "mail.example.com", 587, strings.Repeat("u", 255), "backup@example.com", false, true, false},
		{"other sender not address", "mail.example.com", 587, "backup", "backup", false, false, true},
		{"port 0", "mail.example.com", 0, "u", "a@x.com", true, false, false},
		{"port 65536", "mail.example.com", 65536, "u", "a@x.com", true, false, false},
	}
	for _, tc := range cases {
		c := k1Valid()
		c.Notifications.SMTPHost, c.Notifications.SMTPPort = tc.host, tc.port
		c.Notifications.SMTPUsername, c.Notifications.Sender = tc.user, tc.sender
		if got := len(k1Errs(c, "notifications.smtp_port")) > 0; got != tc.badPort {
			t.Errorf("%s: port error %v, want %v", tc.name, got, tc.badPort)
		}
		if got := len(k1Errs(c, "notifications.smtp_username")) > 0; got != tc.badUser {
			t.Errorf("%s: user error %v, want %v", tc.name, got, tc.badUser)
		}
		if got := len(k1Errs(c, "notifications.sender")) > 0; got != tc.badSender {
			t.Errorf("%s: sender error %v, want %v", tc.name, got, tc.badSender)
		}
	}
}

func TestK1WindowAccessor(t *testing.T) {
	def := Default()
	if got := def.Window(); got != schedule.DefaultWindow() {
		t.Fatalf("Default().Window() = %+v, want %+v", got, schedule.DefaultWindow())
	}
	var nilCfg *Config
	if got := nilCfg.Window(); got != schedule.DefaultWindow() {
		t.Fatalf("nil Window() = %+v", got)
	}
	var zero Config
	if got := zero.Window(); got != schedule.DefaultWindow() {
		t.Fatalf("zero Config Window() = %+v", got)
	}
	c := Default()
	c.NightWindow = WindowConfig{Start: "21:45", End: "04:00"}
	if got, want := c.Window(), (schedule.NightWindow{StartHour: 21, StartMin: 45, EndHour: 4}); got != want {
		t.Fatalf("Window() = %+v, want %+v", got, want)
	}
	c.NightWindow = WindowConfig{Start: "bad", End: "05:30"}
	if got, want := c.Window(), (schedule.NightWindow{StartHour: 23, EndHour: 5, EndMin: 30}); got != want {
		t.Fatalf("Window() with a bad start = %+v, want %+v", got, want)
	}
	if def.TimeLimitMailNights() != 3 || zero.TimeLimitMailNights() != 3 || nilCfg.TimeLimitMailNights() != 3 {
		t.Fatal("TimeLimitMailNights default is not 3")
	}
	c.Notifications.TimeLimitNights = 9
	if c.TimeLimitMailNights() != 9 {
		t.Fatal("TimeLimitMailNights does not read the key")
	}
}

// A backup schedule that starts outside the night window is a warning on that schedule key (B7).
func TestK1ScheduleOutsideWindowWarning(t *testing.T) {
	cases := []struct {
		start, end, cloud, nas string
		warnCloud, warnNAS     bool
	}{
		{"23:00", "06:00", "daily 23:00", "daily 23:00", false, false},
		{"23:00", "06:00", "daily 02:00", "weekly sat 05:59", false, false},
		{"23:00", "06:00", "daily 06:00", "daily 22:59", true, true},
		{"23:00", "06:00", "monthly 1 12:00", "manual", true, false},
		{"23:00", "06:00", "off", "daily 23:30", false, false},
		{"21:00", "04:00", "daily 21:00", "daily 04:00", false, true},
		{"21:00", "04:00", "daily 03:59", "daily 20:59", false, true},
	}
	for _, tc := range cases {
		c := k1Valid()
		c.NightWindow = WindowConfig{Start: tc.start, End: tc.end}
		c.Cloud.Schedule = tc.cloud
		n := defaultNAS()
		n.Path = `\\nas\backup`
		n.Schedule = tc.nas
		c.NAS = &n
		var wc, wn bool
		for _, p := range Validate(c, pureEnv) {
			if p.Code == "outside_window" {
				if p.Severity != SevWarning {
					t.Errorf("outside_window is not a warning: %+v", p)
				}
				wc = wc || p.Key == "cloud.schedule"
				wn = wn || p.Key == "nas.schedule"
			}
		}
		if wc != tc.warnCloud || wn != tc.warnNAS {
			t.Errorf("%+v: warn cloud %v nas %v", tc, wc, wn)
		}
	}
}

func TestK1NotFor203(t *testing.T) {
	cases := []struct {
		name string
		set  func(c *Config)
		want []string
	}{
		{"defaults", func(c *Config) {}, nil},
		{"window.start", func(c *Config) { c.NightWindow.Start = "22:00" }, []string{"window.start"}},
		{"window.end", func(c *Config) { c.NightWindow.End = "05:00" }, []string{"window.end"}},
		{"time_limit_nights", func(c *Config) { c.Notifications.TimeLimitNights = 4 }, []string{"notifications.time_limit_nights"}},
		{"proxy", func(c *Config) { c.Network.Proxy = "http://p:3128" }, []string{"network.proxy"}},
		{"port 465", func(c *Config) { c.Notifications.SMTPPort = 465 }, []string{"notifications.smtp_port"}},
		{"other port is fine", func(c *Config) { c.Notifications.SMTPPort = 25 }, nil},
		{"sender differs", func(c *Config) { c.Notifications.Sender = "other@example.com" }, []string{"notifications.sender"}},
		{"sender differs only in case", func(c *Config) { c.Notifications.Sender = "AAM@Example.com" }, nil},
		{"user not an address", func(c *Config) { c.Notifications.SMTPUsername = "aam" }, []string{"notifications.smtp_username", "notifications.sender"}},
		{"all", func(c *Config) {
			c.NightWindow = WindowConfig{Start: "21:00", End: "04:00"}
			c.Notifications.TimeLimitNights = 14
			c.Network.Proxy = "http://p:3128"
			c.Notifications.SMTPHost = "mail.example.com"
			c.Notifications.SMTPPort = 465
			c.Notifications.SMTPUsername = "aam"
			c.Notifications.Sender = "backup@example.com"
		}, []string{"window.start", "window.end", "notifications.time_limit_nights", "network.proxy",
			"notifications.smtp_port", "notifications.smtp_username", "notifications.sender"}},
	}
	for _, tc := range cases {
		c := k1Valid()
		tc.set(c)
		if got := NotFor203(c); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: NotFor203 = %v, want %v", tc.name, got, tc.want)
		}
	}
	if NotFor203(nil) != nil {
		t.Error("NotFor203(nil) is not empty")
	}
}

// rules203 are the 2.0.3 mail rules, written from the 2.0.3 validate.go (tag v2.0.3), for the invariant.
func rules203(n Notifications) bool {
	if n.SMTPPort == 465 || !validPlainEmail(n.SMTPUsername) || !validPlainEmail(n.Sender) {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(n.Sender), strings.TrimSpace(n.SMTPUsername))
}

// For every combination of the triggers: NotFor203 is empty exactly when the saved bytes hold no 2.1 key and
// the 2.0.3 mail rules pass, that is when 2.0.3 would load and validate the file.
func TestK1NotFor203Invariant(t *testing.T) {
	toggles := []func(c *Config){
		func(c *Config) { c.NightWindow.Start = "22:00" },
		func(c *Config) { c.NightWindow.End = "05:00" },
		func(c *Config) { c.Notifications.TimeLimitNights = 2 },
		func(c *Config) { c.Network.Proxy = "http://p:3128" },
		func(c *Config) { c.Notifications.SMTPPort = 465 },
		func(c *Config) {
			c.Notifications.SMTPHost = "mail.example.com"
			c.Notifications.Sender = "other@example.com"
		},
		func(c *Config) { c.Notifications.SMTPHost = "mail.example.com"; c.Notifications.SMTPUsername = "login" },
	}
	for mask := 0; mask < 1<<len(toggles); mask++ {
		c := k1Valid()
		for i, f := range toggles {
			if mask&(1<<i) != 0 {
				f(c)
			}
		}
		if errs := k1AllErrs(c); len(errs) != 0 {
			t.Fatalf("mask %b: not a valid 2.1 config: %+v", mask, errs)
		}
		body, err := marshalConfig(c)
		if err != nil {
			t.Fatal(err)
		}
		clean := true
		for _, m := range new21Markers {
			if bytes.Contains(body, []byte(m)) {
				clean = false
			}
		}
		ok203 := clean && rules203(c.Notifications)
		if empty := len(NotFor203(c)) == 0; empty != ok203 {
			t.Errorf("mask %b: NotFor203 empty %v, 2.0.3 would accept %v (%v)", mask, empty, ok203, NotFor203(c))
		}
	}
}

func k1AllErrs(c *Config) []Problem {
	var out []Problem
	for _, p := range Validate(c, pureEnv) {
		if p.Severity == SevError {
			out = append(out, p)
		}
	}
	return out
}

// The new keys are in Diff (so a change is saved, recorded and round-trip checked), network.proxy is a
// restart key, and Effective keeps the running proxy until a restart.
func TestK1DiffRestartEffective(t *testing.T) {
	a := k1Valid()
	b := k1Valid()
	b.NightWindow = WindowConfig{Start: "22:00", End: "05:00"}
	b.Notifications.TimeLimitNights = 6
	b.Network.Proxy = "http://p:3128"
	ch := Diff(a, b)
	want := map[string][2]string{
		"window.start":                    {"23:00", "22:00"},
		"window.end":                      {"06:00", "05:00"},
		"notifications.time_limit_nights": {"3", "6"},
		"network.proxy":                   {"", "http://p:3128"},
	}
	if len(ch) != len(want) {
		t.Fatalf("Diff = %+v", ch)
	}
	for _, c := range ch {
		if w, ok := want[c.Key]; !ok || w != [2]string{c.Old, c.New} {
			t.Errorf("change %+v, want %v", c, w)
		}
	}
	if got := RestartKeys(ch); !reflect.DeepEqual(got, []string{"network.proxy"}) {
		t.Errorf("RestartKeys = %v", got)
	}
	if got := RiskyKeys(ch); len(got) != 0 {
		t.Errorf("RiskyKeys = %v", got)
	}
	if got := ScheduleJobs(ch); len(got) != 0 {
		t.Errorf("ScheduleJobs = %v", got)
	}
	eff := Effective(a, b)
	if eff.Network.Proxy != "" || eff.NightWindow != b.NightWindow || eff.Notifications.TimeLimitNights != 6 {
		t.Errorf("Effective = proxy %q window %+v nights %d", eff.Network.Proxy, eff.NightWindow, eff.Notifications.TimeLimitNights)
	}
}
