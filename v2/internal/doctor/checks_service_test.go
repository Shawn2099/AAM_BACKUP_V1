package doctor

import (
	"os"
	"testing"
	"time"

	"aam/internal/winsys"
)

// TestDOC023_BackupPrivilege: Local System holds SeBackupPrivilege (PASS); any other account FAILs.
func TestDOC023_BackupPrivilege(t *testing.T) {
	t.Run("local system", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "backup_privilege", Pass)
	})
	t.Run("dedicated account", func(t *testing.T) {
		f := newFixture(t)
		f.win.svcCfg.Account = `.\AamBackupSvc`
		wantRow(t, f.run(true), "backup_privilege", Fail)
	})
}

// TestDOC024_ServiceState: the service row covers installed, running, account, start type, delayed start and the
// non-crash recovery flag.
func TestDOC024_ServiceState(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   State
	}{
		{"correct", func(f *fixture) {}, Pass},
		{"stopped", func(f *fixture) {
			f.win.svcInfo.State = winsys.StateStopped
		}, Warn},
		{"not installed", func(f *fixture) {
			f.win.svcInfo.State = winsys.StateNotInstalled
		}, Fail},
		{"wrong account", func(f *fixture) {
			f.win.svcCfg.Account = `.\AamBackupSvc`
		}, Fail},
		{"old recovery, 3 restarts and no 4th action", func(f *fixture) {
			f.win.svcCfg.Recovery = f.win.svcCfg.Recovery[:3]
		}, Warn},
		{"4th recovery action restarts again", func(f *fixture) {
			f.win.svcCfg.Recovery[3] = winsys.RecoveryAction{Type: "restart", Delay: time.Hour}
		}, Warn},
		{"no recovery actions", func(f *fixture) {
			f.win.svcCfg.Recovery = nil
		}, Warn},
		{"disabled", func(f *fixture) {
			f.win.svcCfg.StartType = "disabled"
			f.win.svcInfo.StartType = "disabled"
		}, Fail},
		{"no delayed start", func(f *fixture) {
			f.win.svcCfg.Delayed = false
			f.win.svcInfo.Delayed = false
		}, Warn},
		{"no non-crash failure flag", func(f *fixture) {
			f.win.svcCfg.FailureActionsOnNonCrash = false
		}, Warn},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			wantRow(t, f.run(true), "service", tc.want)
		})
	}
}

// TestDOC025_Heartbeat: a heartbeat younger than 3 ticks is PASS; between that and HeartbeatStaleKill is WARN;
// older than HeartbeatStaleKill is FAIL; a stopped service is SKIPPED.
func TestDOC025_Heartbeat(t *testing.T) {
	t.Run("age 1 min", func(t *testing.T) {
		f := newFixture(t)
		f.writeHeartbeat(1 * time.Minute)
		wantRow(t, f.run(true), "heartbeat", Pass)
	})
	t.Run("age 20 min", func(t *testing.T) {
		f := newFixture(t)
		f.writeHeartbeat(20 * time.Minute)
		wantRow(t, f.run(true), "heartbeat", Warn)
	})
	t.Run("age 31 min", func(t *testing.T) {
		f := newFixture(t)
		f.writeHeartbeat(31 * time.Minute)
		wantRow(t, f.run(true), "heartbeat", Fail)
	})
	t.Run("missing file fails with a clear message", func(t *testing.T) {
		f := newFixture(t)
		must(t, os.Remove(f.env.Paths.Heartbeat()))
		wantContains(t, wantRow(t, f.run(true), "heartbeat", Fail), "no heartbeat file")
	})
	t.Run("unreadable content fails", func(t *testing.T) {
		for _, body := range []string{"not json", "{}", "2026-12-03T10:00:00+05:30"} {
			f := newFixture(t)
			writeFile(t, f.env.Paths.Heartbeat(), body, time.Time{})
			wantContains(t, wantRow(t, f.run(true), "heartbeat", Fail), "cannot read")
		}
	})
	t.Run("future dated is not stale but reported", func(t *testing.T) {
		f := newFixture(t)
		f.writeHeartbeat(-10 * time.Minute)
		wantContains(t, wantRow(t, f.run(true), "heartbeat", Warn), "after the current time")
	})
	t.Run("service stopped", func(t *testing.T) {
		f := newFixture(t)
		f.win.svcInfo.State = winsys.StateStopped
		f.writeHeartbeat(31 * time.Minute)
		wantRow(t, f.run(true), "heartbeat", Skipped)
	})
}

// TestDOC026_WatchdogTask: the \AAM\Watchdog task is PASS when correct, FAIL when missing or not running as SYSTEM,
// and WARN when its last run is older than 2 x WatchdogEvery.
func TestDOC026_WatchdogTask(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "watchdog_task", Pass)
	})
	t.Run("missing", func(t *testing.T) {
		f := newFixture(t)
		f.win.task.Exists = false
		wantRow(t, f.run(true), "watchdog_task", Fail)
	})
	t.Run("not SYSTEM", func(t *testing.T) {
		f := newFixture(t)
		f.win.task.User = `TESTPC\Administrator`
		wantRow(t, f.run(true), "watchdog_task", Fail)
	})
	t.Run("last run 40 min old", func(t *testing.T) {
		f := newFixture(t)
		f.writeWatchdogState(40 * time.Minute)
		wantRow(t, f.run(true), "watchdog_task", Warn)
	})
}

// TestDOC027_EventSource: the Event Log source is registered (PASS) or not (FAIL).
func TestDOC027_EventSource(t *testing.T) {
	t.Run("registered", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "event_source", Pass)
	})
	t.Run("not registered", func(t *testing.T) {
		f := newFixture(t)
		f.win.eventSource = false
		wantRow(t, f.run(true), "event_source", Fail)
	})
}

// TestDOC028_Firewall: the dashboard rule is PASS when correct; WARN when the remote scope is Any; FAIL when the
// rule is missing or the port differs; PASS "loopback only" when the dashboard listens on 127.0.0.1.
func TestDOC028_Firewall(t *testing.T) {
	t.Run("rule ok", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(true), "firewall", Pass)
	})
	t.Run("remote scope Any", func(t *testing.T) {
		f := newFixture(t)
		f.win.fw.RemoteIP = "Any"
		wantRow(t, f.run(true), "firewall", Warn)
	})
	t.Run("rule missing", func(t *testing.T) {
		f := newFixture(t)
		f.win.fw.Exists = false
		wantRow(t, f.run(true), "firewall", Fail)
	})
	t.Run("port mismatch", func(t *testing.T) {
		f := newFixture(t)
		f.win.fw.LocalPort = "9999"
		wantRow(t, f.run(true), "firewall", Fail)
	})
	t.Run("loopback only", func(t *testing.T) {
		f := newFixture(t)
		f.cfg.Dashboard.Listen = "127.0.0.1:8443"
		f.win.fw.Exists = false
		c := wantRow(t, f.run(true), "firewall", Pass)
		wantContains(t, c, "loopback")
	})
}

// TestDOC030_NetworkAddress: a static IPv4 is PASS; a DHCP adapter is WARN (recommend a fixed IP); an address that
// cannot be determined is SKIPPED.
func TestDOC030_NetworkAddress(t *testing.T) {
	t.Run("static", func(t *testing.T) {
		f := newFixture(t)
		f.win.dhcp = false
		wantRow(t, f.run(true), "network_address", Pass)
	})
	t.Run("DHCP", func(t *testing.T) {
		f := newFixture(t)
		f.win.dhcp = true
		wantRow(t, f.run(true), "network_address", Warn)
	})
	t.Run("cannot determine", func(t *testing.T) {
		f := newFixture(t)
		f.win.ipErr = errBoom
		wantRow(t, f.run(true), "network_address", Skipped)
	})
}
