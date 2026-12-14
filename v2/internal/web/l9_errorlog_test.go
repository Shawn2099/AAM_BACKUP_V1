package web

// L9 (CLI flow findings 2026-12-04, fix-batch-203): a browser that rejects the self-signed certificate made the server
// log "http: TLS handshake error ... unknown certificate" at WARN every few minutes. Now one WARN per client IP per
// hour; the repeats go to DEBUG. Other server errors stay at WARN.

import (
	"bytes"
	"log"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestL9_HandshakeErrorsOncePerHourPerClient(t *testing.T) {
	var buf bytes.Buffer
	sl := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	el := log.New(newServerErrorLog(sl, func() time.Time { return now }), "", 0)

	steps := []struct {
		at    time.Duration
		line  string
		level string
	}{
		{0, "http: TLS handshake error from 10.10.151.53:51234: remote error: tls: unknown certificate", "WARN"},
		{5 * time.Minute, "http: TLS handshake error from 10.10.151.53:51240: remote error: tls: unknown certificate", "DEBUG"},
		{6 * time.Minute, "http: TLS handshake error from 10.10.151.60:40000: EOF", "WARN"},
		{59 * time.Minute, "http: TLS handshake error from 10.10.151.53:51300: remote error: tls: unknown certificate", "DEBUG"},
		{61 * time.Minute, "http: TLS handshake error from 10.10.151.53:51310: remote error: tls: unknown certificate", "WARN"},
		{62 * time.Minute, "http: TLS handshake error from [fe80::1%eth0]:443: EOF", "WARN"},
		{63 * time.Minute, "http: superfluous response.WriteHeader call", "WARN"},
		{64 * time.Minute, "http: superfluous response.WriteHeader call", "WARN"},
	}
	start := now
	for i, s := range steps {
		now = start.Add(s.at)
		buf.Reset()
		el.Print(s.line)
		got := buf.String()
		if !strings.Contains(got, "level="+s.level) {
			t.Errorf("step %d (%q at +%v): logged %q, want level %s", i, s.line, s.at, got, s.level)
		}
	}
}

func TestL9_HandshakeClient(t *testing.T) {
	cases := []struct {
		msg, ip string
		ok      bool
	}{
		{"http: TLS handshake error from 10.0.0.1:5000: EOF", "10.0.0.1", true},
		{"http: TLS handshake error from [::1]:5000: EOF", "::1", true},
		{"http: TLS handshake error from 10.0.0.1:5000", "", false},
		{"http: other error", "", false},
	}
	for _, c := range cases {
		ip, ok := handshakeClient(c.msg)
		if ip != c.ip || ok != c.ok {
			t.Errorf("handshakeClient(%q) = %q, %v; want %q, %v", c.msg, ip, ok, c.ip, c.ok)
		}
	}
}

// The map of client addresses stays bounded.
func TestL9_ClientMapBounded(t *testing.T) {
	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	e := newServerErrorLog(slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), func() time.Time { return now })
	for i := 0; i < 5000; i++ {
		e.warnHandshake("10.0."+strconv.Itoa(i/256)+"."+strconv.Itoa(i%256), now)
	}
	if n := len(e.last); n > 1024 {
		t.Fatalf("client map holds %d entries, want at most 1024", n)
	}
}
