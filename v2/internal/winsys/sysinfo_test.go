package winsys

import (
	"net"
	"strings"
	"testing"
)

func TestEventSourceKey(t *testing.T) {
	got, err := EventSourceKey("AamBackup")
	if err != nil {
		t.Fatalf("EventSourceKey: %v", err)
	}
	want := `SYSTEM\CurrentControlSet\Services\EventLog\Application\AamBackup`
	if got != want {
		t.Fatalf("EventSourceKey = %q, want %q", got, want)
	}
	for _, bad := range []string{"", `Aam\Other`, "a/b"} {
		if _, err := EventSourceKey(bad); err == nil {
			t.Fatalf("EventSourceKey(%q) accepted an invalid name", bad)
		}
	}
}

func TestIPListContains(t *testing.T) {
	ip := net.ParseIP("192.168.1.20")
	if !IPListContains([]string{"10.0.0.1", " 192.168.1.20 "}, ip) {
		t.Fatal("matching address not found")
	}
	if IPListContains([]string{"192.168.1.200", "bogus"}, ip) {
		t.Fatal("non-matching address reported as found")
	}
	if IPListContains(nil, ip) || IPListContains([]string{"192.168.1.20"}, nil) {
		t.Fatal("empty list or nil ip reported as found")
	}
}

func TestFormatOSVersion(t *testing.T) {
	if got := FormatOSVersion(10, 0, 26300); got != "Windows 11 10.0.26300" {
		t.Fatalf("win11 = %q", got)
	}
	if got := FormatOSVersion(10, 0, 19045); !strings.HasPrefix(got, "Windows 10 ") {
		t.Fatalf("win10 = %q", got)
	}
}
