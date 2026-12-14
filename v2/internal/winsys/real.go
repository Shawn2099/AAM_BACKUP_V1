package winsys

import (
	"context"
	"net"
	"time"
)

// defaultPortDialTimeout bounds a TCP reachability dial when RealPorts.Timeout is zero.
const defaultPortDialTimeout = 5 * time.Second

// RealWNet is the production WNet surface (spec 21 s3.2). It delegates to the Win32 calls.
type RealWNet struct{}

// Add connects remote with WNetAddConnection2W (no persistence).
func (RealWNet) Add(remote, user, password string, explicit bool) error {
	return WNetAddConnection(remote, user, password, explicit)
}

// Cancel disconnects remote with WNetCancelConnection2W.
func (RealWNet) Cancel(remote string, force bool) error {
	return WNetCancelConnection(remote, force)
}

// RealPorts is the production TCP reachability surface: a net.Dialer with a timeout.
type RealPorts struct {
	// Timeout bounds one dial; zero means defaultPortDialTimeout.
	Timeout time.Duration
}

// Dial opens a connection to addr, honouring ctx and the dial timeout.
func (p RealPorts) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = defaultPortDialTimeout
	}
	d := net.Dialer{Timeout: timeout}
	return d.DialContext(ctx, network, addr)
}

// RealDiskFree is the production free-space surface.
type RealDiskFree struct{}

// DiskFreeBytes reports the bytes free to the caller for a local or UNC path.
func (RealDiskFree) DiskFreeBytes(path string) (int64, error) { return DiskFreeBytes(path) }

// RealARP is the production ARP surface.
type RealARP struct{}

// SendARP resolves an IPv4 address to its MAC address.
func (RealARP) SendARP(ip net.IP) (string, error) { return SendARP(ip) }
