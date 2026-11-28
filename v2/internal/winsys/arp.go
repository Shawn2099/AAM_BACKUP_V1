package winsys

import (
	"encoding/binary"
	"fmt"
	"net"
)

// arpDestination returns the IPAddr value SendARP expects: the four IPv4 octets in
// memory (network) order. Only IPv4 is accepted; a hostname must be resolved by the caller.
func arpDestination(ip net.IP) (uint32, error) {
	v4 := ip.To4()
	if v4 == nil {
		return 0, fmt.Errorf("winsys: SendARP needs an IPv4 address, got %v", ip)
	}
	return binary.LittleEndian.Uint32(v4), nil
}

// formatMAC renders a 6-byte hardware address as upper-case colon-separated hex.
func formatMAC(b []byte) (string, error) {
	if len(b) != 6 {
		return "", fmt.Errorf("winsys: MAC address has %d bytes, want 6", len(b))
	}
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", b[0], b[1], b[2], b[3], b[4], b[5]), nil
}
