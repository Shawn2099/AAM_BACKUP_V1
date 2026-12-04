package paths_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"aam/internal/paths"
)

// A7: last_good_alerts.json gets the same protection as the other data files. No data file gets its own ACL
// (secrets.RestrictFile has no production caller; only the TLS key gets winsys.SetKeyACL): secrets.dpapi,
// config.toml, aam.db and last_good_alerts.json sit directly in Root and inherit its SYSTEM + Administrators
// ACL (setup.ApplyRootACL, (OI)(CI), inheritance from above removed). This locks that placement.
func TestA7_LastGoodAlertsInheritsRootACLLikeSecrets(t *testing.T) {
	p := paths.New(filepath.Join(t.TempDir(), "AAM"), t.TempDir())
	for _, f := range []string{p.LastGoodAlerts(), p.Secrets(), p.Config(), p.DB()} {
		if filepath.Dir(f) != p.Root {
			t.Errorf("%s is not directly in Root %s", f, p.Root)
		}
	}
}

// TestPTH001_RegistryPaths verifies every path method matches 03 s10.1.
func TestPTH001_RegistryPaths(t *testing.T) {
	root := filepath.Join("C:", "ProgramData", "AAM")
	bin := filepath.Join("C:", "Program Files", "AAM")
	if runtime.GOOS != "windows" {
		root = "/ProgramData/AAM"
		bin = "/Program Files/AAM"
	}
	p := paths.New(root, bin)

	day := time.Date(2026, time.November, 28, 1, 30, 0, 0, time.UTC)

	cases := []struct {
		name string
		got  string
		want string
	}{
		{"AamExe", p.AamExe(), filepath.Join(bin, "aam.exe")},
		{"RcloneExe", p.RcloneExe(), filepath.Join(bin, "rclone.exe")},
		{"AamExePrev", p.AamExePrev(), filepath.Join(bin, "aam.exe.prev")},
		{"RcloneExePrev", p.RcloneExePrev(), filepath.Join(bin, "rclone.exe.prev")},
		{"Licenses", p.Licenses(), filepath.Join(bin, "THIRD_PARTY_LICENSES.txt")},
		{"Config", p.Config(), filepath.Join(root, "config.toml")},
		{"ConfigBak", p.ConfigBak(), filepath.Join(root, "config.toml.bak")},
		{"ConfigTmp", p.ConfigTmp(), filepath.Join(root, "config.toml.tmp")},
		{"Secrets", p.Secrets(), filepath.Join(root, "secrets.dpapi")},
		{"DB", p.DB(), filepath.Join(root, "aam.db")},
		{"RunDir", p.RunDir(), filepath.Join(root, "run")},
		{"Lock", p.Lock(), filepath.Join(root, "run", "backup.lock")},
		{"Heartbeat", p.Heartbeat(), filepath.Join(root, "run", "heartbeat")},
		{"MaintenanceFlag", p.MaintenanceFlag(), filepath.Join(root, "run", "maintenance.flag")},
		{"WatchdogState", p.WatchdogState(), filepath.Join(root, "run", "watchdog_state.json")},
		{"LogsDir", p.LogsDir(), filepath.Join(root, "logs")},
		{"RunLogsDir", p.RunLogsDir(), filepath.Join(root, "run_logs")},
		{"TLSDir", p.TLSDir(), filepath.Join(root, "tls")},
		{"TLSCert", p.TLSCert(), filepath.Join(root, "tls", "server.crt")},
		{"TLSKey", p.TLSKey(), filepath.Join(root, "tls", "server.key")},
		{"LastGoodAlerts", p.LastGoodAlerts(), filepath.Join(root, "last_good_alerts.json")},
		{"SupportDir", p.SupportDir(), filepath.Join(root, "support")},
		{"DBBackup", p.DBBackup(day), filepath.Join(root, "aam.db.bak-2026-11-28")},
		{"PreMigration", p.PreMigration(1), filepath.Join(root, "aam.pre-001.db")},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

// TestPTH002_DatedNamesIST verifies UTC timestamps are converted to IST before formatting.
func TestPTH002_DatedNamesIST(t *testing.T) {
	// 2026-11-27T20:00Z == 2026-11-28T01:30:00+05:30 (crosses midnight into 2026-11-28 in IST)
	utcTime := time.Date(2026, time.November, 27, 20, 0, 0, 0, time.UTC)
	root := t.TempDir()
	p := paths.New(root, filepath.Join(root, "bin"))

	if got, want := p.DBBackup(utcTime), filepath.Join(root, "aam.db.bak-2026-11-28"); got != want {
		t.Errorf("DBBackup = %q, want %q", got, want)
	}
	if got, want := p.DBCorrupt(utcTime), filepath.Join(root, "aam.db.corrupt-20261128-013000"); got != want {
		t.Errorf("DBCorrupt = %q, want %q", got, want)
	}
	if got, want := p.AppLog(utcTime), filepath.Join(root, "logs", "aam-2026-11-28.jsonl"); got != want {
		t.Errorf("AppLog = %q, want %q", got, want)
	}
	if got, want := p.WatchdogLog(utcTime), filepath.Join(root, "logs", "watchdog-2026-11-28.jsonl"); got != want {
		t.Errorf("WatchdogLog = %q, want %q", got, want)
	}
	if got, want := p.SupportZip(utcTime), filepath.Join(root, "support", "aam-support-20261128-013000.zip"); got != want {
		t.Errorf("SupportZip = %q, want %q", got, want)
	}
}

// TestPTH003_PreMigration verifies 3-digit zero-padded formatting and panic bounds.
func TestPTH003_PreMigration(t *testing.T) {
	root := t.TempDir()
	p := paths.New(root, filepath.Join(root, "bin"))

	for _, tc := range []struct {
		n    int
		want string
	}{
		{1, "aam.pre-001.db"},
		{12, "aam.pre-012.db"},
		{999, "aam.pre-999.db"},
	} {
		got := p.PreMigration(tc.n)
		if got != filepath.Join(root, tc.want) {
			t.Errorf("PreMigration(%d) = %q, want %q", tc.n, got, filepath.Join(root, tc.want))
		}
	}

	for _, bad := range []int{0, -1, 1000} {
		func(n int) {
			defer func() {
				if recover() == nil {
					t.Errorf("PreMigration(%d) did not panic", n)
				}
			}()
			_ = p.PreMigration(n)
		}(bad)
	}
}

// TestPTH004_TestseamsOverrides verifies AAM_HOME and AAM_TOOL_RCLONE are honoured
// only when built with -tags testseams, and ignored in release builds.
func TestPTH004_TestseamsOverrides(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-specific release vs testseams override check")
	}
	// Avoid infinite recursion when invoked as the child test process.
	if os.Getenv("AAM_PTH004_CHILD") == "1" {
		wantHonoured := os.Getenv("AAM_PTH004_EXPECT_HONOURED") == "1"
		fakeHome := os.Getenv("AAM_HOME")
		fakeRclone := os.Getenv("AAM_TOOL_RCLONE")

		p, err := paths.Resolve()
		if err != nil {
			t.Fatalf("Resolve() error: %v", err)
		}
		if wantHonoured {
			if p.Root != fakeHome {
				t.Fatalf("testseams Resolve().Root = %q, want %q", p.Root, fakeHome)
			}
			if p.RcloneExe() != fakeRclone {
				t.Fatalf("testseams RcloneExe() = %q, want %q", p.RcloneExe(), fakeRclone)
			}
		} else {
			if p.Root == fakeHome {
				t.Fatalf("release Resolve().Root honoured AAM_HOME (%q)", fakeHome)
			}
			if p.RcloneExe() == fakeRclone {
				t.Fatalf("release RcloneExe() honoured AAM_TOOL_RCLONE (%q)", fakeRclone)
			}
		}
		return
	}

	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	fakeHome := t.TempDir()
	fakeRclone := filepath.Join(t.TempDir(), "fakerclone.exe")

	for _, tc := range []struct {
		name     string
		tags     string
		honoured string
	}{
		{"without_testseams", "", "0"},
		{"with_testseams", "testseams", "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"test"}
			if tc.tags != "" {
				args = append(args, "-tags", tc.tags)
			}
			args = append(args, "-run", "^TestPTH004_TestseamsOverrides$", ".")
			cmd := exec.Command("go", args...)
			cmd.Env = append(os.Environ(),
				"AAM_PTH004_CHILD=1",
				"AAM_PTH004_EXPECT_HONOURED="+tc.honoured,
				"AAM_HOME="+fakeHome,
				"AAM_TOOL_RCLONE="+fakeRclone,
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go %s failed: %v\n%s", strings.Join(args, " "), err, out)
			}
		})
	}
}

// TestPTH010_ResolveNonWindows verifies AAM_HOME handling on non-Windows OSes.
func TestPTH010_ResolveNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-Windows Resolve test")
	}
	t.Setenv("AAM_HOME", "")
	if _, err := paths.Resolve(); !errors.Is(err, paths.ErrNoHome) {
		t.Fatalf("Resolve() with empty AAM_HOME = %v, want ErrNoHome", err)
	}

	home := t.TempDir()
	t.Setenv("AAM_HOME", home)
	p, err := paths.Resolve()
	if err != nil {
		t.Fatalf("Resolve() error: %v", err)
	}
	if p.Root != home || p.Bin != filepath.Join(home, "bin") {
		t.Fatalf("Resolve() = %+v, want Root=%q Bin=%q", p, home, filepath.Join(home, "bin"))
	}
}

// TestPTH011_ResolveWindowsProgramData verifies ErrNoProgramData when ProgramData is empty or relative.
func TestPTH011_ResolveWindowsProgramData(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Resolve test")
	}
	t.Setenv("AAM_HOME", "")
	for _, bad := range []string{"", "relative\\path"} {
		t.Setenv("ProgramData", bad)
		_, err := paths.Resolve()
		if !errors.Is(err, paths.ErrNoProgramData) {
			t.Fatalf("Resolve() with ProgramData=%q got err=%v, want ErrNoProgramData", bad, err)
		}
	}

	pd := t.TempDir()
	t.Setenv("ProgramData", pd)
	p, err := paths.Resolve()
	if err != nil {
		t.Fatalf("Resolve() with valid ProgramData error: %v", err)
	}
	if want := filepath.Join(pd, "AAM"); p.Root != want {
		t.Fatalf("Resolve().Root = %q, want %q", p.Root, want)
	}
	if !filepath.IsAbs(p.Bin) {
		t.Fatalf("Resolve().Bin = %q, want absolute path", p.Bin)
	}
}

// TestPTH016_EnsureDirs verifies EnsureDirs creates the 5 required directories and is idempotent.
func TestPTH016_EnsureDirs(t *testing.T) {
	root := t.TempDir()
	p := paths.New(root, filepath.Join(root, "bin"))

	for i := 0; i < 2; i++ {
		if err := p.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs() pass %d failed: %v", i+1, err)
		}
	}

	for _, dir := range []string{
		p.RunDir(),
		p.LogsDir(),
		p.RunLogsDir(),
		p.TLSDir(),
		p.SupportDir(),
	} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("Stat(%q) failed: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", dir)
		}
	}
}
