package winsys

import (
	"strings"
	"time"
)

// BootIDTolerance is the maximum allowed drift between two BootTime computations on the same boot (21 s3).
const BootIDTolerance = 120 * time.Second

// SameBoot reports whether two RFC3339 boot_id timestamps represent the same OS boot.
func SameBoot(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	if errA != nil || errB != nil {
		return false
	}
	diff := ta.Sub(tb)
	if diff < 0 {
		diff = -diff
	}
	return diff <= BootIDTolerance
}

// DifferentBoot reports whether two boot_id values are two different OS boots: both parse and they differ by more
// than BootIDTolerance. A value that is empty or does not parse is never "different" (P219: the caller then keeps
// the safer reading, a crash). boot_id is rounded to the minute, so one boot can give values up to a minute apart.
func DifferentBoot(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	if errA != nil || errB != nil {
		return false
	}
	diff := ta.Sub(tb)
	if diff < 0 {
		diff = -diff
	}
	return diff > BootIDTolerance
}

// systemTools maps each allow-listed tool to its file below the Windows system folder
// (%SystemRoot%\System32). Tools are always started by this full path, never by bare name, so a
// file of the same name in the working folder or on PATH is never run (finding B12).
var systemTools = map[string]string{
	"icacls":      `icacls.exe`,
	"netsh":       `netsh.exe`,
	"schtasks":    `schtasks.exe`,
	"shutdown":    `shutdown.exe`,
	"eventcreate": `eventcreate.exe`,
	"vssadmin":    `vssadmin.exe`,
	"powershell":  `WindowsPowerShell\v1.0\powershell.exe`,
	"w32tm":       `w32tm.exe`, // read-only status query (timesvc.go)
	"wevtutil":    `wevtutil.exe`, // read-only query of the AAM Event Log entries (support bundle, F1)
}

// AllowedTool reports whether name is in the RunSystemTool allow-list.
func AllowedTool(name string) bool {
	_, ok := systemTools[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

// systemToolPath returns the full path of an allow-listed tool below sysDir (the System32 folder).
func systemToolPath(sysDir, name string) (string, bool) {
	rel, ok := systemTools[strings.ToLower(strings.TrimSpace(name))]
	if !ok || sysDir == "" {
		return "", false
	}
	return strings.TrimRight(sysDir, `\`) + `\` + rel, true
}

// AllowedRight reports whether right is in the LSA/privilege allow-list.
func AllowedRight(right string) bool {
	switch right {
	case "SeServiceLogonRight", "SeBackupPrivilege", "SeDenyInteractiveLogonRight", "SeDenyRemoteInteractiveLogonRight":
		return true
	default:
		return false
	}
}

// BinaryPathName builds the service command line: the executable path quoted when it has spaces (so a path such
// as C:\Program Files\AAMam.exe cannot be read as C:\Program), then each argument escaped the same way.
func BinaryPathName(exe string, args []string) string {
	q := func(v string) string {
		if v == "" || strings.ContainsAny(v, " 	") {
			return `"` + v + `"`
		}
		return v
	}
	b := q(exe)
	for _, a := range args {
		b += " " + q(a)
	}
	return b
}

// ParseFirewallRule parses `netsh advfirewall firewall show rule name=...` output into FirewallRuleInfo.
func ParseFirewallRule(stdout string) FirewallRuleInfo {
	info := FirewallRuleInfo{Exists: true}
	for _, line := range strings.Split(stdout, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch {
		case strings.EqualFold(key, "Enabled"):
			info.Enabled = strings.EqualFold(val, "Yes")
		case strings.EqualFold(key, "Protocol"):
			info.Protocol = val
		case strings.EqualFold(key, "LocalPort"):
			info.LocalPort = val
		case strings.EqualFold(key, "RemoteIP"):
			info.RemoteIP = val
		}
	}
	return info
}
