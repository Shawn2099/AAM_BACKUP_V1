package doctor

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/rclone"
	"aam/internal/store"
)

// usersModifyACL is goodACLText plus a write grant to BUILTIN\Users (the bad case for row 7 and the
// "creatable" fixture for row 9).
const usersModifyACL = goodACLText + "         BUILTIN\\Users:(OI)(CI)(M)\n"

// TestDOC006_VersionWarnOnMismatch: an rclone that differs from the pinned version is WARN, and both versions
// appear in the detail.
func TestDOC006_VersionWarnOnMismatch(t *testing.T) {
	f := newFixture(t)
	f.rcVer = "v1.75.0"
	cs := f.run(true)

	c := wantRow(t, cs, "version", Warn)
	wantContains(t, c, "v1.75.0", rclone.RcloneVersion)
}

// TestDOC007_VersionFailWhenMissing: a missing rclone binary (and a failing version call) is FAIL.
func TestDOC007_VersionFailWhenMissing(t *testing.T) {
	f := newFixture(t)
	must(t, os.Remove(f.env.Paths.RcloneExe()))
	f.rcErr = errBoom
	cs := f.run(true)

	wantRow(t, cs, "version", Fail)
}

// TestDOC008_ConfigUnknownKeyFail: an unknown key is FAIL with its line; a row that needs config is SKIPPED, and
// rows that do not need config still run.
func TestDOC008_ConfigUnknownKeyFail(t *testing.T) {
	f := newFixture(t)
	f.cfg = nil
	f.problems = []config.Problem{{Key: "unknown_key", Line: 12, Severity: config.SevError, Code: "CFG-UNKNOWN", Msg: "unknown key"}}
	cs := f.run(true)

	c := wantRow(t, cs, "config", Fail)
	wantContains(t, c, "12", "unknown_key")
	wantRow(t, cs, "last_good_alerts", Skipped)
	if s := row(t, cs, "service").State; s == Skipped {
		t.Errorf("service SKIPPED with an invalid config; service does not need config (s10)")
	}
}

// TestDOC009_ConfigSecretFail: a secret written in config.toml is FAIL and the text names the key and the command.
func TestDOC009_ConfigSecretFail(t *testing.T) {
	f := newFixture(t)
	f.problems = []config.Problem{{
		Key: "smtp_password", Line: 7, Severity: config.SevError, Code: "CFG-SECRET",
		Msg: "secret value must not be in config.toml",
	}}
	cs := f.run(true)

	c := wantRow(t, cs, "config", Fail)
	wantContains(t, c, "smtp_password", "aam set-secret")
}

// TestDOC010_ConfigWarningWarn: a validation warning (overlapping heavy windows) is WARN and is listed.
func TestDOC010_ConfigWarningWarn(t *testing.T) {
	f := newFixture(t)
	f.problems = []config.Problem{{
		Key: "jobs", Severity: config.SevWarning, Code: "CFG-WARN-OVERLAP",
		Msg: "heavy-job windows overlap between cloud and nas",
	}}
	cs := f.run(true)

	c := wantRow(t, cs, "config", Warn)
	wantContains(t, c, "overlap")
}

// TestDOC011_SecretsUnreadableFail: an undecryptable secrets.dpapi is FAIL with AAM-SYS-14.
func TestDOC011_SecretsUnreadableFail(t *testing.T) {
	f := newFixture(t)
	must(t, os.WriteFile(f.env.Paths.Secrets(), []byte("not an encrypted blob"), 0o600))
	cs := f.run(true)

	c := wantRow(t, cs, "secrets", Fail)
	wantContains(t, c, "AAM-SYS-14")
}

// TestDOC012_NASPasswordOptionalWithServiceIdentity: nas.username empty and no nas_password is PASS.
func TestDOC012_NASPasswordOptionalWithServiceIdentity(t *testing.T) {
	f := newFixture(t)
	f.cfg.NAS = &config.NAS{Path: `\\nas01\aam`, Username: ""}
	pl := goodPayload()
	pl.NASPassword = ""
	f.writeSecrets(pl)
	cs := f.run(true)

	wantRow(t, cs, "secrets", Pass)
}

// TestDOC013_NASPasswordRequiredWithUser: nas.username set and no nas_password is FAIL.
func TestDOC013_NASPasswordRequiredWithUser(t *testing.T) {
	f := newFixture(t)
	f.cfg.NAS = &config.NAS{Path: `\\nas01\aam`, Username: "svc_aam"}
	pl := goodPayload()
	pl.NASPassword = ""
	f.writeSecrets(pl)
	cs := f.run(true)

	wantRow(t, cs, "secrets", Fail)
}

// TestDOC014_GCSKeyShapeFail: a gcs_key_json without private_key fails the shape check.
func TestDOC014_GCSKeyShapeFail(t *testing.T) {
	f := newFixture(t)
	pl := goodPayload()
	pl.GCSKeyJSON = `{"type":"service_account","client_email":"aam-test@example-project.iam.gserviceaccount.com","project_id":"example-project"}`
	f.writeSecrets(pl)
	cs := f.run(true)

	wantRow(t, cs, "secrets", Fail)
}

// TestDOC015_DatabaseGoodPass: an opened, migrated database with a fresh backup is PASS.
func TestDOC015_DatabaseGoodPass(t *testing.T) {
	f := newFixture(t)
	cs := f.run(true)

	wantRow(t, cs, "database", Pass)
}

// TestDOC016_DatabaseCorruptFailNoRestore: a corrupt database is FAIL and doctor leaves the files alone (it never
// restores from a backup).
func TestDOC016_DatabaseCorruptFailNoRestore(t *testing.T) {
	f := newFixture(t)
	f.openErr = errors.New("file is not a database")
	dbBefore := readFile(t, f.env.Paths.DB())
	bakBefore := readFile(t, f.env.Paths.DBBackup(fixedNow))

	cs := f.run(true)

	wantRow(t, cs, "database", Fail)
	if string(readFile(t, f.env.Paths.DB())) != string(dbBefore) {
		t.Error("aam.db changed during doctor run")
	}
	if string(readFile(t, f.env.Paths.DBBackup(fixedNow))) != string(bakBefore) {
		t.Error("backup file changed during doctor run")
	}
}

// TestDOC017_DatabaseNewerSchemaWarn: user_version above the newest migration (rolled-back binary) is WARN.
func TestDOC017_DatabaseNewerSchemaWarn(t *testing.T) {
	f := newFixture(t)
	must(t, f.env.DB.ExecWriterForTest(context.Background(), "PRAGMA user_version = 99999"))
	cs := f.run(true)

	wantRow(t, cs, "database", Warn)
}

// TestDOC018_DatabaseRestoredOrNoBackupWarn: a restore within 7 days is WARN, and no backup younger than 3 days
// is WARN. Each is its own case.
func TestDOC018_DatabaseRestoredOrNoBackupWarn(t *testing.T) {
	t.Run("restored recently", func(t *testing.T) {
		f := newFixture(t)
		err := f.env.DB.Write(context.Background(), func(tx *store.Tx) error {
			return tx.SetTime(context.Background(), store.KeyDBRestoredFrom, fixedNow.Add(-2*24*time.Hour))
		})
		must(t, err)
		cs := f.run(true)
		wantRow(t, cs, "database", Warn)
	})
	t.Run("no recent backup", func(t *testing.T) {
		f := newFixture(t)
		must(t, os.Remove(f.env.Paths.DBBackup(fixedNow)))
		cs := f.run(true)
		wantRow(t, cs, "database", Warn)
	})
}

// TestDOC018_NoBackupOnYoungInstallL4 (CLI flow findings 2026-12-04, L4): with no database backup at all, the row is
// WARN only when the install is 3 days old or more, or its install time is unknown; a younger install is PASS.
func TestDOC018_NoBackupOnYoungInstallL4(t *testing.T) {
	cases := []struct {
		name      string
		installed *time.Duration // age of installed_at; nil deletes it
		want      State
	}{
		{"installed 14 h ago", durPtr(14 * time.Hour), Pass},
		{"installed 2 days 23 h ago", durPtr(71 * time.Hour), Pass},
		{"installed 3 days ago", durPtr(72 * time.Hour), Warn},
		{"installed 30 days ago", durPtr(30 * 24 * time.Hour), Warn},
		{"installed_at missing", nil, Warn},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			must(t, os.Remove(f.env.Paths.DBBackup(fixedNow)))
			ctx := context.Background()
			must(t, f.env.DB.Write(ctx, func(tx *store.Tx) error {
				if c.installed == nil {
					return tx.DeleteSetting(ctx, store.KeyInstalledAt)
				}
				return tx.SetTime(ctx, store.KeyInstalledAt, fixedNow.Add(-*c.installed))
			}))
			cs := f.run(true)
			wantRow(t, cs, "database", c.want)
		})
	}
}

func durPtr(d time.Duration) *time.Duration { return &d }

// TestDOC019_RuntimeDisk: free space at 3x, 1.5x and 0.5x of MinFreeRuntimeBytes is PASS, WARN and FAIL.
func TestDOC019_RuntimeDisk(t *testing.T) {
	cases := []struct {
		name string
		free int64
		want State
	}{
		{"3x", 3 * MinFreeRuntimeBytes, Pass},
		{"1.5x", MinFreeRuntimeBytes * 3 / 2, Warn},
		{"0.5x", MinFreeRuntimeBytes / 2, Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.win.diskFree = tc.free
			cs := f.run(true)
			wantRow(t, cs, "runtime_disk", tc.want)
		})
	}
}

// TestDOC020_RootACL: a correct icacls listing is PASS, an extra write principal (Users:M) is FAIL, and an
// inherited ACE is FAIL.
func TestDOC020_RootACL(t *testing.T) {
	t.Run("correct", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "root_acl", Pass)
	})
	t.Run("users modify", func(t *testing.T) {
		f := newFixture(t)
		f.win.acl[f.env.Paths.Root] = usersModifyACL
		wantRow(t, f.run(true), "root_acl", Fail)
	})
	t.Run("inheritance on", func(t *testing.T) {
		f := newFixture(t)
		f.win.acl[f.env.Paths.Root] = strings.Replace(goodACLText,
			`BUILTIN\Administrators:(OI)(CI)(F)`, `BUILTIN\Administrators:(I)(OI)(CI)(F)`, 1)
		wantRow(t, f.run(true), "root_acl", Fail)
	})
}

// TestDOC021_LogFolderReadOnlyFail: a log folder that cannot take a temp file is FAIL. The "run" folder is made a
// plain file, which is the portable way to make it unwritable here.
func TestDOC021_LogFolderReadOnlyFail(t *testing.T) {
	f := newFixture(t)
	must(t, os.RemoveAll(f.env.Paths.RunDir()))
	writeFile(t, f.env.Paths.RunDir(), "not a folder", time.Time{})
	cs := f.run(true)

	wantRow(t, cs, "log_folders", Fail)
}

// TestDOC022_SourceFolder: a missing source path is FAIL; a missing current FY folder that the parent ACL lets us
// create is WARN; a current FY folder that is a junction is FAIL.
func TestDOC022_SourceFolder(t *testing.T) {
	t.Run("missing source path", func(t *testing.T) {
		f := newFixture(t)
		f.cfg.Source.Path = filepath.Join(t.TempDir(), "does-not-exist")
		cs := f.run(true)
		wantRow(t, cs, "source_folder", Fail)
	})
	t.Run("missing current FY folder, creatable", func(t *testing.T) {
		f := newFixture(t)
		cur := fy.Of(fixedNow).Name()
		must(t, os.RemoveAll(filepath.Join(f.env.SourceDir, cur)))
		f.win.acl[f.env.SourceDir] = usersModifyACL
		cs := f.run(true)
		wantRow(t, cs, "source_folder", Warn)
	})
	t.Run("current FY folder is a junction", func(t *testing.T) {
		f := newFixture(t)
		cur := fy.Of(fixedNow).Name()
		curDir := filepath.Join(f.env.SourceDir, cur)
		must(t, os.RemoveAll(curDir))
		target := t.TempDir()
		out, err := exec.Command("cmd", "/c", "mklink", "/J", curDir, target).CombinedOutput()
		if err != nil {
			t.Fatalf("setup: mklink /J: %v: %s", err, out)
		}
		t.Cleanup(func() { _ = os.Remove(curDir) })
		cs := f.run(true)
		wantRow(t, cs, "source_folder", Fail)
	})
}

// TestDOC029_TLSCert: a valid certificate is PASS; expiring in 30 days is WARN; expired is FAIL; a missing
// certificate on a service that never started is SKIPPED; a SAN without any IPv4 is WARN.
func TestDOC029_TLSCert(t *testing.T) {
	ips := []net.IP{net.ParseIP("192.0.2.10")}
	dns := []string{"TESTPC", "testpc.example.test"}

	t.Run("valid", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "tls_cert", Pass)
	})
	t.Run("expiring in 30 days", func(t *testing.T) {
		f := newFixture(t)
		f.writeTLS(fixedNow.Add(30*24*time.Hour), ips, dns)
		wantRow(t, f.run(true), "tls_cert", Warn)
	})
	t.Run("expired", func(t *testing.T) {
		f := newFixture(t)
		f.writeTLS(fixedNow.Add(-24*time.Hour), ips, dns)
		wantRow(t, f.run(true), "tls_cert", Fail)
	})
	t.Run("absent, service never started", func(t *testing.T) {
		f := newFixture(t)
		must(t, os.Remove(f.env.Paths.TLSCert()))
		must(t, os.Remove(f.env.Paths.TLSKey()))
		must(t, os.Remove(f.env.Paths.Heartbeat()))
		wantRow(t, f.run(true), "tls_cert", Skipped)
	})
	t.Run("SAN lacks IPv4", func(t *testing.T) {
		f := newFixture(t)
		f.writeTLS(fixedNow.Add(365*24*time.Hour), nil, dns)
		wantRow(t, f.run(true), "tls_cert", Warn)
	})
}

// TestDOC031_LastGoodAlerts: a last_good_alerts.json newer than config is PASS; older than config is WARN; missing
// while a valid config exists is FAIL.
func TestDOC031_LastGoodAlerts(t *testing.T) {
	t.Run("current", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "last_good_alerts", Pass)
	})
	t.Run("older than config", func(t *testing.T) {
		f := newFixture(t)
		f.writeLastGood(3 * time.Hour) // config.toml is written 2 h before the fixed now
		wantRow(t, f.run(true), "last_good_alerts", Warn)
	})
	t.Run("missing", func(t *testing.T) {
		f := newFixture(t)
		must(t, os.Remove(f.env.Paths.LastGoodAlerts()))
		wantRow(t, f.run(true), "last_good_alerts", Fail)
	})
}

// TestDOC032_ClockOfflineQuick: in quick mode the clock verdict is offline, from the newest started_at and Now.
// Deps.Clock (the online check) is not called.
func TestDOC032_ClockOfflineQuick(t *testing.T) {
	t.Run("offline ok", func(t *testing.T) {
		f := newFixture(t)
		f.seedRunStartedAt(fixedNow.Add(-1 * time.Hour))
		cs := f.run(true)
		wantRow(t, cs, "clock", Pass)
		if n := f.clockCalls.Load(); n != 0 {
			t.Errorf("Deps.Clock called %d times in quick mode", n)
		}
	})
	t.Run("behind newest row", func(t *testing.T) {
		f := newFixture(t)
		f.seedRunStartedAt(fixedNow.Add(10 * time.Minute))
		cs := f.run(true)
		wantRow(t, cs, "clock", Fail)
	})
	t.Run("forward more than 8 days", func(t *testing.T) {
		f := newFixture(t)
		f.seedRunStartedAt(fixedNow.Add(-9 * 24 * time.Hour))
		cs := f.run(true)
		wantRow(t, cs, "clock", Warn)
	})
}

// TestDOC033_ClockOnlineFull: full mode uses the online skew. 1 min is PASS; 11 min is FAIL; an unreachable
// Google is SKIPPED with the offline text in the detail.
func TestDOC033_ClockOnlineFull(t *testing.T) {
	t.Run("skew 1 min", func(t *testing.T) {
		f := newFixture(t)
		f.clock = clockcheck.Result{Kind: clockcheck.KindOK, SkewS: 60, Source: "google"}
		wantRow(t, f.run(false), "clock", Pass)
	})
	t.Run("skew 11 min", func(t *testing.T) {
		f := newFixture(t)
		f.clock = clockcheck.Result{Kind: clockcheck.KindSkewed, SkewS: 660, Source: "google"}
		wantRow(t, f.run(false), "clock", Fail)
	})
	t.Run("google unreachable", func(t *testing.T) {
		f := newFixture(t)
		f.clock = clockcheck.Result{Kind: clockcheck.KindUnverified, Source: "offline", Plausible: true, Reason: "google unreachable"}
		c := wantRow(t, f.run(false), "clock", Skipped)
		wantContains(t, c, "Offline")
	})
}

// TestDOC051_InstalledState: a missing installed_at is FAIL (setup did not finish); a missing cloud baseline is WARN.
func TestDOC051_InstalledState(t *testing.T) {
	t.Run("missing installed_at", func(t *testing.T) {
		f := newFixture(t)
		must(t, f.env.DB.Write(context.Background(), func(tx *store.Tx) error {
			return tx.DeleteSetting(context.Background(), store.KeyInstalledAt)
		}))
		wantRow(t, f.run(true), "installed_state", Fail)
	})
	t.Run("missing baseline_since", func(t *testing.T) {
		f := newFixture(t)
		must(t, f.env.DB.Write(context.Background(), func(tx *store.Tx) error {
			return tx.DeleteSetting(context.Background(), store.KeyBaselineSince("cloud"))
		}))
		wantRow(t, f.run(true), "installed_state", Warn)
	})
}

// TestDOC059_ServiceRunningDBBusy: with a writer holding the database, doctor reads it (PASS), takes no backup
// lock and does not wait for the writer.
func TestDOC059_ServiceRunningDBBusy(t *testing.T) {
	f := newFixture(t)
	f.openReal = true
	ctx := context.Background()
	held := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- f.env.DB.Write(ctx, func(tx *store.Tx) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held

	cs := f.run(true)
	close(release)
	must(t, <-done)

	wantRow(t, cs, "database", Pass)
	if _, err := os.Stat(f.env.Paths.Lock()); err == nil {
		t.Error("doctor created backup.lock")
	}
}
