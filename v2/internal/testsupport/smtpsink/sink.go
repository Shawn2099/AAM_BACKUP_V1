// Package smtpsink provides an in-process loopback SMTP server with STARTTLS for tests.
package smtpsink

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"mime"
	"net"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Mail is a message captured by the sink.
type Mail struct {
	From     string
	To       []string
	Data     []byte
	Subject  string
	Body     string
	Headers  mail.Header
	TLS      bool
	AuthUser string
	At       time.Time
}

// Options configures Start.
type Options struct {
	RequireAuth bool
	AuthUser    string
	AuthPass    string
	STARTTLS    bool
	ImplicitTLS bool // TLS from the first byte, as on port 465 (2.1 B11); STARTTLS is then not offered
	Cert        *tls.Certificate
}

type failRule struct {
	cmd  string // "", "AUTH", "MAIL", "RCPT", "DATA"
	rcpt string // optional target recipient for RCPT
	code int    // 0 = close socket immediately
	text string
	left int
}

// Sink is an in-process loopback SMTP server.
type Sink struct {
	ln       net.Listener
	opts     Options
	tlsCfg   *tls.Config
	caPool   *x509.CertPool
	host     string
	port     int

	mu      sync.Mutex
	mails   []Mail
	fails   []failRule
	stall   bool
	closed  bool
	conns   map[net.Conn]struct{}
	notify  chan struct{}
	wg      sync.WaitGroup
}

// Start starts a loopback SMTP sink on 127.0.0.1:0.
func Start(t testing.TB, o Options) *Sink {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("smtpsink listen: %v", err)
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)

	cert, pool, err := buildSelfSignedCert(o.Cert)
	if err != nil {
		_ = ln.Close()
		t.Fatalf("smtpsink cert: %v", err)
	}

	s := &Sink{
		ln:   ln,
		opts: o,
		tlsCfg: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		},
		caPool: pool,
		host:   "127.0.0.1",
		port:   tcpAddr.Port,
		conns:  make(map[net.Conn]struct{}),
		notify: make(chan struct{}, 64),
	}

	t.Cleanup(s.Close)
	s.wg.Add(1)
	go s.acceptLoop()
	return s
}

func buildSelfSignedCert(provided *tls.Certificate) (tls.Certificate, *x509.CertPool, error) {
	if provided != nil {
		pool := x509.NewCertPool()
		if len(provided.Certificate) > 0 {
			if c, err := x509.ParseCertificate(provided.Certificate[0]); err == nil {
				pool.AddCert(c)
			}
		}
		return *provided, pool, nil
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost", "127.0.0.1"},
		IsCA:         true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certObj, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(certObj)
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}, pool, nil
}

// Addr returns the host and port the sink listens on.
func (s *Sink) Addr() (string, int) {
	return s.host, s.port
}

// CA returns the CertPool trusting the sink's STARTTLS certificate.
func (s *Sink) CA() *x509.CertPool {
	return s.caPool
}

// Mails returns a copy of all captured messages in arrival order.
func (s *Sink) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Mail, len(s.mails))
	copy(out, s.mails)
	return out
}

// FailNext scripts the next n DATA completions (or AUTH for 535/534) to reply with code and text (code 0 closes the socket).
func (s *Sink) FailNext(n int, code int, text string) {
	if n <= 0 {
		return
	}
	cmd := "DATA"
	if code == 535 || code == 534 {
		cmd = "AUTH"
	}
	s.FailCommand(cmd, n, code, text)
}

// ClearFails drops every scripted failure that is left: the mail server is well again.
func (s *Sink) ClearFails() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails = nil
}

// FailCommand scripts the next n occurrences of cmd ("AUTH", "MAIL", "RCPT", "DATA") to reply with code and text.
func (s *Sink) FailCommand(cmd string, n int, code int, text string) {
	if n <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails = append(s.fails, failRule{
		cmd:  strings.ToUpper(cmd),
		code: code,
		text: text,
		left: n,
	})
}

// FailRCPT scripts a specific recipient address to be rejected n times.
func (s *Sink) FailRCPT(addr string, n int, code int, text string) {
	if n <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails = append(s.fails, failRule{
		cmd:  "RCPT",
		rcpt: strings.ToLower(strings.TrimSpace(addr)),
		code: code,
		text: text,
		left: n,
	})
}

// SetStallAfterEHLO causes the server to hang after replying to EHLO (for timeout tests).
func (s *Sink) SetStallAfterEHLO(stall bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stall = stall
}

func (s *Sink) popFail(cmd string, arg string) (bool, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.fails {
		r := &s.fails[i]
		if r.left <= 0 {
			continue
		}
		if r.cmd != "" && r.cmd != cmd {
			continue
		}
		if r.rcpt != "" && !strings.EqualFold(r.rcpt, arg) {
			continue
		}
		r.left--
		code, text := r.code, r.text
		if r.left == 0 {
			s.fails = append(s.fails[:i], s.fails[i+1:]...)
		}
		return true, code, text
	}
	return false, 0, ""
}

// Wait blocks up to d until at least n mails have been received.
func (s *Sink) Wait(d time.Duration, n int) bool {
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	for {
		s.mu.Lock()
		got := len(s.mails)
		s.mu.Unlock()
		if got >= n {
			return true
		}
		select {
		case <-s.notify:
		case <-deadline.C:
			return false
		}
	}
}

// Close shuts down the listener and any active connections.
func (s *Sink) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	_ = s.ln.Close()
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Sink) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		// Loopback only guard.
		if tcp, ok := conn.RemoteAddr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() {
			_ = conn.Close()
			continue
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()

		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, c)
				s.mu.Unlock()
				_ = c.Close()
			}()
			s.serveConn(c)
		}(conn)
	}
}

func (s *Sink) serveConn(conn net.Conn) {
	rw := conn
	if s.opts.ImplicitTLS {
		rw = tls.Server(conn, s.tlsCfg)
	}
	tp := textproto.NewConn(rw)
	_ = tp.PrintfLine("220 127.0.0.1 ESMTP smtpsink")

	var (
		isTLS    = s.opts.ImplicitTLS
		authed   bool
		authUser string
		from     string
		to       []string
	)

	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, arg := splitCmd(line)
		switch verb {
		case "EHLO", "HELO":
			if verb == "HELO" {
				_ = tp.PrintfLine("250 127.0.0.1")
			} else {
				_ = tp.PrintfLine("250-127.0.0.1")
				if s.opts.STARTTLS && !isTLS {
					_ = tp.PrintfLine("250-STARTTLS")
				}
				_ = tp.PrintfLine("250 AUTH PLAIN LOGIN")
			}
			s.mu.Lock()
			stalled := s.stall
			s.mu.Unlock()
			if stalled {
				// Block until connection closes.
				buf := make([]byte, 1)
				_, _ = rw.Read(buf)
				return
			}

		case "STARTTLS":
			if !s.opts.STARTTLS || isTLS {
				_ = tp.PrintfLine("502 Command not implemented")
				continue
			}
			_ = tp.PrintfLine("220 2.0.0 Ready to start TLS")
			tlsConn := tls.Server(rw, s.tlsCfg)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			rw = tlsConn
			tp = textproto.NewConn(rw)
			isTLS = true
			from = ""
			to = nil

		case "AUTH":
			if fail, code, text := s.popFail("AUTH", ""); fail {
				if code == 0 {
					return
				}
				_ = tp.PrintfLine("%d %s", code, text)
				continue
			}
			user, pass, ok := s.handleAuth(tp, arg)
			if !ok {
				return
			}
			if s.opts.RequireAuth && (user != s.opts.AuthUser || pass != s.opts.AuthPass) {
				_ = tp.PrintfLine("535 5.7.8 Authentication credentials invalid")
				continue
			}
			authed = true
			authUser = user
			_ = tp.PrintfLine("235 2.7.0 Authentication successful")

		case "MAIL":
			if s.opts.RequireAuth && !authed {
				_ = tp.PrintfLine("530 5.7.0 Authentication required")
				continue
			}
			if fail, code, text := s.popFail("MAIL", ""); fail {
				if code == 0 {
					return
				}
				_ = tp.PrintfLine("%d %s", code, text)
				continue
			}
			from = extractAddr(arg)
			to = nil
			_ = tp.PrintfLine("250 2.1.0 OK")

		case "RCPT":
			addr := extractAddr(arg)
			if fail, code, text := s.popFail("RCPT", addr); fail {
				if code == 0 {
					return
				}
				_ = tp.PrintfLine("%d %s", code, text)
				continue
			}
			to = append(to, addr)
			_ = tp.PrintfLine("250 2.1.5 OK")

		case "DATA":
			if len(to) == 0 {
				_ = tp.PrintfLine("503 Bad sequence of commands")
				continue
			}
			_ = tp.PrintfLine("354 End data with <CR><LF>.<CR><LF>")
			raw, err := readDotBytes(tp)
			if err != nil {
				return
			}
			if fail, code, text := s.popFail("DATA", ""); fail {
				if code == 0 {
					return
				}
				_ = tp.PrintfLine("%d %s", code, text)
				continue
			}
			m := parseCapturedMail(from, to, raw, isTLS, authUser)
			s.mu.Lock()
			s.mails = append(s.mails, m)
			s.mu.Unlock()
			select {
			case s.notify <- struct{}{}:
			default:
			}
			from = ""
			to = nil
			_ = tp.PrintfLine("250 2.0.0 OK")

		case "RSET":
			from = ""
			to = nil
			_ = tp.PrintfLine("250 2.0.0 OK")

		case "NOOP":
			_ = tp.PrintfLine("250 2.0.0 OK")

		case "QUIT":
			_ = tp.PrintfLine("221 2.0.0 Bye")
			return

		default:
			_ = tp.PrintfLine("502 Command not implemented")
		}
	}
}

func (s *Sink) handleAuth(tp *textproto.Conn, arg string) (string, string, bool) {
	parts := strings.Fields(arg)
	if len(parts) == 0 {
		_ = tp.PrintfLine("501 Syntax error")
		return "", "", true
	}
	mech := strings.ToUpper(parts[0])
	switch mech {
	case "PLAIN":
		var payload string
		if len(parts) > 1 {
			payload = parts[1]
		} else {
			_ = tp.PrintfLine("334 ")
			var err error
			payload, err = tp.ReadLine()
			if err != nil {
				return "", "", false
			}
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
		if err != nil {
			return "", "", true
		}
		fields := bytes.Split(raw, []byte{0})
		if len(fields) >= 3 {
			return string(fields[1]), string(fields[2]), true
		}
		return "", "", true
	case "LOGIN":
		_ = tp.PrintfLine("334 VXNlcm5hbWU6")
		uB64, err := tp.ReadLine()
		if err != nil {
			return "", "", false
		}
		_ = tp.PrintfLine("334 UGFzc3dvcmQ6")
		pB64, err := tp.ReadLine()
		if err != nil {
			return "", "", false
		}
		u, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(uB64))
		p, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(pB64))
		return string(u), string(p), true
	default:
		_ = tp.PrintfLine("504 Unrecognized authentication type")
		return "", "", true
	}
}

func splitCmd(line string) (string, string) {
	line = strings.TrimSpace(line)
	if idx := strings.IndexByte(line, ' '); idx >= 0 {
		return strings.ToUpper(line[:idx]), strings.TrimSpace(line[idx+1:])
	}
	return strings.ToUpper(line), ""
}

func extractAddr(arg string) string {
	start := strings.IndexByte(arg, '<')
	end := strings.IndexByte(arg, '>')
	if start >= 0 && end > start {
		return arg[start+1 : end]
	}
	if idx := strings.IndexByte(arg, ':'); idx >= 0 {
		rest := strings.TrimSpace(arg[idx+1:])
		if sp := strings.IndexByte(rest, ' '); sp >= 0 {
			rest = rest[:sp]
		}
		return rest
	}
	return strings.TrimSpace(arg)
}

func readDotBytes(tp *textproto.Conn) ([]byte, error) {
	var buf bytes.Buffer
	dr := tp.DotReader()
	_, err := io.Copy(&buf, bufio.NewReader(dr))
	return buf.Bytes(), err
}

func parseCapturedMail(from string, to []string, raw []byte, isTLS bool, authUser string) Mail {
	toCopy := make([]string, len(to))
	copy(toCopy, to)
	m := Mail{
		From:     from,
		To:       toCopy,
		Data:     raw,
		TLS:      isTLS,
		AuthUser: authUser,
		At:       time.Now(),
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return m
	}
	m.Headers = msg.Header
	dec := new(mime.WordDecoder)
	subj := msg.Header.Get("Subject")
	if decoded, err := dec.DecodeHeader(subj); err == nil {
		m.Subject = decoded
	} else {
		m.Subject = subj
	}
	bodyBytes, err := io.ReadAll(msg.Body)
	if err == nil {
		// Quoted-printable soft line breaks only wrap long lines: join them so a phrase is found wherever the wrap fell.
		m.Body = strings.NewReplacer("=\r\n", "", "=\n", "").Replace(string(bodyBytes))
	}
	return m
}

// JoinHostPort returns host:port formatted for net.Dial.
func (s *Sink) JoinHostPort() string {
	return net.JoinHostPort(s.host, strconv.Itoa(s.port))
}

// ParseCode extracts a 3-digit SMTP code if needed in tests.
func ParseCode(line string) int {
	if len(line) < 3 {
		return 0
	}
	c, _ := strconv.Atoi(line[:3])
	return c
}

// FormatAddr formats host:port.
func FormatAddr(host string, port int) string {
	return fmt.Sprintf("%s:%d", host, port)
}
