package winsys

import (
	"context"
	"errors"
	"net"
	"syscall"
)

// WNet is the network-share connect surface used by the NAS leg (spec 21 s3.2, 12).
// The real implementation wraps WNetAddConnection2 / WNetCancelConnection2; tests use
// testsupport/fakewin, which is scripted by the Win32 error code.
type WNet interface {
	Add(remote, user, password string, explicit bool) error
	Cancel(remote string, force bool) error
}

// Ports is the TCP reachability surface (nas 445 probe, restore, doctor). The real
// implementation is a net.Dialer; the fake is a scripted open/closed sequence.
type Ports interface {
	Dial(ctx context.Context, network, addr string) (net.Conn, error)
}

// DiskFree reports free bytes available to the caller for a local or UNC path
// (spec 21 s3, DiskFreeBytes).
type DiskFree interface {
	DiskFreeBytes(path string) (int64, error)
}

// ARP maps an IPv4 address to its MAC address ("AA:BB:CC:DD:EE:FF") (spec 21 s3, SendARP).
type ARP interface {
	SendARP(ip net.IP) (string, error)
}

// ErrnoOf returns the Win32 error code wrapped anywhere in err's chain (spec 21 s3).
// ok is false when no syscall.Errno is present.
func ErrnoOf(err error) (uint32, bool) {
	var en syscall.Errno
	if errors.As(err, &en) {
		return uint32(en), true
	}
	return 0, false
}
