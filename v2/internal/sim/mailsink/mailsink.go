//go:build sim

// Package mailsink is the mail actor's SMTP server (HARNESS.md section 3, "Mail"): 127.0.0.1 only,
// STARTTLS with a certificate from the lane's lab CA, AUTH PLAIN and LOGIN. Every accepted message is
// kept (lab time, envelope, subject, body, raw bytes) for the judge.
//
// The protocol code is adapted from internal/testsupport/smtpsink; it is copied, not imported, because
// non-test code may not import testsupport (internal/paths, PTH-008).
//
// Modes (SIMULATION.md 2.7): up; down (connection refused: the listener is closed); slow (every reply
// delayed); login_refused (535); rcpt_refused (one address refused with 550); bad_cert (STARTTLS with a
// certificate the lab CA did not sign); drop_mid (the connection is closed in the middle of DATA).
package mailsink

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Modes.
const (
	Up           = "up"
	Down         = "down"
	Slow         = "slow"
	LoginRefused = "login_refused"
	RcptRefused  = "rcpt_refused"
	BadCert      = "bad_cert"
	DropMid      = "drop_mid"
)

// Modes lists every mode.
var Modes = []string{Up, Down, Slow, LoginRefused, RcptRefused, BadCert, DropMid}

// Mail is one accepted message.
type Mail struct {
	N       int       `json:"n"`
	LabTime time.Time `json:"lab_time"`
	Real    time.Time `json:"real_time"`
	From    string    `json:"from"`
	To      []string  `json:"to"`
	Subject string    `json:"subject"`
	Body    string    `json:"body"`
	TLS     bool      `json:"tls"`
	User    string    `json:"auth_user"`
	RawFile string    `json:"raw_file"`
}

// Event is something the sink saw (for the observed-outputs log).
type Event struct {
	Real time.Time
	Text string
}

// Options configure the sink.
type Options struct {
	Addr     string // "127.0.0.1:18600"
	User     string
	Pass     string
	Cert     tls.Certificate // signed by the lab CA
	BadCert  tls.Certificate // signed by another CA (bad_cert mode)
	Dir      string          // where accepted mails are saved
	LabNow   func() time.Time
	OnEvent  func(Event)
	SlowWait time.Duration // per reply in slow mode, default 20 s
}

// Sink is the server.
type Sink struct {
	o Options

	mu      sync.Mutex
	mode    string
	rcpt    string // refused address in rcpt_refused mode ("" = the first recipient of each message)
	ln      net.Listener
	conns   map[net.Conn]struct{}
	n       int
	wg      sync.WaitGroup
	closing bool
}

// Start starts the sink in mode Up.
func Start(o Options) (*Sink, error) {
	if o.SlowWait == 0 {
		o.SlowWait = 20 * time.Second
	}
	if o.LabNow == nil {
		o.LabNow = time.Now
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return nil, err
	}
	s := &Sink{o: o, conns: map[net.Conn]struct{}{}}
	// Continue numbering after mails kept by an earlier run of the lane.
	if es, err := os.ReadDir(o.Dir); err == nil {
		for _, e := range es {
			var k int
			if _, err := fmt.Sscanf(e.Name(), "mail-%06d.json", &k); err == nil && k > s.n {
				s.n = k
			}
		}
	}
	if err := s.SetMode(Up, ""); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Sink) event(f string, a ...any) {
	if s.o.OnEvent != nil {
		s.o.OnEvent(Event{Real: time.Now(), Text: fmt.Sprintf(f, a...)})
	}
}

// Mode returns the current mode.
func (s *Sink) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

// SetMode changes the mode. arg is the refused address for rcpt_refused.
func (s *Sink) SetMode(mode, arg string) error {
	known := false
	for _, m := range Modes {
		known = known || m == mode
	}
	if !known {
		return fmt.Errorf("mailsink: unknown mode %q", mode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode, s.rcpt = mode, arg
	if mode == Down {
		if s.ln != nil {
			_ = s.ln.Close()
			s.ln = nil
		}
		for c := range s.conns {
			_ = c.Close()
		}
		return nil
	}
	if s.ln == nil {
		ln, err := net.Listen("tcp", s.o.Addr)
		if err != nil {
			return err
		}
		s.ln = ln
		s.wg.Add(1)
		go s.accept(ln)
	}
	return nil
}

// SetSlowWait sets the delay of every reply in slow mode.
func (s *Sink) SetSlowWait(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.o.SlowWait = d
}

// Addr returns the listening address ("" when down).
func (s *Sink) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Close stops the sink.
func (s *Sink) Close() {
	s.mu.Lock()
	s.closing = true
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Sink) accept(ln net.Listener) {
	defer s.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if ta, ok := c.RemoteAddr().(*net.TCPAddr); ok && !ta.IP.IsLoopback() {
			_ = c.Close()
			continue
		}
		s.mu.Lock()
		if s.closing {
			s.mu.Unlock()
			_ = c.Close()
			return
		}
		s.conns[c] = struct{}{}
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, c)
				s.mu.Unlock()
				_ = c.Close()
			}()
			s.serve(c)
		}()
	}
}

func (s *Sink) cur() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode, s.rcpt
}

func (s *Sink) reply(tp *textproto.Conn, f string, a ...any) {
	if m, _ := s.cur(); m == Slow {
		s.mu.Lock()
		d := s.o.SlowWait
		s.mu.Unlock()
		time.Sleep(d)
	}
	_ = tp.PrintfLine(f, a...)
}

func (s *Sink) serve(conn net.Conn) {
	var rw net.Conn = conn
	tp := textproto.NewConn(rw)
	s.reply(tp, "220 127.0.0.1 ESMTP aamsim mail actor")
	var (
		isTLS, authed bool
		user, from    string
		to            []string
	)
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, arg := splitCmd(line)
		mode, refused := s.cur()
		switch verb {
		case "EHLO", "HELO":
			if verb == "HELO" {
				s.reply(tp, "250 127.0.0.1")
				continue
			}
			_ = tp.PrintfLine("250-127.0.0.1")
			if !isTLS {
				_ = tp.PrintfLine("250-STARTTLS")
			}
			s.reply(tp, "250 AUTH PLAIN LOGIN")
		case "STARTTLS":
			if isTLS {
				s.reply(tp, "502 5.5.1 already in TLS")
				continue
			}
			s.reply(tp, "220 2.0.0 Ready to start TLS")
			cert := s.o.Cert
			if mode == BadCert {
				cert = s.o.BadCert
			}
			tc := tls.Server(rw, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
			if err := tc.Handshake(); err != nil {
				s.event("mail: TLS handshake failed (%s mode): %v", mode, err)
				return
			}
			rw, tp, isTLS = tc, textproto.NewConn(tc), true
			from, to = "", nil
		case "AUTH":
			if !isTLS {
				s.reply(tp, "530 5.7.0 Must issue a STARTTLS command first")
				continue
			}
			u, p, ok := handleAuth(tp, arg)
			if !ok {
				return
			}
			if mode == LoginRefused || u != s.o.User || p != s.o.Pass {
				s.event("mail: login refused for %q (%s)", u, mode)
				s.reply(tp, "535 5.7.8 Authentication credentials invalid")
				continue
			}
			authed, user = true, u
			s.reply(tp, "235 2.7.0 Authentication successful")
		case "MAIL":
			if !authed {
				s.reply(tp, "530 5.7.0 Authentication required")
				continue
			}
			from, to = extractAddr(arg), nil
			s.reply(tp, "250 2.1.0 OK")
		case "RCPT":
			addr := extractAddr(arg)
			if mode == RcptRefused && (strings.EqualFold(addr, refused) || (refused == "" && len(to) == 0)) {
				s.event("mail: recipient %s refused", addr)
				s.reply(tp, "550 5.1.1 Recipient address rejected")
				continue
			}
			to = append(to, addr)
			s.reply(tp, "250 2.1.5 OK")
		case "DATA":
			if len(to) == 0 {
				s.reply(tp, "503 5.5.1 No valid recipients")
				continue
			}
			s.reply(tp, "354 End data with <CR><LF>.<CR><LF>")
			if mode == DropMid {
				// Read a little of the message, then drop the connection.
				buf := make([]byte, 64)
				_, _ = rw.Read(buf)
				s.event("mail: connection dropped in the middle of a message from %s", from)
				return
			}
			var raw bytes.Buffer
			if _, err := io.Copy(&raw, bufio.NewReader(tp.DotReader())); err != nil {
				return
			}
			m, err := s.save(from, to, raw.Bytes(), isTLS, user)
			if err != nil {
				s.reply(tp, "451 4.3.0 could not store: %v", err)
				continue
			}
			s.event("mail %d accepted: %q to %s", m.N, m.Subject, strings.Join(m.To, ", "))
			from, to = "", nil
			s.reply(tp, "250 2.0.0 OK")
		case "RSET":
			from, to = "", nil
			s.reply(tp, "250 2.0.0 OK")
		case "NOOP":
			s.reply(tp, "250 2.0.0 OK")
		case "QUIT":
			_ = tp.PrintfLine("221 2.0.0 Bye")
			return
		default:
			s.reply(tp, "502 5.5.2 Command not implemented")
		}
	}
}

func (s *Sink) save(from string, to []string, raw []byte, isTLS bool, user string) (Mail, error) {
	s.mu.Lock()
	s.n++
	n := s.n
	s.mu.Unlock()
	m := Mail{N: n, LabTime: s.o.LabNow(), Real: time.Now(), From: from, To: append([]string(nil), to...), TLS: isTLS, User: user}
	if msg, err := mail.ReadMessage(bytes.NewReader(raw)); err == nil {
		subj := msg.Header.Get("Subject")
		if d, err := new(mime.WordDecoder).DecodeHeader(subj); err == nil {
			subj = d
		}
		m.Subject = subj
		if b, err := io.ReadAll(msg.Body); err == nil {
			m.Body = string(b)
		}
	}
	m.RawFile = fmt.Sprintf("mail-%06d.eml", n)
	if err := os.WriteFile(filepath.Join(s.o.Dir, m.RawFile), raw, 0o644); err != nil {
		return m, err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return m, os.WriteFile(filepath.Join(s.o.Dir, fmt.Sprintf("mail-%06d.json", n)), b, 0o644)
}

// Load reads every saved mail of a folder, in order.
func Load(dir string) ([]Mail, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Mail
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), "mail-") || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var m Mail
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func handleAuth(tp *textproto.Conn, arg string) (string, string, bool) {
	parts := strings.Fields(arg)
	if len(parts) == 0 {
		_ = tp.PrintfLine("501 Syntax error")
		return "", "", true
	}
	switch strings.ToUpper(parts[0]) {
	case "PLAIN":
		payload := ""
		if len(parts) > 1 {
			payload = parts[1]
		} else {
			_ = tp.PrintfLine("334 ")
			var err error
			if payload, err = tp.ReadLine(); err != nil {
				return "", "", false
			}
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
		if err != nil {
			return "", "", true
		}
		f := bytes.Split(raw, []byte{0})
		if len(f) >= 3 {
			return string(f[1]), string(f[2]), true
		}
		return "", "", true
	case "LOGIN":
		_ = tp.PrintfLine("334 VXNlcm5hbWU6")
		u64, err := tp.ReadLine()
		if err != nil {
			return "", "", false
		}
		_ = tp.PrintfLine("334 UGFzc3dvcmQ6")
		p64, err := tp.ReadLine()
		if err != nil {
			return "", "", false
		}
		u, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(u64))
		p, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(p64))
		return string(u), string(p), true
	}
	_ = tp.PrintfLine("504 Unrecognized authentication type")
	return "", "", true
}

func splitCmd(line string) (string, string) {
	line = strings.TrimSpace(line)
	if i := strings.IndexByte(line, ' '); i >= 0 {
		return strings.ToUpper(line[:i]), strings.TrimSpace(line[i+1:])
	}
	return strings.ToUpper(line), ""
}

func extractAddr(arg string) string {
	a, b := strings.IndexByte(arg, '<'), strings.IndexByte(arg, '>')
	if a >= 0 && b > a {
		return arg[a+1 : b]
	}
	if i := strings.IndexByte(arg, ':'); i >= 0 {
		rest := strings.TrimSpace(arg[i+1:])
		if sp := strings.IndexByte(rest, ' '); sp >= 0 {
			rest = rest[:sp]
		}
		return rest
	}
	return strings.TrimSpace(arg)
}
