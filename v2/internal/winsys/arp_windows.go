//go:build windows

package winsys

import (
	"fmt"
	"net"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	errBadNetName = 67   // ERROR_BAD_NET_NAME: the address did not answer
	errNotFound   = 1168 // ERROR_NOT_FOUND
)

var (
	iphlpapi    = windows.NewLazySystemDLL("iphlpapi.dll")
	procSendARP = iphlpapi.NewProc("SendARP")
)

// SendARP resolves an IPv4 address on the local subnet to its MAC address via iphlpapi SendARP.
// An address that is not on this subnet or does not answer returns an error wrapping ErrNotFound
// and the Win32 errno.
func SendARP(ip net.IP) (string, error) {
	dest, err := arpDestination(ip)
	if err != nil {
		return "", err
	}
	if err := procSendARP.Find(); err != nil {
		return "", err
	}
	// ULONG[2] receives the MAC; the length in/out is in bytes.
	var mac [2]uint32
	macLen := uint32(unsafe.Sizeof(mac))
	r1, _, _ := procSendARP.Call(uintptr(dest), 0, uintptr(unsafe.Pointer(&mac[0])), uintptr(unsafe.Pointer(&macLen)))
	if code := uint32(r1); code != 0 {
		if code == errBadNetName || code == errNotFound {
			return "", fmt.Errorf("%w: SendARP %s: %w", ErrNotFound, ip, syscall.Errno(code))
		}
		return "", fmt.Errorf("winsys: SendARP %s: %w", ip, syscall.Errno(code))
	}
	if macLen > uint32(unsafe.Sizeof(mac)) {
		return "", fmt.Errorf("winsys: SendARP %s: reply length %d", ip, macLen)
	}
	return formatMAC(unsafe.Slice((*byte)(unsafe.Pointer(&mac[0])), macLen))
}
