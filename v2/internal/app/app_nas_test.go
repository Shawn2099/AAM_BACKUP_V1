package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/app"
	"aam/internal/config"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// APP-M3 rows. Spec 26 s13 has no APP row tagged M3 (M3-C18 says "APP rows tagged M3"), so these
// IDs are provisional (APP-M3-01..07); see the chunk report. Every host is a .invalid name so that
// a leaked real call could never reach a NAS.

const (
	m3NASPath = `\\nas-test.invalid\b\Data`
	m3Pw1     = "Pw-Start-7731"
	m3Pw2     = "Pw-Changed-8842"
)

func m3Paths(t *testing.T) paths.Paths {
	t.Helper()
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()
	return p
}

func m3Config(env *tempenv.Env) config.Config {
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	cfg.Source.Path = env.SourceDir
	cfg.Cloud.Bucket = "b"
	cfg.NAS = &config.NAS{
		Path:                  m3NASPath,
		Schedule:              "daily 01:00",
		MaxHours:              6,
		VersionsRetentionDays: 90,
		ShutdownAfterBackup:   true,
	}
	return cfg
}

// m3RecWNet records the last connect so the test can see which user, password and mode reached WNet.
type m3RecWNet struct {
	user, password string
	explicit       bool
	adds           int
}

func (w *m3RecWNet) Add(_, user, password string, explicit bool) error {
	w.adds++
	w.user, w.password, w.explicit = user, password, explicit
	return nil
}

func (w *m3RecWNet) Cancel(string, bool) error { return nil }

func m3OpenDial(context.Context, string, string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func m3ClosedDial(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("connection refused")
}

func m3NoSleep(context.Context, time.Duration) error { return nil }

// APP-M3-01: with a [nas] section the app builds target "nas" from config (path, source mode)
// next to the cloud target. Expected VersionsDir values follow spec 12 NAS-004 and NAS-005.
func TestAPPM3_01_NASTargetBuiltFromConfig(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cases := []struct {
		mode, fy, want string
	}{
		{"whole_drive", "", `\\nas-test.invalid\b\_versions\2026-11-27_0100`},
		{"fy", "FY26-27", `\\nas-test.invalid\b\Data\_versions\2026-11-27_0100_FY26-27`},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			cfg := m3Config(env)
			cfg.Source.Mode = tc.mode
			a, err := app.New(m3Paths(t), &cfg, env.Secrets, nil, env.DB, env.Clock.Now, nil)
			if err != nil {
				t.Fatal(err)
			}
			if a.Targets["cloud"] == nil {
				t.Fatal("cloud target missing when [nas] is configured")
			}
			tg := a.Targets["nas"]
			if tg == nil {
				t.Fatalf("no nas target built from [nas]; targets=%d", len(a.Targets))
			}
			if tg.Name() != "nas" || tg.Kind() != "smb" {
				t.Errorf("Name/Kind = %q/%q, want nas/smb", tg.Name(), tg.Kind())
			}
			if tg.Root() != m3NASPath {
				t.Errorf("Root = %q, want %q", tg.Root(), m3NASPath)
			}
			v, ok := tg.(target.Versioned)
			if !ok {
				t.Fatal("nas target does not implement target.Versioned")
			}
			got := v.VersionsDir(tc.fy, time.Date(2026, 11, 26, 19, 30, 0, 0, time.UTC))
			if got != tc.want {
				t.Errorf("VersionsDir = %q, want %q", got, tc.want)
			}
		})
	}
}

// APP-M3-02: without a [nas] section no nas target exists (cloud still does), in New and in NewForeground.
func TestAPPM3_02_NoNASSectionNoNASTarget(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := m3Config(env)
	cfg.NAS = nil
	a, err := app.New(m3Paths(t), &cfg, env.Secrets, nil, env.DB, env.Clock.Now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Targets["nas"]; ok {
		t.Fatal("nas target built without a [nas] section")
	}
	if a.Targets["cloud"] == nil {
		t.Fatal("cloud target missing")
	}
	fg, err := app.NewForeground(m3Paths(t), &cfg, env.Secrets, nil, env.DB, env.Clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fg.Targets["nas"]; ok {
		t.Fatal("foreground built a nas target without a [nas] section")
	}
}

// APP-M3-03: a NAS path that nas.New cannot parse is a composition (startup) error, never a silent skip.
func TestAPPM3_03_BadNASPathIsStartupError(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	for _, bad := range []string{`C:\nas\data`, `\\nas-test.invalid`} {
		cfg := m3Config(env)
		cfg.NAS.Path = bad
		if _, err := app.New(m3Paths(t), &cfg, env.Secrets, nil, env.DB, env.Clock.Now, nil); err == nil {
			t.Errorf("app.New accepted bad nas.path %q", bad)
		}
	}
}

// APP-M3-04: the foreground composition (used by aam run and the CLI) registers the nas target too.
func TestAPPM3_04_ForegroundRegistersNASTarget(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := m3Config(env)
	fg, err := app.NewForeground(m3Paths(t), &cfg, env.Secrets, nil, env.DB, env.Clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	if fg.Targets["nas"] == nil {
		t.Fatal("NewForeground did not register the nas target")
	}
	if fg.Targets["cloud"] == nil {
		t.Fatal("NewForeground lost the cloud target")
	}
}

// APP-M3-05: the NAS password comes from the secrets store, is read fresh on every connect
// (a secret changed after start is used at once, APP-025), the configured username and explicit
// mode reach WNet, and no password reaches the log.
func TestAPPM3_05_PasswordFromSecretsStoreReadFresh(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	// tempenv's Secrets option cannot seed a store that does not exist yet, so create it here.
	if err := env.Secrets.Create(); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Secrets.Set("nas_password", []byte(m3Pw1)); err != nil {
		t.Fatal(err)
	}
	cfg := m3Config(env)
	cfg.NAS.Username = "svc-aam"

	var logBuf bytes.Buffer
	lg := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	wnet := &m3RecWNet{}
	a, err := app.NewWithNASDeps(m3Paths(t), &cfg, env.Secrets, lg, env.DB, env.Clock.Now, nil,
		nas.Deps{DiskFree: diskfree.Fake, WNet: wnet, Dial: m3OpenDial, Sleep: m3NoSleep, Log: lg})
	if err != nil {
		t.Fatal(err)
	}
	tg := a.Targets["nas"]
	if tg == nil {
		t.Fatal("no nas target")
	}
	ctx := context.Background()
	if err := tg.Prepare(ctx, lg, target.PrepareOptions{}); err != nil {
		t.Fatalf("first Prepare: %v", err)
	}
	if wnet.adds != 1 || wnet.password != m3Pw1 {
		t.Fatalf("WNet adds=%d password=%q, want 1 and the stored password", wnet.adds, wnet.password)
	}
	// F-7 (scale test F1): a bare name reaches WNet qualified with the NAS host of nas.path; a bare name gave
	// WNet 1312 ("a specified logon session does not exist").
	if wnet.user != `nas-test.invalid\svc-aam` || !wnet.explicit {
		t.Fatalf(`WNet user=%q explicit=%v, want nas-test.invalid\svc-aam and true`, wnet.user, wnet.explicit)
	}

	if _, err := env.Secrets.Set("nas_password", []byte(m3Pw2)); err != nil {
		t.Fatal(err)
	}
	if err := tg.Prepare(ctx, lg, target.PrepareOptions{}); err != nil {
		t.Fatalf("second Prepare: %v", err)
	}
	if wnet.password != m3Pw2 {
		t.Fatalf("second connect used password %q, want the changed secret (fresh read)", wnet.password)
	}
	for _, secret := range []string{m3Pw1, m3Pw2} {
		if strings.Contains(logBuf.String(), secret) {
			t.Fatalf("password %q leaked into the log", secret)
		}
	}
}

// APP-M3-06: NASClockResult is the wiring for nas.Deps.ClockResult. It reads clock_last on every call.
func TestAPPM3_06_NASClockResultReadsClockLast(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	fn := app.NASClockResult(env.DB)
	if got := fn(); got != "UNVERIFIED" {
		t.Fatalf("no clock check stored: got %q, want UNVERIFIED", got)
	}
	ctx := context.Background()
	for _, tc := range []struct{ raw, want string }{
		{`{"result":"SKEWED"}`, "SKEWED"},
		{`{"result":"OK"}`, "OK"},
	} {
		if err := env.DB.SetSetting(ctx, store.KeyClockLast, tc.raw); err != nil {
			t.Fatal(err)
		}
		if got := fn(); got != tc.want {
			t.Errorf("clock_last %s: got %q, want %q", tc.raw, got, tc.want)
		}
	}
}

// APP-M3-07: the [nas] wol fields reach the target: the magic packet goes to broadcast:9 with the
// configured MAC. Dial always refuses so the wake path runs; the clock advances on each read so
// the 445 wait ends on its own; the Prepare error is expected and ignored.
func TestAPPM3_07_WoLFieldsMappedToMagicPacket(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := m3Config(env)
	cfg.NAS.WOL = config.WOL{Enabled: true, MAC: "00:11:22:aa:bb:cc", Broadcast: "192.168.1.255"}

	var sentAddr []string
	var sentPayload [][]byte
	send := func(addr string, payload []byte) error {
		sentAddr = append(sentAddr, addr)
		sentPayload = append(sentPayload, payload)
		return nil
	}
	now := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		now = now.Add(time.Minute)
		return now
	}
	a, err := app.NewWithNASDeps(m3Paths(t), &cfg, env.Secrets, nil, env.DB, env.Clock.Now, nil,
		nas.Deps{DiskFree: diskfree.Fake, WNet: &m3RecWNet{}, Dial: m3ClosedDial, SendUDP: send, Sleep: m3NoSleep, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	tg := a.Targets["nas"]
	if tg == nil {
		t.Fatal("no nas target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = tg.Prepare(ctx, nil, target.PrepareOptions{})

	want, err := nas.MagicPacket("00:11:22:aa:bb:cc")
	if err != nil {
		t.Fatal(err)
	}
	if len(sentAddr) == 0 {
		t.Fatal("no magic packet sent for a [nas] target with wol.enabled")
	}
	if sentAddr[0] != "192.168.1.255:9" {
		t.Errorf("magic packet to %q, want 192.168.1.255:9", sentAddr[0])
	}
	if !bytes.Equal(sentPayload[0], want) {
		t.Error("magic packet payload does not match the configured MAC")
	}
}
