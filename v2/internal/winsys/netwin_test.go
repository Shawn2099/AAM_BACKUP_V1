//go:build windows

package winsys

import (
	"context"
	"net"
	"regexp"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// wnetCallLimit bounds a WNet call in the tests: the Win32 call cannot be cancelled, so a
// hang is reported as a failure instead of stalling the run.
const wnetCallLimit = 60 * time.Second

// nonexistentShare names a host that does not exist on any network; WNet calls against it
// can only fail and never create a connection.
const nonexistentShare = `\\aam-nosuch-host-test\share`

// defaultGatewayForTest returns the first IPv4 default gateway of an up adapter, or nil.
func defaultGatewayForTest(t *testing.T) net.IP {
	t.Helper()
	size := uint32(15 * 1024)
	var buf []uint64
	for attempt := 0; attempt < 3; attempt++ {
		buf = make([]uint64, (size+7)/8)
		aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC,
			windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER|windows.GAA_FLAG_INCLUDE_GATEWAYS,
			0, aa, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			t.Fatalf("GetAdaptersAddresses: %v", err)
		}
		for a := aa; a != nil; a = a.Next {
			if a.OperStatus != windows.IfOperStatusUp {
				continue
			}
			for g := a.FirstGatewayAddress; g != nil; g = g.Next {
				if ip := g.Address.IP(); ip.To4() != nil && !ip.IsUnspecified() {
					return ip.To4()
				}
			}
		}
		return nil
	}
	t.Fatal("GetAdaptersAddresses kept overflowing")
	return nil
}

// WIN-035 on the real API: a bare UNC admin share is normalised and read.
func TestWIN035_DiskFreeReal(t *testing.T) {
	free, err := DiskFreeBytes(`C:\`)
	if err != nil || free <= 0 {
		t.Fatalf("DiskFreeBytes(C:\\) = %d, %v; want > 0", free, err)
	}
	unc, err := DiskFreeBytes(`\\localhost\C$`)
	if err != nil {
		t.Skipf("admin share \\\\localhost\\C$ not accessible to this user: %v", err)
	}
	if unc <= 0 {
		t.Fatalf("DiskFreeBytes(\\\\localhost\\C$) = %d; want > 0", unc)
	}
}

// SendARP to the default gateway returns a MAC in the upper-case colon form. Skipped when
// the machine has no IPv4 default gateway.
func TestWIN_SendARPGateway(t *testing.T) {
	gw := defaultGatewayForTest(t)
	if gw == nil {
		t.Skip("no IPv4 default gateway on this machine")
	}
	mac, err := SendARP(gw)
	if err != nil {
		t.Fatalf("SendARP(%s): %v", gw, err)
	}
	if !regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`).MatchString(mac) {
		t.Fatalf("SendARP(%s) = %q; want AA:BB:CC:DD:EE:FF", gw, mac)
	}
}

// SendARP refuses IPv6 without touching the network.
func TestWIN_SendARPIPv6Refused(t *testing.T) {
	if _, err := SendARP(net.ParseIP("fe80::1")); err == nil {
		t.Fatal("SendARP(IPv6) returned no error")
	}
}

// WNet add to a nonexistent host fails with a real Win32 error that ErrnoOf can read, and
// returns within the limit. Both the calling identity and explicit credentials are covered.
func TestWIN_WNetAddNonexistentHost(t *testing.T) {
	cases := []struct {
		name     string
		explicit bool
	}{
		{"calling identity", false},
		{"explicit credentials", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				done <- WNetAddConnection(nonexistentShare, `AamNoSuchUser`, `Pw!Test-123`, c.explicit)
			}()
			var err error
			select {
			case err = <-done:
			case <-time.After(wnetCallLimit):
				t.Fatalf("WNetAddConnection hung for %v", wnetCallLimit)
			}
			if err == nil {
				t.Fatal("WNetAddConnection to a nonexistent host returned nil")
			}
			code, ok := ErrnoOf(err)
			if !ok || code == 0 {
				t.Fatalf("ErrnoOf(%v) = (%d,%v); want a Win32 errno", err, code, ok)
			}
			t.Logf("nonexistent host -> Win32 error %d", code)
		})
	}
}

// WNet cancel of a share that is not connected is success (ERROR_NOT_CONNECTED -> nil).
func TestWIN_WNetCancelNotConnected(t *testing.T) {
	done := make(chan error, 1)
	go func() { done <- WNetCancelConnection(nonexistentShare, false) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("WNetCancelConnection(not connected) = %v; want nil", err)
		}
	case <-time.After(wnetCallLimit):
		t.Fatalf("WNetCancelConnection hung for %v", wnetCallLimit)
	}
}

// Ports dial: open against a listener opened in the test, refused after it closes.
func TestWIN_PortsDialLocalListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := RealPorts{}.Dial(ctx, "tcp", addr)
	if err != nil {
		_ = ln.Close()
		t.Fatalf("Dial open listener %s: %v", addr, err)
	}
	_ = conn.Close()
	_ = ln.Close()

	conn, err = RealPorts{}.Dial(ctx, "tcp", addr)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("Dial closed port %s succeeded", addr)
	}
}
