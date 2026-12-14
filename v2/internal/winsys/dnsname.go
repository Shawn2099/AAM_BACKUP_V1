package winsys

import "strings"

// PickDNSName chooses the host name for a dashboard address: the full DNS name when Windows gave one, else the
// computer name. The NetBIOS computer name is cut to 15 characters, so it is the last choice.
func PickDNSName(computer, fqdn string) string {
	if f := strings.TrimSpace(fqdn); f != "" {
		return f
	}
	return strings.TrimSpace(computer)
}
