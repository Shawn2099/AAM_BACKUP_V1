//go:build sim

// Package wake receives Wake-on-LAN magic packets for the NAS actor. The program sends a real magic
// packet; in a lab lane its destination is the lab wake address on this machine, where this listener
// checks it carries the stand-in NAS's MAC (HARNESS.md section 3, NAS actor, "Wake").
package wake

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// ParseMAC parses XX:XX:XX:XX:XX:XX or XX-XX-XX-XX-XX-XX.
func ParseMAC(s string) (net.HardwareAddr, error) {
	s = strings.TrimSpace(s)
	if len(s) != 17 {
		return nil, fmt.Errorf("MAC %q: want XX:XX:XX:XX:XX:XX", s)
	}
	b, err := hex.DecodeString(strings.NewReplacer(":", "", "-", "").Replace(s))
	if err != nil || len(b) != 6 {
		return nil, fmt.Errorf("MAC %q: not hexadecimal", s)
	}
	return net.HardwareAddr(b), nil
}

// Build returns the 102-byte magic packet for mac (six 0xFF, then the MAC sixteen times).
func Build(mac net.HardwareAddr) []byte {
	p := bytes.Repeat([]byte{0xFF}, 6)
	for i := 0; i < 16; i++ {
		p = append(p, mac...)
	}
	return p
}

// Errors of Parse.
var (
	ErrLength = errors.New("not 102, 106 or 108 bytes")
	ErrSync   = errors.New("does not start with six 0xFF bytes")
	ErrRepeat = errors.New("the MAC is not repeated sixteen times")
)

// Parse checks a datagram is a magic packet and returns the MAC it carries. A SecureOn password of 4 or
// 6 bytes after the 96 MAC bytes is accepted and ignored.
func Parse(p []byte) (net.HardwareAddr, error) {
	switch len(p) {
	case 102, 106, 108:
	default:
		return nil, fmt.Errorf("magic packet of %d bytes: %w", len(p), ErrLength)
	}
	if !bytes.Equal(p[:6], bytes.Repeat([]byte{0xFF}, 6)) {
		return nil, ErrSync
	}
	mac := p[6:12]
	for i := 1; i < 16; i++ {
		if !bytes.Equal(p[6+6*i:12+6*i], mac) {
			return nil, ErrRepeat
		}
	}
	return net.HardwareAddr(append([]byte(nil), mac...)), nil
}

// Packet is one datagram received.
type Packet struct {
	At    time.Time // real time
	From  string
	MAC   string // "" when invalid
	Valid bool   // a magic packet for the expected MAC
	Err   string
}

// Validate is Parse plus the MAC comparison.
func Validate(p []byte, want net.HardwareAddr) Packet {
	mac, err := Parse(p)
	if err != nil {
		return Packet{Err: err.Error()}
	}
	if !bytes.Equal(mac, want) {
		return Packet{MAC: mac.String(), Err: "magic packet for another MAC " + mac.String()}
	}
	return Packet{MAC: mac.String(), Valid: true}
}

// Listener receives datagrams on a loopback UDP address.
type Listener struct {
	conn *net.UDPConn
	want net.HardwareAddr
	on   func(Packet)
	wg   sync.WaitGroup
}

// Listen starts a listener on addr ("127.0.0.1:18700"). on is called for every datagram, valid or not.
// Only loopback addresses are accepted, so the listener never answers the network.
func Listen(addr string, want net.HardwareAddr, on func(Packet)) (*Listener, error) {
	ua, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil, err
	}
	if !ua.IP.IsLoopback() {
		return nil, fmt.Errorf("wake listener %s: loopback addresses only", addr)
	}
	c, err := net.ListenUDP("udp4", ua)
	if err != nil {
		return nil, err
	}
	l := &Listener{conn: c, want: want, on: on}
	l.wg.Add(1)
	go l.loop()
	return l, nil
}

func (l *Listener) loop() {
	defer l.wg.Done()
	buf := make([]byte, 2048)
	for {
		n, from, err := l.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		p := Validate(buf[:n], l.want)
		p.At, p.From = time.Now(), from.String()
		if l.on != nil {
			l.on(p)
		}
	}
}

// Addr returns the bound address.
func (l *Listener) Addr() string { return l.conn.LocalAddr().String() }

// Close stops the listener.
func (l *Listener) Close() error {
	err := l.conn.Close()
	l.wg.Wait()
	return err
}

// Send sends one magic packet for mac to addr (used by the stand-in program and the tests).
func Send(addr string, mac net.HardwareAddr) error {
	c, err := net.Dial("udp4", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Write(Build(mac))
	return err
}
