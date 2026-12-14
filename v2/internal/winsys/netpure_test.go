package winsys

import (
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"
)

// WIN-035: DiskFreeBytes UNC path normalisation. A bare \\host\share gets a trailing
// backslash; a path that already ends with one, or that names a folder below the share,
// is passed through unchanged; local paths are never touched.
func TestWIN035_DiskPathNormalise(t *testing.T) {
	cases := []struct{ in, want string }{
		{`\\h\s`, `\\h\s\`},
		{`\\h\s\`, `\\h\s\`},
		{`\\nas01\backup`, `\\nas01\backup\`},
		{`\\nas01\backup\Data\`, `\\nas01\backup\Data\`},
		{`\\nas01\backup\Data`, `\\nas01\backup\Data`},
		{`C:\`, `C:\`},
		{`C:\Users\x`, `C:\Users\x`},
		{`D:`, `D:`},
	}
	for _, c := range cases {
		if got := normaliseDiskPath(c.in); got != c.want {
			t.Errorf("WIN-035 normaliseDiskPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// clampFreeBytes: the Win32 value is a uint64; the Go API returns int64 clamped at MaxInt64.
func TestWIN_DiskFreeClamp(t *testing.T) {
	if got := clampFreeBytes(0); got != 0 {
		t.Fatalf("clampFreeBytes(0) = %d", got)
	}
	if got := clampFreeBytes(1 << 40); got != 1<<40 {
		t.Fatalf("clampFreeBytes(1 TiB) = %d", got)
	}
	var max64 uint64 = 1<<63 - 1
	if got := clampFreeBytes(max64); got != 1<<63-1 {
		t.Fatalf("clampFreeBytes(MaxInt64) = %d", got)
	}
	if got := clampFreeBytes(1<<63 + 5); got != 1<<63-1 {
		t.Fatalf("clampFreeBytes(above MaxInt64) = %d, want MaxInt64", got)
	}
	if got := clampFreeBytes(^uint64(0)); got != 1<<63-1 {
		t.Fatalf("clampFreeBytes(MaxUint64) = %d, want MaxInt64", got)
	}
}

// SendARP helpers: the destination must be IPv4; the MAC must be 6 bytes and formats as
// upper-case colon-separated hex.
func TestWIN_ARPDestinationIPv4(t *testing.T) {
	got, err := arpDestination(net.ParseIP("192.168.1.1"))
	if err != nil {
		t.Fatalf("arpDestination(v4): %v", err)
	}
	// IPAddr is the four octets in memory (network) order; on little-endian that is
	// 0x0101A8C0 for 192.168.1.1.
	if got != 0x0101A8C0 {
		t.Fatalf("arpDestination(192.168.1.1) = %#x, want 0x0101a8c0", got)
	}
	if _, err := arpDestination(net.ParseIP("fe80::1")); err == nil {
		t.Fatal("arpDestination(IPv6) returned no error")
	}
	if _, err := arpDestination(nil); err == nil {
		t.Fatal("arpDestination(nil) returned no error")
	}
}

func TestWIN_ARPFormatMAC(t *testing.T) {
	got, err := formatMAC([]byte{0x00, 0x1a, 0x2b, 0x3c, 0x4d, 0xfe})
	if err != nil || got != "00:1A:2B:3C:4D:FE" {
		t.Fatalf("formatMAC = %q, %v; want 00:1A:2B:3C:4D:FE", got, err)
	}
	if _, err := formatMAC([]byte{1, 2, 3}); err == nil {
		t.Fatal("formatMAC(3 bytes) returned no error")
	}
	if _, err := formatMAC(nil); err == nil {
		t.Fatal("formatMAC(nil) returned no error")
	}
}

// WIN-014: ErrnoOf.
func TestWIN014_ErrnoOf(t *testing.T) {
	if code, ok := ErrnoOf(fmt.Errorf("x: %w", syscall.Errno(1326))); !ok || code != 1326 {
		t.Fatalf("ErrnoOf(wrapped 1326) = (%d,%v), want (1326,true)", code, ok)
	}
	if code, ok := ErrnoOf(nil); ok || code != 0 {
		t.Fatalf("ErrnoOf(nil) = (%d,%v), want (0,false)", code, ok)
	}
	if code, ok := ErrnoOf(errors.New("plain")); ok || code != 0 {
		t.Fatalf("ErrnoOf(plain) = (%d,%v), want (0,false)", code, ok)
	}
}

// WIN-013 (real side, pure mapping): NO_ERROR and ERROR_ALREADY_ASSIGNED are success for
// add; 1219 is NOT hidden; ERROR_NOT_CONNECTED (2250) is success for cancel.
func TestWIN013_WNetResultMapping(t *testing.T) {
	if err := wnetAddResult(0); err != nil {
		t.Fatalf("add 0 = %v, want nil", err)
	}
	if err := wnetAddResult(85); err != nil {
		t.Fatalf("add 85 (already assigned) = %v, want nil", err)
	}
	code, ok := ErrnoOf(wnetAddResult(1219))
	if !ok || code != 1219 {
		t.Fatalf("add 1219 -> ErrnoOf = (%d,%v), want (1219,true)", code, ok)
	}
	code, ok = ErrnoOf(wnetAddResult(53))
	if !ok || code != 53 {
		t.Fatalf("add 53 -> ErrnoOf = (%d,%v), want (53,true)", code, ok)
	}
	if err := wnetCancelResult(0); err != nil {
		t.Fatalf("cancel 0 = %v, want nil", err)
	}
	if err := wnetCancelResult(2250); err != nil {
		t.Fatalf("cancel 2250 (not connected) = %v, want nil", err)
	}
	code, ok = ErrnoOf(wnetCancelResult(1219))
	if !ok || code != 1219 {
		t.Fatalf("cancel 1219 -> ErrnoOf = (%d,%v), want (1219,true)", code, ok)
	}
}

// The real types must satisfy the consumer interfaces on every OS (compile-time check).
var (
	_ WNet     = RealWNet{}
	_ Ports    = RealPorts{}
	_ DiskFree = RealDiskFree{}
	_ ARP      = RealARP{}
)
