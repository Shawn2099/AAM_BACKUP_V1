package nas

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"aam/internal/core/target"
	"aam/internal/testsupport/diskfree"
	"aam/internal/winsys"
)

// expectedMagicPacket builds the Wake-on-LAN payload independently of MagicPacket: six 0xFF
// bytes followed by the 6-byte MAC repeated sixteen times (spec 12 s6.3).
func expectedMagicPacket(mac []byte) []byte {
	out := make([]byte, 0, 102)
	out = append(out, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF)
	for i := 0; i < 16; i++ {
		out = append(out, mac...)
	}
	return out
}

// nasTestMACBytes is nasTestMAC as bytes (00:11:22:AA:BB:CC).
var nasTestMACBytes = []byte{0x00, 0x11, 0x22, 0xAA, 0xBB, 0xCC}

// NAS-006: MagicPacket accepts colon and dash separators in any hex case and returns 102 bytes.
func TestNAS006_MagicPacketLayout(t *testing.T) {
	for _, mac := range []string{"00:11:22:AA:bb:cc", "00-11-22-aa-BB-CC"} {
		t.Run(mac, func(t *testing.T) {
			got, err := MagicPacket(mac)
			if err != nil {
				t.Fatalf("MagicPacket(%q): %v", mac, err)
			}
			if len(got) != 102 {
				t.Fatalf("len = %d, want 102", len(got))
			}
			want := expectedMagicPacket(nasTestMACBytes)
			if !bytes.Equal(got, want) {
				t.Errorf("packet = % x\nwant     % x", got, want)
			}
		})
	}
}

// NAS-007: malformed, all-zero and all-FF MACs are rejected.
func TestNAS007_MagicPacketRejects(t *testing.T) {
	for _, mac := range []string{"00:11:22", "zz:11:22:33:44:55", "00:00:00:00:00:00", "FF:FF:FF:FF:FF:FF"} {
		t.Run(mac, func(t *testing.T) {
			got, err := MagicPacket(mac)
			if err == nil {
				t.Errorf("MagicPacket(%q) = % x, want error", mac, got)
			}
		})
	}
}

// NAS-008: the first probe finds 445 open. No packet, the flag is untouched, no stability
// wait, and the share is connected.
func TestNAS008_AlreadyUpSkipsWake(t *testing.T) {
	r := newNASRig(t, nil)
	r.settings.values[nasTestFlagKey] = nasTestSeededFlag
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if n := len(r.udp); n != 0 {
		t.Errorf("magic packets sent = %d, want 0", n)
	}
	if w := r.flagWrites(); len(w) != 0 {
		t.Errorf("flag writes = %v, want none", w)
	}
	if got := r.settings.values[nasTestFlagKey]; got != nasTestSeededFlag {
		t.Errorf("flag = %q, want unchanged %q", got, nasTestSeededFlag)
	}
	if n := len(r.sleepEvents()); n != 0 {
		t.Errorf("sleeps = %v, want none", r.sleepEvents())
	}
	if n := len(r.addOps()); n != 1 {
		t.Errorf("WNet Add calls = %d, want 1", n)
	}
}

// NAS-009: 445 closed on probe 1 and open on probe 2. The down check ends at probe 2 with
// the same outcome as NAS-008. The only sleep is the WakePoll between the two probes.
func TestNAS009_UpOnSecondDownProbe(t *testing.T) {
	r := newNASRig(t, nil)
	r.script445("FT")
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if n := len(r.udp); n != 0 {
		t.Errorf("magic packets sent = %d, want 0", n)
	}
	if w := r.flagWrites(); len(w) != 0 {
		t.Errorf("flag writes = %v, want none", w)
	}
	want := []string{"sleep:" + wakePoll.String()}
	if got := r.sleepEvents(); len(got) != 1 || got[0] != want[0] {
		t.Errorf("sleeps = %v, want %v (no stability wait)", got, want)
	}
	if n := len(r.addOps()); n != 1 {
		t.Errorf("WNet Add calls = %d, want 1", n)
	}
}

// NAS-010: 445 closed on all down probes. The stale flag is cleared before the first packet.
func TestNAS010_DownClearsFlagBeforePacket(t *testing.T) {
	r := newNASRig(t, nil)
	r.settings.values[nasTestFlagKey] = nasTestSeededFlag
	r.script445("F")
	// The wake then times out with 445 closed forever; only the ordering is asserted here.
	_ = r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})

	setIdx := r.indexOf(func(e string) bool { return e == "set:"+nasTestFlagKey+"=" })
	udpIdx := r.indexOf(func(e string) bool { return strings.HasPrefix(e, "udp:") })
	if setIdx < 0 {
		t.Fatalf("flag not cleared: no Set(%q, \"\") event (events %v)", nasTestFlagKey, r.events)
	}
	if udpIdx < 0 {
		t.Fatalf("no magic packet sent: the WoL path was not reached (events %v)", r.events)
	}
	if setIdx > udpIdx {
		t.Errorf("flag cleared at event %d, after the first packet at %d; it must be cleared first", setIdx, udpIdx)
	}
	if got := r.settings.values[nasTestFlagKey]; got != "" {
		t.Errorf("flag = %q at end, want \"\"", got)
	}
}

// NAS-011: 445 closed and Wake-on-LAN off. NAS-01 retryable, the stale flag is cleared, and no
// packet is sent.
func TestNAS011_DownWithWoLOff(t *testing.T) {
	r := newNASRig(t, func(o *Options) { o.WoLEnabled = false })
	r.settings.values[nasTestFlagKey] = nasTestSeededFlag
	r.script445("F")
	err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
	fe := expectFault(t, err, "AAM-NAS-01", true)
	if fe != nil && !strings.Contains(fe.Detail, "Wake-on-LAN is off") {
		t.Errorf("detail = %q, want it to say Wake-on-LAN is off", fe.Detail)
	}
	if n := len(r.udp); n != 0 {
		t.Errorf("magic packets sent = %d, want 0", n)
	}
	if w := r.flagWrites(); len(w) != 1 || w[0] != "" {
		t.Errorf("flag writes = %v, want one clear to \"\"", w)
	}
}

// NAS-012: three packets to the directed broadcast on port 9, one WakePacketGap apart and no
// gap after the last. The payload is the magic packet.
func TestNAS012_ThreePacketsOneSecondApart(t *testing.T) {
	r := newNASRig(t, nil)
	r.script445("FFFT")
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if n := len(r.udp); n != 3 {
		t.Fatalf("magic packets sent = %d, want 3", n)
	}
	for i, p := range r.udp {
		if p.addr != nasTestBcastAddr {
			t.Errorf("packet %d sent to %q, want %q", i, p.addr, nasTestBcastAddr)
		}
		if want := expectedMagicPacket(nasTestMACBytes); !bytes.Equal(p.payload, want) {
			t.Errorf("packet %d payload = % x, want the magic packet", i, p.payload)
		}
	}
	// The events from the first packet through the last must read: packet, 1 s, packet, 1 s, packet.
	gap := "sleep:" + wakePacketGap.String()
	want := []string{"udp:" + nasTestBcastAddr, gap, "udp:" + nasTestBcastAddr, gap, "udp:" + nasTestBcastAddr}
	first := r.indexOf(func(e string) bool { return strings.HasPrefix(e, "udp:") })
	if first < 0 || len(r.events) < first+len(want) {
		t.Fatalf("packet sequence missing: events %v", r.events)
	}
	if got := r.events[first : first+len(want)]; !equalStrings(got, want) {
		t.Errorf("packet sequence = %v, want %v", got, want)
	}
}

// NAS-013: a failed first send is logged and the loop continues. When every send fails, the
// result is NAS-02 retryable and no flag is written.
func TestNAS013_PacketErrors(t *testing.T) {
	t.Run("first send fails", func(t *testing.T) {
		r := newNASRig(t, nil)
		r.udpErr = func(n int) error {
			if n == 1 {
				return errors.New("send refused")
			}
			return nil
		}
		r.script445("FFFT")
		if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
			t.Fatalf("Prepare: %v (a single failed send must not fail the wake)", err)
		}
		if n := len(r.udp); n != 3 {
			t.Errorf("send attempts = %d, want 3", n)
		}
	})
	t.Run("all sends fail", func(t *testing.T) {
		r := newNASRig(t, nil)
		r.udpErr = func(int) error { return errors.New("send refused") }
		r.script445("F")
		err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
		fe := expectFault(t, err, "AAM-NAS-02", true)
		if fe != nil && !strings.Contains(fe.Detail, "magic packet could not be sent") {
			t.Errorf("detail = %q, want it to say the magic packet could not be sent", fe.Detail)
		}
		if n := len(r.udp); n != 3 {
			t.Errorf("send attempts = %d, want 3", n)
		}
		if w := r.flagWrites(); len(w) != 0 {
			t.Errorf("flag writes = %v, want none (the NAS never came up)", w)
		}
	})
}

// NAS-014: 445 opens on the fifth wake-loop poll. The flag is set to the fake Now as RFC 3339
// in IST, exactly one stability wait follows, and the share is connected.
func TestNAS014_WakeOKAtLoopPoll5(t *testing.T) {
	r := newNASRig(t, nil)
	// Three down probes closed, then four closed loop polls, then the fifth loop poll open.
	r.script445("FFF" + "FFFF" + "T")
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	// Loop poll 5 runs at start + 2 down waits + 2 packet gaps + 4 loop waits.
	wantFlag := nasTestStart.Add(6*wakePoll + 2*wakePacketGap).In(nasTestIST).Format(time.RFC3339)
	if w := r.flagWrites(); len(w) != 1 || w[0] != wantFlag {
		t.Errorf("flag writes = %v, want [%s]", w, wantFlag)
	}
	if n := r.sleepCount(stabilityWait); n != 1 {
		t.Errorf("stability waits = %d, want 1", n)
	}
	flagIdx := r.indexOf(func(e string) bool { return strings.HasPrefix(e, "set:"+nasTestFlagKey+"=") })
	stabIdx := r.indexOf(func(e string) bool { return e == "sleep:"+stabilityWait.String() })
	if flagIdx < 0 || stabIdx < 0 || flagIdx > stabIdx {
		t.Errorf("flag set must come before the stability wait (flag %d, stability %d)", flagIdx, stabIdx)
	}
	if n := len(r.addOps()); n != 1 {
		t.Errorf("WNet Add calls = %d, want 1", n)
	}
}

// NAS-015: 445 opens, then the stability re-probe finds it closed. The loop waits and opens
// again. Both stability waits happen, the flag is written once, and Prepare succeeds.
func TestNAS015_StabilityDropRewaits(t *testing.T) {
	r := newNASRig(t, nil)
	// Down probes F F F; loop poll 1 T (up); re-probe F (dropped); loop poll 2 T; re-probe T.
	r.script445("FFFTFTT")
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	nonEmpty := 0
	for _, w := range r.flagWrites() {
		if w != "" {
			nonEmpty++
		}
	}
	if nonEmpty != 1 {
		t.Errorf("flag set %d times, want once (flag writes %v)", nonEmpty, r.flagWrites())
	}
	if n := r.sleepCount(stabilityWait); n != 2 {
		t.Errorf("stability waits = %d, want 2", n)
	}
	if n := len(r.addOps()); n != 1 {
		t.Errorf("WNet Add calls = %d, want 1", n)
	}
}

// NAS-016: the wake deadline is WakeTimeout after the last packet. 445 opening one poll before
// the deadline succeeds. 445 never opening returns NAS-02 retryable at the deadline.
func TestNAS016_WakeTimeoutBoundary(t *testing.T) {
	polls := int(wakeTimeout / wakePoll)
	t.Run("opens one poll before deadline", func(t *testing.T) {
		r := newNASRig(t, nil)
		// Down probes F F F; loop polls 1..polls-1 closed; loop poll `polls` open; re-probe open.
		r.script445("FFF" + strings.Repeat("F", polls-1) + "TT")
		if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
			t.Fatalf("Prepare: %v (445 opened before the deadline)", err)
		}
	})
	t.Run("never opens", func(t *testing.T) {
		r := newNASRig(t, nil)
		r.script445("F")
		err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
		expectFault(t, err, "AAM-NAS-02", true)
		for _, w := range r.flagWrites() {
			if w != "" {
				t.Errorf("flag set to %q although 445 never opened", w)
			}
		}
		// Deadline = end of sending (start + 2 down waits + 2 packet gaps) + WakeTimeout.
		deadline := nasTestStart.Add(2*wakePoll + 2*wakePacketGap + wakeTimeout)
		now := r.clock.Now()
		if now.Before(deadline) || !now.Before(deadline.Add(wakePoll)) {
			t.Errorf("gave up at %s, want within one WakePoll of the deadline %s", now, deadline)
		}
	})
}

// NAS-017: the flag write fails. A WARN is logged, the wake still succeeds and Prepare goes on.
func TestNAS017_FlagWriteFailsContinues(t *testing.T) {
	r := newNASRig(t, nil)
	r.settings.setErr = errors.New("database is locked")
	r.script445("FFFT")
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v (a flag write error must only log)", err)
	}
	if !strings.Contains(r.logBuf.String(), "level=WARN") {
		t.Errorf("log has no WARN line for the failed flag write:\n%s", r.logBuf.String())
	}
	if n := len(r.addOps()); n != 1 {
		t.Errorf("WNet Add calls = %d, want 1", n)
	}
}

// NAS-018: the context is cancelled during the wake loop. The context error comes back and no
// flag is set.
func TestNAS018_CtxCancelledWhilePolling(t *testing.T) {
	r := newNASRig(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.cancel = cancel
	// Cancel on the first wake-loop wait: a poll wait (not a down-check wait) after all packets.
	r.cancelOn = func(d time.Duration, udpSent int) bool {
		return d == wakePoll && udpSent == wakePackets
	}
	r.script445("F")
	err := r.smb.Prepare(ctx, r.log, target.PrepareOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Prepare error = %v, want context.Canceled", err)
	}
	for _, w := range r.flagWrites() {
		if w != "" {
			t.Errorf("flag set to %q after cancellation, want no flag write", w)
		}
	}
}

// INT-NAS-006 (VM pair): three magic packets of 102 bytes reach UDP port 9 on the subnet.
// Run it twice: on the listener VM with AAM_INT_WOL_ROLE=listen, and on the NAS-side VM with
// AAM_INT_WOL_ROLE=send, which also needs AAM_INT_WOL_PATH (a share whose port 445 is closed).
// Without the env vars the test skips (spec 12 s13, M3 section 2).
func TestINT_NAS_006_MagicPacketOnWire(t *testing.T) {
	role := os.Getenv("AAM_INT_WOL_ROLE")
	mac := os.Getenv("AAM_INT_WOL_MAC")
	broadcast := os.Getenv("AAM_INT_WOL_BROADCAST")
	if role == "" || mac == "" || broadcast == "" {
		t.Skip("needs AAM_INT_WOL_ROLE (listen|send), AAM_INT_WOL_MAC and AAM_INT_WOL_BROADCAST")
	}
	hw, err := net.ParseMAC(mac)
	if err != nil {
		t.Fatalf("AAM_INT_WOL_MAC %q: %v", mac, err)
	}
	switch role {
	case "listen":
		conn, err := net.ListenPacket("udp4", ":9")
		if err != nil {
			t.Fatalf("listen UDP 9: %v", err)
		}
		defer func() { _ = conn.Close() }()
		if err := conn.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
			t.Fatalf("SetReadDeadline: %v", err)
		}
		var got [][]byte
		buf := make([]byte, 2048)
		for len(got) < 3 {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				break
			}
			got = append(got, append([]byte(nil), buf[:n]...))
		}
		if len(got) < 3 {
			t.Fatalf("received %d packets on UDP 9 within 30 s, want 3", len(got))
		}
		for i, p := range got {
			if len(p) != 102 {
				t.Errorf("packet %d length = %d, want 102", i, len(p))
			}
			if !bytes.Equal(p, expectedMagicPacket(hw)) {
				t.Errorf("packet %d is not the magic packet for %s", i, mac)
			}
		}
	case "send":
		path := os.Getenv("AAM_INT_WOL_PATH")
		if path == "" {
			t.Skip("role send needs AAM_INT_WOL_PATH (a NAS share with port 445 closed)")
		}
		s, err := New(Options{
			Path:         path,
			WoLEnabled:   true,
			WoLMAC:       mac,
			WoLBroadcast: broadcast,
			SourceMode:   "fy",
			Deps: Deps{
				DiskFree: diskfree.Fake,
				Sleep:    realSleep,
				Dial:     winsys.RealPorts{}.Dial,
				WNet:     winsys.RealWNet{},
				Settings: newFakeSettings(new([]string)),
				Secrets:  &fakeSecrets{},
			},
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		// Production SendUDP (nil in Deps) sends the packets; the 30 s context ends the wait
		// loop. The listener VM counts the packets.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = s.Prepare(ctx, slog.Default(), target.PrepareOptions{})
	default:
		t.Fatalf("AAM_INT_WOL_ROLE %q, want listen or send", role)
	}
}

// equalStrings reports whether a and b hold the same strings in the same order.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
