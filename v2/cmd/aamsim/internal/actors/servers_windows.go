//go:build sim && windows

package actors

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"aam/internal/sim/labca"
	"aam/internal/sim/mailsink"
	"aam/internal/sim/scenario"
)

// PKIDir is the lane's certificate folder (the CA key stays here).
func PKIDir(e *Env) string { return filepath.Join(e.Plan.Base, "pki") }

// ---------- mail ----------

// Mail is the mail actor: the lane's SMTP server.
type Mail struct {
	e    *Env
	Sink *mailsink.Sink
}

// MailDir is where accepted mails are kept.
func MailDir(e *Env) string { return filepath.Join(e.Plan.Results, "mail") }

// NewMail starts the SMTP server on 127.0.0.1:<MailPort> with a certificate from the lab CA.
func NewMail(e *Env, ca *labca.CA) (*Mail, error) {
	cert, err := ca.Leaf("aamsim mail "+e.Plan.Short, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	other, err := labca.NewCA("not the lab CA")
	if err != nil {
		return nil, err
	}
	bad, err := other.Leaf("aamsim mail (untrusted)", time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	s, err := mailsink.Start(mailsink.Options{
		Addr: fmt.Sprintf("127.0.0.1:%d", e.Plan.MailPort), User: e.Secrets.MailUser, Pass: e.Secrets.MailPassword,
		Cert: cert, BadCert: bad, Dir: MailDir(e), LabNow: e.Now,
		OnEvent: func(ev mailsink.Event) { e.Out("mail", ev.Text) },
	})
	if err != nil {
		return nil, err
	}
	return &Mail{e: e, Sink: s}, nil
}

// Apply carries out a mail event.
func (m *Mail) Apply(ev scenario.Event, begin bool) error {
	mode := ev.Event
	if !begin || mode == "up" {
		mode = mailsink.Up
	}
	if mode == mailsink.Slow {
		m.Sink.SetSlowWait(time.Duration(ev.ParamFloat("seconds", 20) * float64(time.Second)))
	}
	if err := m.Sink.SetMode(mode, ev.ParamString("rcpt", "")); err != nil {
		return err
	}
	m.e.Note("mail", "mail server "+mode)
	return nil
}

// Close stops the server.
func (m *Mail) Close() { m.Sink.Close() }

// ---------- internet time ----------

// Nettime modes.
const (
	NetOK      = "ok"
	NetDown    = "down"
	NetWrong   = "wrong"
	NetSlow    = "slow"
	NetNoDate  = "no_date"
	NetBadCert = "bad_cert"
)

// Nettime is the local internet-time server: HTTPS on 127.0.0.1:<NettimePort>, answering HEAD and GET
// with a Date header equal to the true lab date (HARNESS.md section 4).
type Nettime struct {
	e       *Env
	good    tls.Certificate
	expired tls.Certificate

	mu    sync.Mutex
	mode  string
	wrong time.Duration
	slow  time.Duration
	srv   *http.Server
	ln    net.Listener
	Hits  int
}

// NewNettime starts the server in mode ok.
func NewNettime(e *Env, ca *labca.CA) (*Nettime, error) {
	good, err := ca.Leaf("aamsim nettime "+e.Plan.Short, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	// "Not valid for the lab date": a certificate from the same CA that expired long before any lab date.
	exp, err := ca.Leaf("aamsim nettime (expired)", time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, err
	}
	n := &Nettime{e: e, good: good, expired: exp, mode: NetOK}
	return n, n.listen()
}

func (n *Nettime) listen() error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", n.e.Plan.NettimePort))
	if err != nil {
		return err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.mode == NetBadCert {
			return &n.expired, nil
		}
		return &n.good, nil
	}}
	srv := &http.Server{Handler: http.HandlerFunc(n.serve), ReadHeaderTimeout: 30 * time.Second}
	n.mu.Lock()
	n.srv, n.ln = srv, ln
	n.mu.Unlock()
	go func() { _ = srv.Serve(tls.NewListener(ln, cfg)) }()
	return nil
}

func (n *Nettime) serve(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	mode, wrong, slow := n.mode, n.wrong, n.slow
	n.Hits++
	n.mu.Unlock()
	if mode == NetSlow {
		time.Sleep(slow)
	}
	at := n.e.Now()
	if mode == NetWrong {
		at = at.Add(wrong)
	}
	if mode == NetNoDate {
		w.Header()["Date"] = nil
	} else {
		w.Header().Set("Date", at.UTC().Format(http.TimeFormat))
	}
	w.WriteHeader(http.StatusOK)
	n.e.Out("nettime", fmt.Sprintf("%s %s answered (%s)", r.Method, r.URL.Path, mode))
}

func (n *Nettime) down() {
	n.mu.Lock()
	srv := n.srv
	n.srv, n.ln = nil, nil
	n.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

// SetMode changes what the server answers.
func (n *Nettime) SetMode(mode string, wrong, slow time.Duration) error {
	n.mu.Lock()
	up := n.srv != nil
	n.mode, n.wrong, n.slow = mode, wrong, slow
	n.mu.Unlock()
	switch {
	case mode == NetDown && up:
		n.down()
	case mode != NetDown && !up:
		return n.listen()
	}
	return nil
}

// Mode returns the mode.
func (n *Nettime) Mode() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.mode
}

// Apply carries out a nettime event.
func (n *Nettime) Apply(ev scenario.Event, begin bool) error {
	mode := ev.Event
	if !begin {
		mode = NetOK
	}
	var wrong, slow time.Duration
	if mode == NetWrong {
		d, err := scenario.ParseSpan(ev.ParamString("by", "+1d"))
		if err != nil {
			return err
		}
		wrong = d
	}
	if mode == NetSlow {
		slow = time.Duration(ev.ParamFloat("seconds", 40) * float64(time.Second))
	}
	if err := n.SetMode(mode, wrong, slow); err != nil {
		return err
	}
	desc := "internet time " + mode
	if wrong != 0 {
		desc += " by " + wrong.String()
	}
	if slow != 0 {
		desc += " (" + slow.String() + " late)"
	}
	n.e.Note("nettime", desc)
	return nil
}

// Close stops the server.
func (n *Nettime) Close() { n.down() }
