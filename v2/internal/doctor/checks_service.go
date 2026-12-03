package doctor

// Service checks (spec s6.2 rows 10-15, 17): account rights, the AamBackup service, heartbeat, the watchdog task,
// the Event Log source, the dashboard firewall rule and the fixed-address check. Reads only.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/sched"
	"aam/internal/winsys"
)

// serviceInfo reads the live service state. A missing service is reported as StateNotInstalled, not an error.
func (rs *runState) serviceInfo() (winsys.ServiceInfo, error) {
	return rs.d.Win.QueryService(winsys.ServiceName)
}

// ---- row 10: backup_privilege ----

// checkBackupPrivilege: the service runs as Local System, which always holds SeBackupPrivilege and the logon
// right, so there is nothing to look up. The row passes when the installed account is Local System.
func checkBackupPrivilege(_ context.Context, rs *runState) Check {
	cfg, err := rs.d.Win.QueryServiceConfig(winsys.ServiceName)
	if err != nil {
		if errors.Is(err, winsys.ErrNotInstalled) {
			return failf("service %s is not installed: run aam install", winsys.ServiceName)
		}
		return warnf("could not read the account of %s (%v)", winsys.ServiceName, err)
	}
	if !isLocalSystem(cfg.Account) {
		return failf("service runs as %s, so it may lack SeBackupPrivilege: run aam install to set Local System", cfg.Account)
	}
	return passf("service runs as Local System, which holds SeBackupPrivilege")
}

// isLocalSystem reports whether the SCM account name means Local System. SCM returns "LocalSystem"; the tool
// forms "NT AUTHORITY\SYSTEM" and "SYSTEM" are accepted too.
func isLocalSystem(account string) bool {
	switch strings.ToLower(account) {
	case "localsystem", `nt authority\system`, "system":
		return true
	}
	return false
}

// ---- row 11: service ----

func checkService(_ context.Context, rs *runState) Check {
	info, err := rs.serviceInfo()
	if err != nil {
		return warnf("could not query service %s (%v)", winsys.ServiceName, err)
	}
	if info.State == winsys.StateNotInstalled {
		return failf("service %s is not installed: run aam install", winsys.ServiceName)
	}
	cfg, err := rs.d.Win.QueryServiceConfig(winsys.ServiceName)
	if err != nil {
		if errors.Is(err, winsys.ErrNotInstalled) {
			return failf("service %s is not installed: run aam install", winsys.ServiceName)
		}
		return warnf("could not read the configuration of %s (%v)", winsys.ServiceName, err)
	}
	if !isLocalSystem(cfg.Account) {
		return failf("service runs as %s, expected %s: run aam install", cfg.Account, winsys.ServiceAccount)
	}
	if cfg.StartType == "disabled" || info.StartType == "disabled" {
		return failf("service %s is disabled: run aam install", winsys.ServiceName)
	}

	var warns []string
	switch info.State {
	case winsys.StateRunning:
	case winsys.StateStopped:
		warns = append(warns, "service stopped (the watchdog will start it)")
	default:
		warns = append(warns, "service is in a transitional state")
	}
	if cfg.StartType != "automatic" {
		warns = append(warns, fmt.Sprintf("start type is %s, expected automatic", cfg.StartType))
	} else if !cfg.Delayed {
		warns = append(warns, "automatic start is not delayed")
	}
	if !recoveryMatches(cfg.Recovery) {
		warns = append(warns, "recovery actions differ from setup (restart after 1, 5 and 15 min, then no action)")
	}
	if !cfg.FailureActionsOnNonCrash {
		warns = append(warns, "recovery does not cover non-crash failures")
	}
	if len(warns) > 0 {
		return warnf("%s", strings.Join(warns, "; "))
	}
	return passf("installed as %s, automatic delayed start, running", winsys.ServiceAccount)
}

// recoveryMatches is the s6.2 row 11 recovery shape (P94): restart after 1, 5 and 15 minutes, then no action.
// Windows may report the actions padded to a fixed count, so only the first four are compared and any extra
// action must also be "none".
func recoveryMatches(actions []winsys.RecoveryAction) bool {
	want := []winsys.RecoveryAction{
		{Type: "restart", Delay: 1 * time.Minute},
		{Type: "restart", Delay: 5 * time.Minute},
		{Type: "restart", Delay: 15 * time.Minute},
		{Type: "none"},
	}
	if len(actions) < len(want) {
		return false
	}
	for i, a := range actions {
		if i < len(want) {
			if a.Type != want[i].Type || (a.Type == "restart" && a.Delay != want[i].Delay) {
				return false
			}
		} else if a.Type != "none" {
			return false
		}
	}
	return true
}

// ---- row 12: heartbeat ----

func checkHeartbeat(_ context.Context, rs *runState) Check {
	info, err := rs.serviceInfo()
	if err != nil {
		return skipf("service state unknown (%v)", err)
	}
	if info.State != winsys.StateRunning {
		return skipf("service not running")
	}
	hb, err := sched.ReadHeartbeat(rs.d.Paths)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return failf("no heartbeat file: the service is running but has not written one")
		}
		return failf("heartbeat file cannot be read (%v)", err)
	}
	ts := hb.At
	age := rs.now().Sub(ts)
	switch {
	case age < 0:
		return warnf("heartbeat is in the future: check the Windows clock")
	case age < 3*TickInterval:
		return passf("heartbeat %s old", humanAge(age))
	case age <= HeartbeatStaleKill:
		return warnf("heartbeat is %s old: the service may be stuck", humanAge(age))
	default:
		return failf("heartbeat is %s old: the watchdog will kill the service", humanAge(age))
	}
}

// humanAge prints a duration for a one-line message.
func humanAge(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
}

// ---- row 13: watchdog_task ----

func checkWatchdogTask(_ context.Context, rs *runState) Check {
	task, err := rs.d.Win.QueryTask(winsys.TaskName)
	if err != nil {
		return warnf("could not query task %s (%v)", winsys.TaskName, err)
	}
	if !task.Exists {
		return failf("task %s is missing: run aam install", winsys.TaskName)
	}
	if !task.Enabled {
		return failf("task %s is disabled: run aam install", winsys.TaskName)
	}
	if !strings.EqualFold(task.User, "SYSTEM") && !strings.EqualFold(task.User, "S-1-5-18") && !strings.EqualFold(task.User, `NT AUTHORITY\SYSTEM`) {
		return failf("task %s runs as %s, not SYSTEM: run aam install", winsys.TaskName, task.User)
	}
	var warns []string
	if task.RepeatEvery != WatchdogEvery {
		warns = append(warns, "repeat interval differs from 10 min")
	}
	if task.BootDelay != WatchdogBootDelay {
		warns = append(warns, "boot trigger delay differs from 5 min")
	}
	if task.MultiplePolicy != "IgnoreNew" {
		warns = append(warns, "parallel instances are allowed")
	}

	lastRun, ok := watchdogLastRun(rs)
	switch {
	case !ok:
		warns = append(warns, "watchdog has never run (no usable watchdog_state.json)")
	case rs.now().Sub(lastRun) > 2*WatchdogEvery:
		warns = append(warns, fmt.Sprintf("watchdog last ran %s ago: the task is not firing", humanAge(rs.now().Sub(lastRun))))
	}
	if len(warns) > 0 {
		return warnf("%s", strings.Join(warns, "; "))
	}
	return passf("task enabled as SYSTEM, every 10 min; last run %s ago", humanAge(rs.now().Sub(lastRun)))
}

// watchdogLastRun reads last_run from watchdog_state.json (the file the watchdog writes each run).
func watchdogLastRun(rs *runState) (time.Time, bool) {
	raw, err := os.ReadFile(rs.d.Paths.WatchdogState())
	if err != nil {
		return time.Time{}, false
	}
	var st struct {
		LastRun string `json:"last_run"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return time.Time{}, false
	}
	t, err := buildinfo.ParseTS(st.LastRun)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// ---- row 14: event_source ----

func checkEventSource(_ context.Context, rs *runState) Check {
	ok, err := rs.d.Win.EventSourceRegistered(winsys.EventSource)
	if err != nil {
		return warnf("could not read the Event Log source %s (%v)", winsys.EventSource, err)
	}
	if !ok {
		return failf("Event Log source %s is not registered: run aam install", winsys.EventSource)
	}
	return passf("Event Log source %s registered", winsys.EventSource)
}

// ---- row 15: firewall ----

func checkFirewall(_ context.Context, rs *runState) Check {
	cfg, _ := rs.configUsable()
	host, port, err := net.SplitHostPort(cfg.Dashboard.Listen)
	if err != nil {
		return warnf("dashboard.listen is not host:port: correct it in config.toml")
	}
	if host == "127.0.0.1" || host == "localhost" || host == "::1" {
		return passf("dashboard listens on loopback only: no firewall rule needed")
	}
	fw, err := rs.d.Win.QueryFirewall(winsys.FirewallRule)
	if err != nil {
		return warnf("could not read firewall rule %s (%v)", winsys.FirewallRule, err)
	}
	if !fw.Exists {
		return failf("firewall rule %s is missing: run aam install", winsys.FirewallRule)
	}
	if !fw.Enabled {
		return failf("firewall rule %s is disabled: run aam install", winsys.FirewallRule)
	}
	if !strings.EqualFold(fw.Protocol, "TCP") || fw.LocalPort != port {
		return failf("firewall rule port %s differs from dashboard.listen port %s: run aam install", fw.LocalPort, port)
	}
	if !strings.EqualFold(fw.RemoteIP, "LocalSubnet") {
		return warnf("firewall remote scope is %s, expected LocalSubnet: run aam install", fw.RemoteIP)
	}
	return passf("firewall rule open on TCP %s for the local subnet", port)
}

// ---- row 17: network_address ----

func checkNetworkAddress(_ context.Context, rs *runState) Check {
	ips, err := rs.d.Win.LocalIPv4s()
	if err != nil || len(ips) == 0 {
		return skipf("cannot determine the primary IPv4 address")
	}
	dhcp, err := rs.d.Win.DHCPEnabled(ips[0])
	if err != nil {
		return skipf("cannot determine the adapter configuration (%v)", err)
	}
	if dhcp {
		return warnf("primary IPv4 %s comes from DHCP: recommend a fixed IP or DHCP reservation", ips[0])
	}
	return passf("primary IPv4 %s is static", ips[0])
}
