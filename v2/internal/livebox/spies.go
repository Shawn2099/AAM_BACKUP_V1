//go:build livebox

package livebox

// Harness spies for the nas.Deps seams (LIVEBOX_GO_TESTMATRIX_2026-11-29.md, sections 1.2 and 2).
//
// The NAS power model is the port-445 model of app/e2e_audit_nas_test.go (e2eCNAS): the NAS is asleep
// at start. Port 445 on the NAS answers only while it is awake. A valid WoL magic packet wakes it; a
// shutdown RunTool call puts it back to sleep.
//
// Nothing here sends a packet, opens a socket, or runs a process. This file does not import os/exec,
// net.Dial or any UDP sender. Dial returns one end of an in-memory net.Pipe, and RunTool returns a
// scripted result. Every call is appended to a log that the evidence writer reads.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"aam/internal/nas"
	"aam/internal/winsys"
)

// SpyCall is one recorded call. Passwords are never recorded: WNet Add logs the remote, user and
// explicit flag only.
type SpyCall struct {
	At      time.Time `json:"at"`
	Surface string    `json:"surface"`        // Dial, SendUDP, RunTool, Sleep, WNet, DiskFree, LocalAddrs, LookupIP
	Name    string    `json:"name"`           // dialled address, UDP address, tool name, WNet op, ...
	Args    []string  `json:"args,omitempty"` // tool argv or WNet remote/user
	Result  string    `json:"result"`         // what the model did with the call
}

// NASSpyConfig sets the port-445 power model and the answers the spies give.
type NASSpyConfig struct {
	// BoxIP is the NAS address the power model answers for. Port 445 on any other address is refused.
	BoxIP string
	// NASHost is the host name the NAS path uses, if it is not an IP. LookupIP resolves only this name, to BoxIP.
	NASHost string
	// WoLMAC is the NAS MAC a magic packet must carry. Empty accepts any well-formed magic packet.
	WoLMAC string
	// WoLBroadcast is the UDP destination the magic packet may be sent to. Empty accepts any.
	WoLBroadcast string
	// Now is the lane clock. It stamps every call.
	Now func() time.Time
	// Advance moves the lane clock when the product sleeps. Nil leaves the clock alone, and then any
	// product loop that ends on a deadline never ends.
	Advance func(time.Duration)
	// FreeBytes is the answer DiskFree gives for every path.
	FreeBytes int64
	// LocalIPs and LocalHost are what LocalAddrs reports. The default is the TEST-NET-1 address
	// 192.0.2.1 (RFC 5737), which is not a host on any network. It must not equal BoxIP, or the
	// product's DestIsLocal guard refuses the NAS.
	LocalIPs  []net.IP
	LocalHost string
}

// spyCallCap stops a runaway loop long before it exhausts memory (a long healthy lane resets nothing,
// about 100 calls a day).
const spyCallCap = 500_000

// NASSpies is the set of spies for one lane. Build it with NewNASSpies and pass its Deps to the NAS
// target. It is safe for concurrent use.
type NASSpies struct {
	cfg NASSpyConfig

	mu        sync.Mutex
	awake     bool
	calls     []SpyCall
	packets   int
	shutdowns int
	faults    NASFaults
}

// NASFaults are the real-life NAS troubles the lane can switch on.
type NASFaults struct {
	NoWake   bool  // the box ignores Wake-on-LAN (powered off at the wall, cable out)
	AuthErr  error // WNet answers this (password changed on the NAS)
	FullDisk bool  // the share reports almost no free space
}

// SetFaults replaces the active faults. NoWake also puts the model to sleep.
func (s *NASSpies) SetFaults(f NASFaults) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = f
	if f.NoWake {
		s.awake = false
	}
}

// NewNASSpies validates cfg and returns the spy set, with the NAS asleep.
func NewNASSpies(cfg NASSpyConfig) (*NASSpies, error) {
	box := net.ParseIP(strings.TrimSpace(cfg.BoxIP))
	if box == nil || box.To4() == nil {
		return nil, fmt.Errorf("livebox spies: BoxIP %q is not an IPv4 address", cfg.BoxIP)
	}
	if cfg.Now == nil {
		return nil, errors.New("livebox spies: Now (the lane clock) is required")
	}
	if cfg.WoLMAC != "" {
		if _, err := net.ParseMAC(cfg.WoLMAC); err != nil {
			return nil, fmt.Errorf("livebox spies: WoLMAC %q: %v", cfg.WoLMAC, err)
		}
	}
	if len(cfg.LocalIPs) == 0 {
		cfg.LocalIPs = []net.IP{net.ParseIP("192.0.2.1")}
	}
	for _, ip := range cfg.LocalIPs {
		if ip.Equal(box) {
			return nil, fmt.Errorf("livebox spies: LocalAddrs must not list the box IP %s (DestIsLocal would refuse the NAS)", cfg.BoxIP)
		}
	}
	if cfg.LocalHost == "" {
		cfg.LocalHost = "livebox-harness"
	}
	return &NASSpies{cfg: cfg}, nil
}

// IsHarnessSpy makes the spy set a SafetySpyWitness. A nil set is not a spy.
func (s *NASSpies) IsHarnessSpy() bool { return s != nil }

// Deps returns base with every network, power, tool and disk seam replaced by a spy. base keeps its
// app-supplied fields (Settings, Secrets, ClockResult, Log). A nil Now is filled from the spy clock,
// and a nil Log becomes a discard logger.
func (s *NASSpies) Deps(base nas.Deps) nas.Deps {
	d := base
	d.Sleep = s.sleep
	d.Dial = s.dial
	d.SendUDP = s.sendUDP
	d.WNet = spyWNet{s: s}
	d.DiskFree = s.diskFree
	d.RunTool = s.runTool
	d.LocalAddrs = s.localAddrs
	d.LookupIP = s.lookupIP
	if d.Now == nil {
		d.Now = s.cfg.Now
	}
	if d.Log == nil {
		d.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return d
}

// record appends one call under the lock. Callers hold s.mu or call through record's own lock.
func (s *NASSpies) record(surface, name string, args []string, result string) {
	if len(s.calls) >= spyCallCap {
		panic(fmt.Sprintf("livebox spy: %d calls, the product or the harness is looping (last: %s %s)", spyCallCap, surface, name))
	}
	s.calls = append(s.calls, SpyCall{At: s.cfg.Now(), Surface: surface, Name: name, Args: args, Result: result})
}

// Calls returns a copy of the call log in call order.
func (s *NASSpies) Calls() []SpyCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SpyCall(nil), s.calls...)
}

// Awake reports whether the modelled NAS is currently awake.
func (s *NASSpies) Awake() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.awake
}

// WakePackets is the number of valid magic packets the model has received.
func (s *NASSpies) WakePackets() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.packets
}

// Shutdowns is the number of shutdown tool calls the model has received.
func (s *NASSpies) Shutdowns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shutdowns
}

// DialedAddrs returns every address passed to Dial, for S-GO-NET (SafetyContext.OutboundDials).
func (s *NASSpies) DialedAddrs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		if c.Surface == "Dial" {
			out = append(out, c.Name)
		}
	}
	return out
}

// dial answers only port 445 on BoxIP, and only while the model is awake. It returns one end of an
// in-memory pipe whose other end is already closed, so nothing touches the network.
func (s *NASSpies) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != s.cfg.BoxIP || port != "445" {
		s.record("Dial", addr, []string{network}, "refused: only the NAS on port 445 is modelled")
		return nil, fmt.Errorf("livebox spy: dial %s refused, only %s:445 is modelled", addr, s.cfg.BoxIP)
	}
	if !s.awake {
		s.record("Dial", addr, []string{network}, "asleep: connection refused")
		return nil, errors.New("connection refused (livebox NAS model: asleep)")
	}
	s.record("Dial", addr, []string{network}, "awake: in-memory pipe")
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

// sendUDP never sends. A valid magic packet for the NAS MAC (and broadcast, when set) wakes the model.
// Anything else is refused and does not wake it.
func (s *NASSpies) sendUDP(addr string, payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		s.record("SendUDP", addr, nil, "refused: address is not host:port")
		return fmt.Errorf("livebox spy: UDP address %q is not host:port", addr)
	}
	if s.cfg.WoLBroadcast != "" && host != s.cfg.WoLBroadcast {
		s.record("SendUDP", addr, nil, "refused: not the WoL broadcast")
		return fmt.Errorf("livebox spy: UDP to %s refused, the WoL broadcast is %s", host, s.cfg.WoLBroadcast)
	}
	mac, ok := magicMAC(payload)
	if !ok {
		s.record("SendUDP", addr, nil, "refused: not a magic packet")
		return errors.New("livebox spy: payload is not a WoL magic packet")
	}
	if s.cfg.WoLMAC != "" {
		want, _ := net.ParseMAC(s.cfg.WoLMAC)
		if !strings.EqualFold(mac.String(), want.String()) {
			s.record("SendUDP", addr, nil, "refused: magic packet for another MAC")
			return fmt.Errorf("livebox spy: magic packet for %s, the NAS is %s", mac, want)
		}
	}
	s.packets++
	if s.faults.NoWake {
		s.record("SendUDP", addr, []string{mac.String()}, "magic packet: NAS does not answer (fault)")
		return nil
	}
	s.awake = true
	s.record("SendUDP", addr, []string{mac.String()}, "magic packet: NAS awake (nothing sent)")
	return nil
}

// magicMAC returns the MAC of a WoL magic packet: 6 x 0xFF then the 6-byte MAC repeated 16 times.
func magicMAC(p []byte) (net.HardwareAddr, bool) {
	if len(p) != 102 {
		return nil, false
	}
	for i := 0; i < 6; i++ {
		if p[i] != 0xFF {
			return nil, false
		}
	}
	mac := net.HardwareAddr(append([]byte(nil), p[6:12]...))
	for r := 1; r < 16; r++ {
		for i := 0; i < 6; i++ {
			if p[6+r*6+i] != mac[i] {
				return nil, false
			}
		}
	}
	return mac, true
}

// runTool never executes anything. A shutdown call puts the model to sleep and returns a scripted
// success. Any other tool returns a spawn error, so an unexpected tool shows up as a failure.
func (s *NASSpies) runTool(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return winsys.ToolResult{SpawnErr: err}
	}
	if name == "shutdown" {
		s.shutdowns++
		s.awake = false
		s.record("RunTool", name, append([]string(nil), args...), "shutdown recorded: NAS asleep (nothing powered off)")
		return winsys.ToolResult{Exit: 0, Stdout: "livebox spy: shutdown recorded"}
	}
	s.record("RunTool", name, append([]string(nil), args...), "refused: tool is not modelled")
	return winsys.ToolResult{Exit: -1, SpawnErr: fmt.Errorf("livebox spy: tool %q is not modelled and is not run", name)}
}

// sleep never waits in real time, but simulated time passes, so wake and verify loops reach their deadlines.
func (s *NASSpies) sleep(ctx context.Context, d time.Duration) error {
	s.mu.Lock()
	s.record("Sleep", d.String(), nil, "simulated")
	s.mu.Unlock()
	if s.cfg.Advance != nil {
		s.cfg.Advance(d)
	}
	return ctx.Err()
}

func (s *NASSpies) diskFree(path string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	free := s.cfg.FreeBytes
	if s.faults.FullDisk {
		free = 1 << 20
	}
	s.record("DiskFree", path, nil, fmt.Sprintf("%d bytes", free))
	return free, nil
}

func (s *NASSpies) localAddrs() ([]net.IP, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("LocalAddrs", s.cfg.LocalHost, nil, fmt.Sprintf("%d addresses", len(s.cfg.LocalIPs)))
	return append([]net.IP(nil), s.cfg.LocalIPs...), s.cfg.LocalHost, nil
}

// lookupIP answers IP literals as themselves, the configured NAS name as BoxIP, and nothing else.
// No DNS query is made.
func (s *NASSpies) lookupIP(ctx context.Context, host string) ([]net.IP, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ip := net.ParseIP(host); ip != nil {
		s.record("LookupIP", host, nil, "literal")
		return []net.IP{ip}, nil
	}
	if s.cfg.NASHost != "" && strings.EqualFold(host, s.cfg.NASHost) {
		s.record("LookupIP", host, nil, "NAS name: box IP")
		return []net.IP{net.ParseIP(s.cfg.BoxIP)}, nil
	}
	s.record("LookupIP", host, nil, "refused: no DNS in the harness")
	return nil, fmt.Errorf("livebox spy: lookup of %q refused, no DNS in the harness", host)
}

// spyWNet is the WNet seam. Add and Cancel are recorded and succeed; no credential is recorded.
type spyWNet struct{ s *NASSpies }

func (w spyWNet) Add(remote, user, _ string, explicit bool) error {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	if err := w.s.faults.AuthErr; err != nil {
		w.s.record("WNet", "Add", []string{remote, user, fmt.Sprint(explicit)}, "refused (fault): "+err.Error())
		return err
	}
	w.s.record("WNet", "Add", []string{remote, user, fmt.Sprint(explicit)}, "recorded (password not logged)")
	return nil
}

func (w spyWNet) Cancel(remote string, force bool) error {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	w.s.record("WNet", "Cancel", []string{remote, fmt.Sprint(force)}, "recorded")
	return nil
}

var _ winsys.WNet = spyWNet{}
