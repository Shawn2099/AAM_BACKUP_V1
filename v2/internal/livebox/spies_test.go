//go:build livebox

package livebox

// Tests for spies.go (LB-SPY-01..03). The NAS power model is port 445 on the box IP: asleep at start,
// awake after a valid WoL magic packet, asleep again after the shutdown tool call. Nothing in these
// tests opens a socket or runs a process: Dial and RunTool are spies, and LB-SPY-03 scans spies.go
// for the calls that would.

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"aam/internal/nas"
)

// saftMagic builds a WoL magic packet: six 0xFF bytes, then the MAC repeated 16 times (102 bytes).
func saftMagic(t *testing.T, macText string) []byte {
	t.Helper()
	mac, err := net.ParseMAC(macText)
	if err != nil {
		t.Fatalf("ParseMAC %q: %v", macText, err)
	}
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xFF)
	}
	for i := 0; i < 16; i++ {
		p = append(p, mac...)
	}
	return p
}

func spyTestClock() time.Time {
	return time.Date(2026, 12, 29, 21, 1, 0, 0, saftIST)
}

func newSpyForTest(t *testing.T) *NASSpies {
	t.Helper()
	s, err := NewNASSpies(NASSpyConfig{
		BoxIP:        saftBox,
		NASHost:      "aam-nas",
		WoLMAC:       "00:11:22:aa:bb:cc",
		WoLBroadcast: "192.168.1.255",
		Now:          spyTestClock,
	})
	if err != nil {
		t.Fatalf("NewNASSpies: %v", err)
	}
	return s
}

// LB-SPY-01: asleep -> magic packet wakes -> shutdown sleeps -> asleep again.
func TestLBSPY01_PowerModelWakeAndShutdown(t *testing.T) {
	s := newSpyForTest(t)
	d := s.Deps(nas.Deps{ClockResult: func() string { return "OK" }})
	ctx := context.Background()

	if s.Awake() {
		t.Fatal("NAS must start asleep")
	}
	if conn, err := d.Dial(ctx, "tcp", saftBox+":445"); err == nil || conn != nil {
		t.Fatalf("port 445 while asleep: conn=%v err=%v, want refused", conn, err)
	}

	if err := d.SendUDP("192.168.1.255:9", saftMagic(t, "00:11:22:aa:bb:cc")); err != nil {
		t.Fatalf("magic packet refused: %v", err)
	}
	if !s.Awake() || s.WakePackets() != 1 {
		t.Fatalf("after magic packet: awake=%v packets=%d, want awake and 1", s.Awake(), s.WakePackets())
	}

	conn, err := d.Dial(ctx, "tcp", saftBox+":445")
	if err != nil || conn == nil {
		t.Fatalf("port 445 while awake: conn=%v err=%v, want a connection", conn, err)
	}
	_ = conn.Close()

	res := d.RunTool(ctx, "shutdown", nas.ShutdownArgs(saftBox), time.Minute)
	if res.SpawnErr != nil || res.Exit != 0 {
		t.Fatalf("shutdown spy: exit=%d spawn=%v, want exit 0 and no spawn error", res.Exit, res.SpawnErr)
	}
	if s.Awake() || s.Shutdowns() != 1 {
		t.Fatalf("after shutdown: awake=%v shutdowns=%d, want asleep and 1", s.Awake(), s.Shutdowns())
	}
	if conn, err := d.Dial(ctx, "tcp", saftBox+":445"); err == nil || conn != nil {
		t.Fatalf("port 445 after shutdown: conn=%v err=%v, want refused", conn, err)
	}

	var sawWake, sawShutdown bool
	for _, c := range s.Calls() {
		if c.Surface == "SendUDP" && strings.Contains(c.Result, "NAS awake") {
			sawWake = true
		}
		if c.Surface == "RunTool" && c.Name == "shutdown" && strings.Contains(c.Result, "NAS asleep") {
			sawShutdown = true
		}
		if c.At.IsZero() {
			t.Errorf("call %s %s has no lane-clock stamp", c.Surface, c.Name)
		}
	}
	if !sawWake || !sawShutdown {
		t.Errorf("call log misses the wake (%v) or the shutdown (%v)", sawWake, sawShutdown)
	}
}

// LB-SPY-02: non-magic UDP does not wake the NAS, and a magic packet for the wrong MAC or the wrong
// destination does not either.
func TestLBSPY02_NonMagicUDPDoesNotWake(t *testing.T) {
	s := newSpyForTest(t)
	d := s.Deps(nas.Deps{ClockResult: func() string { return "OK" }})
	good := saftMagic(t, "00:11:22:aa:bb:cc")

	bad := map[string]struct {
		addr    string
		payload []byte
	}{
		"plain text":           {"192.168.1.255:9", []byte("wake up")},
		"empty payload":        {"192.168.1.255:9", nil},
		"101 bytes":            {"192.168.1.255:9", good[:101]},
		"103 bytes":            {"192.168.1.255:9", append(append([]byte(nil), good...), 0)},
		"no 0xFF header":       {"192.168.1.255:9", append([]byte{0xFE}, good[1:]...)},
		"repeat block differs": {"192.168.1.255:9", flipByte(good, 6+5*6+2)},
		"other MAC":            {"192.168.1.255:9", saftMagic(t, "00:11:22:33:44:55")},
		"not to the broadcast": {"8.8.8.8:9", good},
		"address without port": {"192.168.1.255", good},
	}
	for name, tc := range bad {
		if err := d.SendUDP(tc.addr, tc.payload); err == nil {
			t.Errorf("%s: accepted, must be refused", name)
		}
		if s.Awake() {
			t.Fatalf("%s: woke the NAS", name)
		}
	}
	if s.WakePackets() != 0 {
		t.Errorf("WakePackets = %d after refused UDP, want 0", s.WakePackets())
	}
	if conn, err := d.Dial(context.Background(), "tcp", saftBox+":445"); err == nil || conn != nil {
		t.Errorf("port 445 after refused UDP: conn=%v err=%v, want refused", conn, err)
	}

	// The same destination with a valid packet wakes it, so the refusals above were the packet's fault.
	if err := d.SendUDP("192.168.1.255:9", good); err != nil || !s.Awake() {
		t.Fatalf("valid magic packet: err=%v awake=%v", err, s.Awake())
	}
}

// flipByte returns a copy of p with one byte changed.
func flipByte(p []byte, i int) []byte {
	q := append([]byte(nil), p...)
	q[i] ^= 0x01
	return q
}

// LB-SPY-03: nothing opens a real socket or runs a process. Dial answers only the model. RunTool never
// execs. The spy source itself is scanned for the calls that would.
func TestLBSPY03_NoRealSocketOrProcess(t *testing.T) {
	s := newSpyForTest(t)
	d := s.Deps(nas.Deps{ClockResult: func() string { return "OK" }})
	ctx := context.Background()

	for _, addr := range []string{"127.0.0.1:445", "8.8.8.8:443", "192.168.1.50:80", "example.invalid:445"} {
		conn, err := d.Dial(ctx, "tcp", addr)
		if err == nil || conn != nil {
			t.Errorf("Dial %s: conn=%v err=%v, want refused without a socket", addr, conn, err)
		}
	}

	if _, err := d.LookupIP(ctx, "example.com"); err == nil {
		t.Errorf("LookupIP of an unknown name answered: no DNS allowed")
	}
	if ips, err := d.LookupIP(ctx, "aam-nas"); err != nil || len(ips) != 1 || !ips[0].Equal(net.ParseIP(saftBox)) {
		t.Errorf("LookupIP aam-nas: %v %v, want the box IP", ips, err)
	}

	for _, tool := range []string{"powershell", "cmd", "shutdown.exe", "rclone"} {
		res := d.RunTool(ctx, tool, []string{"/c", "x"}, time.Minute)
		if res.SpawnErr == nil || res.Exit == 0 {
			t.Errorf("RunTool %q: exit=%d spawn=%v, want a refused spawn", tool, res.Exit, res.SpawnErr)
		}
	}
	if s.Shutdowns() != 0 {
		t.Errorf("refused tools counted as shutdowns: %d", s.Shutdowns())
	}

	start := time.Now()
	if err := d.Sleep(ctx, 10*time.Minute); err != nil {
		t.Fatalf("Sleep: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("Sleep waited in real time (%v); it must be a no-op", time.Since(start))
	}

	src, err := os.ReadFile("spies.go")
	if err != nil {
		t.Fatalf("read spies.go: %v", err)
	}
	for _, banned := range []string{
		`"os/exec"`, "exec.Command", "net.Listen", "ListenPacket", "ListenUDP",
		"DialUDP", "net.Dial(", "net.DialTimeout", "DialContext", "syscall.", "os.StartProcess",
	} {
		if strings.Contains(string(src), banned) {
			t.Errorf("spies.go contains %q: a real socket or process could be reached", banned)
		}
	}
}

// The spy set fills every nas.Deps seam the lane needs, keeps the app's own fields, and refuses a
// configuration that would let a real address or the box IP reach the NAS model.
func TestNASSpiesDepsFillsEverySeam(t *testing.T) {
	s := newSpyForTest(t)
	base := nas.Deps{ClockResult: func() string { return "SKEWED" }}
	d := s.Deps(base)

	if d.Sleep == nil || d.Dial == nil || d.SendUDP == nil || d.WNet == nil || d.DiskFree == nil ||
		d.RunTool == nil || d.LocalAddrs == nil || d.LookupIP == nil || d.Now == nil || d.Log == nil {
		t.Fatalf("Deps left a seam nil: %+v", d)
	}
	if d.ClockResult == nil || d.ClockResult() != "SKEWED" {
		t.Errorf("Deps must keep the app's ClockResult")
	}
	if !s.IsHarnessSpy() {
		t.Errorf("a built spy set must vouch as a harness spy")
	}

	ips, host, err := d.LocalAddrs()
	if err != nil || host == "" || len(ips) == 0 {
		t.Fatalf("LocalAddrs: %v %q %v", ips, host, err)
	}
	for _, ip := range ips {
		if ip.Equal(net.ParseIP(saftBox)) {
			t.Errorf("LocalAddrs lists the box IP: DestIsLocal would refuse the NAS")
		}
	}

	if free, err := d.DiskFree(`C:\AAMLivebox\x`); err != nil || free != 0 {
		t.Errorf("DiskFree with zero configured: %d %v", free, err)
	}
	if err := d.WNet.Add(`\\192.168.1.50\C$`, "svc", "secret", true); err != nil {
		t.Errorf("WNet.Add: %v", err)
	}
	for _, c := range s.Calls() {
		if c.Surface == "WNet" && strings.Contains(strings.Join(c.Args, " "), "secret") {
			t.Errorf("WNet call log holds a password")
		}
	}

	bad := []NASSpyConfig{
		{BoxIP: "not-an-ip", Now: spyTestClock},
		{BoxIP: saftBox},
		{BoxIP: saftBox, Now: spyTestClock, WoLMAC: "zz:zz"},
		{BoxIP: saftBox, Now: spyTestClock, LocalIPs: []net.IP{net.ParseIP(saftBox)}},
	}
	for i, cfg := range bad {
		if _, err := NewNASSpies(cfg); err == nil {
			t.Errorf("bad config %d accepted", i)
		}
	}
}
