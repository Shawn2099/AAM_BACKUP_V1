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

// TestLAB005_MonoFollowsTrueOffset (H2): the lab running-time clock is real running time plus the change in
// the TRUE lab offset. A time-lapse skip of N lab hours moves both offsets by N, so Now and Mono advance by N
// hours and the clock watcher sees no jump. A clock event of the scenario (jump +30d, back -2d, fix) moves
// only the program offset: Now moves and Mono does not, so the watcher sees a real jump. A hold (the service
// suspended for its real length, then the true offset moved back by it) nets to zero.
func TestLAB005_MonoFollowsTrueOffset(t *testing.T) {
	dir := t.TempDir()
	off := filepath.Join(dir, "clock_offset.txt")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(off, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(offsetReread + 20*time.Millisecond) // past the read cache
	}
	near := func(what string, got, want, tol time.Duration) {
		t.Helper()
		if got < want-tol || got > want+tol {
			t.Fatalf("%s: %v, want %v (+-%v)", what, got, want, tol)
		}
	}
	// The exact bytes internal/sim/labfile WriteOffsets writes (pinned there in TestOffsetFile).
	if o, err := ParseOffsets([]byte("2595600 2592000\n")); err != nil || o.Program != 2595600*time.Second || !o.HasTrue || o.True != 2592000*time.Second {
		t.Fatalf("two-number file: %+v %v", o, err)
	}
	for _, bad := range []string{"1 2 3", "1 x", "1 99999999999999"} {
		if _, err := ParseOffsets([]byte(bad)); err == nil {
			t.Errorf("offset file %q accepted", bad)
		}
	}

	const day = 24 * time.Hour
	write("86400 86400\n")
	s := &Settings{ClockOffsetFile: off}
	mono := s.MonoFunc()
	m0, n0 := mono(), s.Now()
	near("Mono at start", m0, 0, 200*time.Millisecond)

	// Skip 10 lab hours.
	write("122400 122400\n")
	near("Now after a 10 h skip", s.Now().Sub(n0), 10*time.Hour, time.Second)
	near("Mono after a 10 h skip", mono()-m0, 10*time.Hour, time.Second)

	// Clock jump +30d: the date moves, the running time does not.
	m1, n1 := mono(), s.Now()
	write("2714400 122400\n")
	near("Now after jump +30d", s.Now().Sub(n1), 30*day, time.Second)
	near("Mono after jump +30d", mono()-m1, 0, time.Second)
	// Fix, then back -2d.
	write("122400 122400\n")
	m2, n2 := mono(), s.Now()
	write("-50400 122400\n")
	near("Now after back -2d", s.Now().Sub(n2), -2*day, time.Second)
	near("Mono after back -2d", mono()-m2, 0, time.Second)
	write("122400 122400\n")

	// A hold: the service is suspended (no reads) while real time passes, then the harness moves the true
	// offset back by the hold's length. Mono continues from where it was and never goes back.
	m3 := mono()
	time.Sleep(1100 * time.Millisecond)
	write("122399 122399\n")
	m4 := mono()
	if m4 < m3 {
		t.Fatalf("Mono went back across a hold: %v then %v", m3, m4)
	}
	near("Mono across a 1 s hold", m4-m3, 0, 500*time.Millisecond)

	// The older one-number file has no true offset: Mono is plain real running time (the earlier meaning).
	write("86400\n")
	s2 := &Settings{ClockOffsetFile: off}
	mono2 := s2.MonoFunc()
	a := mono2()
	write("122400\n")
	near("one-number file: Mono after a 10 h change", mono2()-a, 0, time.Second)

	// A file missing at the start: the base is taken at the first good read, so Mono does not jump by the
	// whole lab offset later.
	off3 := filepath.Join(dir, "absent.txt")
	s3 := &Settings{ClockOffsetFile: off3}
	mono3 := s3.MonoFunc()
	b := mono3()
	if err := os.WriteFile(off3, []byte("31536000 31536000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(offsetReread + 20*time.Millisecond)
	near("Mono after a late first read", mono3()-b, 0, time.Second)
}
