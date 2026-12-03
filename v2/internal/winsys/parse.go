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

// AllowedTool reports whether name is in the RunSystemTool allow-list.
func AllowedTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "icacls", "netsh", "schtasks", "shutdown", "eventcreate":
		return true
	default:
		return false
	}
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
