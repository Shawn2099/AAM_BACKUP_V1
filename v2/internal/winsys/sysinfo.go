package winsys

import (
	"fmt"
	"net"
	"strings"
)

// Registry locations (relative to HKEY_LOCAL_MACHINE) read by the doctor host checks.
const (
	eventLogApplicationKey = `SYSTEM\CurrentControlSet\Services\EventLog\Application`
	tcpipInterfacesKey     = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces`
)

// EventSourceKey returns the registry path (relative to HKLM) of the Application Event Log key for source.
// A source name that could escape that key (empty, or containing a path separator) is rejected.
func EventSourceKey(source string) (string, error) {
	if source == "" || strings.ContainsAny(source, `\/`) {
		return "", fmt.Errorf("winsys: invalid event source name %q", source)
	}
	return eventLogApplicationKey + `\` + source, nil
}

// IPListContains reports whether any textual address in values is the same IP as ip.
func IPListContains(values []string, ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, v := range values {
		if p := net.ParseIP(strings.TrimSpace(v)); p != nil && p.Equal(ip) {
			return true
		}
	}
	return false
}

// FormatOSVersion renders the RtlGetVersion numbers, e.g. "Windows 11 10.0.26300". Build 22000 and later is Windows 11.
func FormatOSVersion(major, minor, build uint32) string {
	name := "Windows"
	if major == 10 && build >= 22000 {
		name = "Windows 11"
	} else if major == 10 {
		name = "Windows 10"
	}
	return fmt.Sprintf("%s %d.%d.%d", name, major, minor, build)
}
