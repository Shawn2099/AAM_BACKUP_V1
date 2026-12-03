package lab

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLAB001_ParseOffset(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"0\n": 0, "2592000\n": 30 * 24 * time.Hour, "-3600": -time.Hour, " 60 \r\n": time.Minute,
	} {
		got, err := ParseOffset([]byte(in))
		if err != nil || got != want {
			t.Errorf("ParseOffset(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "\n", "1.5", "abc", "99999999999999"} {
		if _, err := ParseOffset([]byte(bad)); err == nil {
			t.Errorf("ParseOffset(%q) accepted", bad)
		}
	}
}

// TestLAB002_ClockReadsOffsetFile: the lab clock is the real clock plus the file's offset, reread after a
// change; a missing file before any good read is offset 0 with a fault; a failure after a good read keeps the
// last good offset (a read racing the harness's rename must not throw the date back).
func TestLAB002_ClockReadsOffsetFile(t *testing.T) {
	dir := t.TempDir()
	off := filepath.Join(dir, "clock_offset.txt")
	s := &Settings{ClockOffsetFile: off}

	var mu sync.Mutex
	var faults []error
	s.SetFaultHandler(func(err error) { mu.Lock(); faults = append(faults, err); mu.Unlock() })

	if d := time.Until(s.Now()); d > time.Second || d < -time.Second {
		t.Fatalf("missing file: offset %v, want 0", d)
	}
	if s.ClockFault() == nil {
		t.Fatal("missing file: no fault recorded")
	}

	if err := os.WriteFile(off, []byte("86400\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(offsetReread + 20*time.Millisecond)
	if d := time.Until(s.Now()); d < 24*time.Hour-time.Second || d > 24*time.Hour+time.Second {
		t.Fatalf("offset 86400: lab clock is %v ahead", d)
	}
	if s.ClockFault() != nil {
		t.Fatalf("fault not cleared after a good read: %v", s.ClockFault())
	}

	if err := os.WriteFile(off, []byte("-7200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(offsetReread + 20*time.Millisecond)
	if d := time.Until(s.Now()); d < -2*time.Hour-time.Second || d > -2*time.Hour+time.Second {
		t.Fatalf("offset -7200: lab clock is %v ahead", d)
	}

	if err := os.Remove(off); err != nil {
		t.Fatal(err)
	}
	time.Sleep(offsetReread + 20*time.Millisecond)
	if d := time.Until(s.Now()); d < -2*time.Hour-time.Second || d > -2*time.Hour+time.Second {
		t.Fatalf("file gone after a good read: clock moved to %v; want the last good -2h", d)
	}
	if !errors.Is(s.ClockFault(), os.ErrNotExist) {
		t.Fatalf("file gone: fault %v, want not-exist", s.ClockFault())
	}
	time.Sleep(50 * time.Millisecond) // the handler runs asynchronously
	mu.Lock()
	defer mu.Unlock()
	if len(faults) < 3 { // missing, cleared (nil), missing again
		t.Fatalf("fault handler calls = %v, want at least 3 transitions", faults)
	}
}

func TestLAB003_ListenAndNames(t *testing.T) {
	s := &Settings{DashboardPort: 18400, ServiceName: "AamLab_L00", Lane: "L00_demo"}
	for in, want := range map[string]string{
		"0.0.0.0:8443": "0.0.0.0:18400", "127.0.0.1:9000": "127.0.0.1:18400", "": "0.0.0.0:18400", "bad": "0.0.0.0:18400",
	} {
		if got := s.Listen(in); got != want {
			t.Errorf("Listen(%q) = %q, want %q", in, got, want)
		}
	}
	if s.FirewallRule() == "AAM Backup Dashboard" || !strings.Contains(s.FirewallRule(), "AamLab_L00") {
		t.Errorf("FirewallRule() = %q", s.FirewallRule())
	}
	if s.Banner() != "LAB BUILD lane L00_demo" {
		t.Errorf("Banner() = %q", s.Banner())
	}
}

func TestLAB004_LabNASAddrAndProductionPaths(t *testing.T) {
	for ip, want := range map[string]bool{"192.0.2.10": true, "192.0.2.255": true, "192.0.3.1": false, "127.0.0.1": false, "10.0.0.5": false} {
		if got := IsLabNASAddr(net.ParseIP(ip)); got != want {
			t.Errorf("IsLabNASAddr(%s) = %v, want %v", ip, got, want)
		}
	}
	t.Setenv("ProgramData", `C:\ProgramData`)
	for _, bad := range []string{`C:\AAMBackup`, `c:\aambackup\x`, `C:\ProgramData\AAM`, `C:\ProgramData\AAM\logs`} {
		if CheckPath("p", bad) == nil {
			t.Errorf("CheckPath(%q) passed", bad)
		}
	}
	for _, ok := range []string{"", `C:\aam_sim\L00\home`, `C:\AAMBackupX`, `E:\data`} {
		if err := CheckPath("p", ok); err != nil {
			t.Errorf("CheckPath(%q) = %v", ok, err)
		}
	}
}
