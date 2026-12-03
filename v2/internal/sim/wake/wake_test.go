//go:build sim

package wake

import (
	"errors"
	"testing"
	"time"
)

func TestParseAndValidate(t *testing.T) {
	mac, err := ParseMAC("02-AA-51-00-00-0A")
	if err != nil {
		t.Fatal(err)
	}
	p := Build(mac)
	if len(p) != 102 {
		t.Fatalf("len %d", len(p))
	}
	if got := Validate(p, mac); !got.Valid || got.MAC != "02:aa:51:00:00:0a" {
		t.Fatalf("valid packet: %+v", got)
	}
	// SecureOn password tail
	if got := Validate(append(append([]byte(nil), p...), 1, 2, 3, 4), mac); !got.Valid {
		t.Fatalf("with password: %+v", got)
	}
	other, _ := ParseMAC("02:aa:51:00:00:0b")
	if got := Validate(p, other); got.Valid || got.MAC == "" {
		t.Fatalf("other MAC accepted: %+v", got)
	}
	bad := append([]byte(nil), p...)
	bad[0] = 0
	if _, err := Parse(bad); !errors.Is(err, ErrSync) {
		t.Fatalf("sync: %v", err)
	}
	bad = append([]byte(nil), p...)
	bad[50] ^= 1
	if _, err := Parse(bad); !errors.Is(err, ErrRepeat) {
		t.Fatalf("repeat: %v", err)
	}
	if _, err := Parse(p[:101]); !errors.Is(err, ErrLength) {
		t.Fatalf("length: %v", err)
	}
	for _, s := range []string{"", "02:aa:51:00:00", "zz:aa:51:00:00:0a"} {
		if _, err := ParseMAC(s); err == nil {
			t.Errorf("MAC %q accepted", s)
		}
	}
}

func TestListener(t *testing.T) {
	mac, _ := ParseMAC("02:aa:51:00:00:0a")
	got := make(chan Packet, 4)
	l, err := Listen("127.0.0.1:0", mac, func(p Packet) { got <- p })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := Send(l.Addr(), mac); err != nil {
		t.Fatal(err)
	}
	other, _ := ParseMAC("02:aa:51:00:00:0b")
	_ = Send(l.Addr(), other)
	for i, want := range []bool{true, false} {
		select {
		case p := <-got:
			if p.Valid != want {
				t.Fatalf("packet %d: %+v", i, p)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no packet")
		}
	}
	if _, err := Listen("0.0.0.0:0", mac, nil); err == nil {
		t.Fatal("non-loopback listener accepted")
	}
}
