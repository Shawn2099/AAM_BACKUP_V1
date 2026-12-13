package nas

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/target"
)

// Wake timing (spec 12 s6.3, s8). wakeTimeout is the 900 s written in NAS-02. The other
// values are PROPOSED: the spec names them without fixing a number, so the tests take them
// from these constants and the owner may retune them.
const (
	downProbes    = 3                 // PROPOSED-ADD DownProbes (spec 12 s8)
	wakePackets   = 3                 // PROPOSED-ADD WakePackets (spec 12 s8)
	wakePacketGap = 1 * time.Second   // PROPOSED-ADD WakePacketGap (spec 12 s8)
	wakeTimeout   = 900 * time.Second // NAS-02 text: "within 900 s"
	wakePoll      = 5 * time.Second   // PROPOSED: spec gives no number
	stabilityWait = 10 * time.Second  // PROPOSED: spec gives no number

	port445DialTimeout = 5 * time.Second // PROPOSED: one TCP probe of port 445 (s6.2)
	wolPort            = 9               // Wake-on-LAN UDP port (s6.3)
)

// wokenFlagKey is the store key of nas_woken_by_us: the RFC 3339 time at which this run saw
// the NAS come up. Shutdown is allowed only while it is set (spec 12 s6.9).
const wokenFlagKey = "nas_woken_by_us"

// MagicPacket builds the 102-byte Wake-on-LAN payload for mac (spec 12 s6.3): six 0xFF bytes
// followed by the 6-byte MAC repeated sixteen times. The MAC is XX:XX:XX:XX:XX:XX or
// XX-XX-XX-XX-XX-XX in any hex case, with one separator style throughout. All-zero and
// all-FF addresses are refused.
func MagicPacket(mac string) ([]byte, error) {
	hw, err := parseWoLMAC(mac)
	if err != nil {
		return nil, err
	}
	pkt := make([]byte, 0, 6+16*len(hw))
	for i := 0; i < 6; i++ {
		pkt = append(pkt, 0xFF)
	}
	for i := 0; i < 16; i++ {
		pkt = append(pkt, hw...)
	}
	return pkt, nil
}

// parseWoLMAC parses a 17-character MAC with ':' or '-' separators into 6 bytes.
func parseWoLMAC(mac string) ([]byte, error) {
	if len(mac) != 17 {
		return nil, fmt.Errorf("MAC %q: want XX:XX:XX:XX:XX:XX or XX-XX-XX-XX-XX-XX", mac)
	}
	sep := mac[2]
	if sep != ':' && sep != '-' {
		return nil, fmt.Errorf("MAC %q: separator must be ':' or '-'", mac)
	}
	hw := make([]byte, 6)
	for i := 0; i < 6; i++ {
		pos := 3 * i
		if i < 5 && mac[pos+2] != sep {
			return nil, fmt.Errorf("MAC %q: mixed or unknown separators", mac)
		}
		b, err := hex.DecodeString(mac[pos : pos+2])
		if err != nil {
			return nil, fmt.Errorf("MAC %q: not hexadecimal", mac)
		}
		hw[i] = b[0]
	}
	allZero, allFF := true, true
	for _, b := range hw {
		if b != 0x00 {
			allZero = false
		}
		if b != 0xFF {
			allFF = false
		}
	}
	if allZero || allFF {
		return nil, fmt.Errorf("MAC %q: all-zero and all-FF addresses are refused", mac)
	}
	return hw, nil
}

// Prepare runs the wake half (s6.3) and then the connect half (s6.4) for the SMB share.
// It returns nil when the share is connected, a *target.FaultError for NAS faults, or the
// context error when ctx is cancelled. NoWake (doctor, setup) only probes and connects.
func (s *SMB) Prepare(ctx context.Context, log *slog.Logger, o target.PrepareOptions) error {
	if log == nil {
		log = s.deps.Log
	}
	if err := s.wake(ctx, log, o); err != nil {
		return err
	}
	return s.connect(log)
}

// wake is the wake half of Prepare (s6.3). It returns nil once port 445 is open and stable,
// so the caller can connect.
func (s *SMB) wake(ctx context.Context, log *slog.Logger, o target.PrepareOptions) error {
	log = log.With("event", "nas_wake")
	// Step 1: down check. Any open probe means the NAS is already up; nothing else happens.
	for i := 0; i < downProbes; i++ {
		if i > 0 {
			if err := s.deps.Sleep(ctx, wakePoll); err != nil {
				return err
			}
		}
		if s.port445Open(ctx) {
			log.Info("nas_wake", "action", "up_already", "host", s.host)
			return nil
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Step 2: seen down.
	log.Info("nas_wake", "action", "down", "host", s.host, "mac_set", s.opts.WoLMAC != "")

	// NoWake (doctor, setup) never wakes the NAS and never touches the flag (R3 G).
	if o.NoWake {
		return &target.FaultError{Code: faults.CodeNAS01, Retryable: true, Detail: "port 445 closed (wake suppressed)"}
	}

	// Step 3: a flag left by an earlier run is stale now that the NAS was seen down.
	s.clearStaleFlag(ctx, log)

	// Step 4.
	if !s.opts.WoLEnabled {
		return &target.FaultError{Code: faults.CodeNAS01, Retryable: true, Detail: "port 445 closed and Wake-on-LAN is off"}
	}

	// Step 5: magic packets to the directed broadcast, one gap apart.
	pkt, err := MagicPacket(s.opts.WoLMAC)
	if err != nil {
		return &target.FaultError{Code: faults.CodeNAS02, Retryable: false, Detail: "Wake-on-LAN MAC is not valid"}
	}
	dest := net.JoinHostPort(s.opts.WoLBroadcast, strconv.Itoa(wolPort))
	failed := 0
	var lastErr error
	for i := 0; i < wakePackets; i++ {
		if i > 0 {
			if err := s.deps.Sleep(ctx, wakePacketGap); err != nil {
				return err
			}
		}
		if err := s.deps.SendUDP(dest, pkt); err != nil {
			failed++
			lastErr = err
			log.Warn("nas_wake", "action", "send_error", "host", s.host, "error", err.Error())
		}
	}
	if failed == wakePackets {
		return &target.FaultError{Code: faults.CodeNAS02, Retryable: true, Detail: "magic packet could not be sent: " + lastErr.Error()}
	}

	// Step 6: poll port 445 until it opens, then wait for it to stay open.
	sentAt := s.deps.Now()
	deadline := sentAt.Add(wakeTimeout)
	flagSet := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.port445Open(ctx) {
			if !flagSet {
				flagSet = true
				s.setWokenFlag(ctx, log, s.deps.Now().In(istZone()).Format(time.RFC3339))
				log.Info("nas_wake", "action", "up", "host", s.host, "elapsed_s", int(s.deps.Now().Sub(sentAt).Seconds()))
			}
			if err := s.deps.Sleep(ctx, stabilityWait); err != nil {
				return err
			}
			if s.port445Open(ctx) {
				return nil
			}
			log.Info("nas_wake", "action", "dropped", "host", s.host)
		}
		if !s.deps.Now().Before(deadline) {
			log.Warn("nas_wake", "action", "timeout", "host", s.host, "elapsed_s", int(s.deps.Now().Sub(sentAt).Seconds()))
			return &target.FaultError{Code: faults.CodeNAS02, Retryable: true,
				Detail: fmt.Sprintf("no answer on port 445 within %d s", int(wakeTimeout/time.Second))}
		}
		if err := s.deps.Sleep(ctx, wakePoll); err != nil {
			return err
		}
	}
}

// port445Open reports whether a TCP connection to the NAS port 445 succeeds (s6.2). Any dial
// error, DNS failure included, counts as closed.
func (s *SMB) port445Open(ctx context.Context) bool {
	dctx, cancel := context.WithTimeout(ctx, port445DialTimeout)
	defer cancel()
	conn, err := s.deps.Dial(dctx, "tcp", net.JoinHostPort(s.host, "445"))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// clearStaleFlag empties nas_woken_by_us when it is set. A read or write error only logs:
// a missing flag means no shutdown, which is the safe direction.
func (s *SMB) clearStaleFlag(ctx context.Context, log *slog.Logger) {
	if s.deps.Settings == nil {
		log.Warn("nas_wake", "action", "flag_read_error", "host", s.host, "error", "no settings store")
		return
	}
	v, _, err := s.deps.Settings.Get(ctx, wokenFlagKey)
	if err != nil {
		log.Warn("nas_wake", "action", "flag_read_error", "host", s.host, "error", err.Error())
		return
	}
	if v == "" {
		return
	}
	s.setWokenFlag(ctx, log, "")
	log.Info("nas_wake", "action", "flag_cleared", "host", s.host)
}

// setWokenFlag writes nas_woken_by_us. A failure is logged and never fails Prepare.
func (s *SMB) setWokenFlag(ctx context.Context, log *slog.Logger, value string) {
	if s.deps.Settings == nil {
		log.Warn("nas_wake", "action", "flag_write_error", "host", s.host, "error", "no settings store")
		return
	}
	if err := s.deps.Settings.Set(ctx, wokenFlagKey, value); err != nil {
		log.Warn("nas_wake", "action", "flag_write_error", "host", s.host, "error", err.Error())
		return
	}
	if value != "" {
		log.Info("nas_wake", "action", "flag_set", "host", s.host)
	}
}

// sleepCtx waits for d or until ctx is done, and returns ctx.Err() when cancelled.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sendBroadcastUDP sends one datagram to addr (a directed broadcast such as
// 192.168.1.255:9). Go sets SO_BROADCAST on UDP sockets on Windows, so the send needs no
// extra option; INT-NAS-006 confirms it on the wire.
func sendBroadcastUDP(addr string, payload []byte) error {
	raddr, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	n, err := conn.Write(payload)
	if err != nil {
		return err
	}
	if n != len(payload) {
		return io.ErrShortWrite
	}
	return nil
}
