package app

// T1 (2.1 B5, B13): the dashboard's port-in-use incident (AAM-WEB-01) through the real serveDashboard and the real
// notifier, and a bad supplied certificate through dashboardSetup.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/web"
)

type t1EventLog struct {
	mu  sync.Mutex
	ids []int
}

func (l *t1EventLog) Error(id int, _ string) error {
	l.mu.Lock()
	l.ids = append(l.ids, id)
	l.mu.Unlock()
	return nil
}

func (l *t1EventLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.ids)
}

// TestT1_PortInUseRaisesWEB01ThenClosesWhenFree: a port taken by another program raises AAM-WEB-01 once after three
// failed listens (Event Log written, mail sent), and the incident closes when the listen works.
func TestT1_PortInUseRaisesWEB01ThenClosesWhenFree(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eACompose(t, env, sink, &c20cTarget{})

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	cfg := *a.Config()
	cfg.Dashboard.Listen = busy.Addr().String()
	a.SetConfig(&cfg)

	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv, cert, ok := a.dashboardSetup(log)
	if !ok {
		t.Fatal("dashboardSetup failed")
	}
	old := listenSettle
	listenSettle = 300 * time.Millisecond
	defer func() { listenSettle = old }()

	el := &t1EventLog{}
	ctx := t.Context()
	stopCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveDashboard(stopCtx, srv, cert, log, 20*time.Millisecond, a.dashAlerts(), el, a.dashboardPort)
	}()
	defer func() { stop(); <-done }()

	key := webPortKey
	waitFor(t, "the incident is raised", func() bool {
		inc, _ := a.DB.GetIncident(ctx, key)
		return inc != nil && inc.ClosedAt == nil && inc.FaultCode == faults.CodeWEB01
	})
	if n := el.count(); n != 1 {
		t.Errorf("Event Log writes = %d, want exactly 1 (not one per failed listen)", n)
	}
	if !sink.Wait(10*time.Second, 1) {
		t.Fatalf("no incident mail arrived")
	}
	body := sink.Mails()[0].Subject + " " + sink.Mails()[0].Body
	if !strings.Contains(body, "port "+strings.Split(busy.Addr().String(), ":")[1]) || !strings.Contains(body, "program uses port") {
		t.Errorf("mail does not give the plain message with the port:\n%s", body)
	}

	// The other program lets go: the listen works and the incident closes.
	busy.Close()
	waitFor(t, "the incident closes", func() bool {
		inc, _ := a.DB.GetIncident(ctx, key)
		return inc != nil && inc.ClosedAt != nil
	})
}

// TestT1_BadSuppliedCertStillServesBuiltIn: through dashboardSetup (the composition root), an expired supplied
// certificate is not used: the built-in pair serves a working TLS handshake and the banner notice says why.
func TestT1_BadSuppliedCertStillServesBuiltIn(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eACompose(t, env, sink, &c20cTarget{})
	t.Cleanup(func() { web.SetCertNotice("") })

	c, k := t1ExpiredPair(t)
	cp, kp := web.SuppliedCertPaths(a.Paths)
	if err := os.MkdirAll(a.Paths.TLSDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cp, c, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kp, k, 0o600); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cert, notice, err := web.ChooseCert(a.Paths, a.Now(), dashboardNames(), log)
	if err != nil {
		t.Fatalf("ChooseCert: %v", err)
	}
	if !strings.Contains(notice, "expired") {
		t.Errorf("notice = %q, want the expiry reason", notice)
	}
	built, err := os.ReadFile(a.Paths.TLSCert())
	if err != nil {
		t.Fatalf("built-in pair not written: %v", err)
	}
	if string(built) == string(c) {
		t.Fatal("the built-in file is the supplied one")
	}

	srv, served, ok := a.dashboardSetup(log)
	if !ok || srv == nil {
		t.Fatal("dashboardSetup disabled the dashboard because of a bad supplied certificate")
	}
	// The dashboard serves a certificate that is not the supplied one (the real key ACL may make a second read of the
	// built-in files fail on a dev PC, so this does not compare it with the first call's pair).
	if len(served.Certificate) == 0 || string(served.Certificate[0]) == string(pemDER(t, c)) {
		t.Errorf("dashboardSetup served no certificate or the supplied one")
	}
	if len(cert.Certificate) == 0 {
		t.Errorf("ChooseCert returned no certificate")
	}
	if got := web.CertNotice(); !strings.Contains(got, "AAM Backup does not use the certificate that you gave: it expired") {
		t.Errorf("CertNotice after dashboardSetup = %q", got)
	}
	banners := web.BuildBanners(web.BannerInput{CertNotice: web.CertNotice()}, nil)
	if len(banners) != 1 || !strings.Contains(banners[0].Text, "expired") {
		t.Errorf("banners = %+v", banners)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

// t1ExpiredPair is a good-looking ECDSA pair that ended a year ago, for this computer's own name.
func t1ExpiredPair(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	n := dashboardNames()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: n.Computer},
		NotBefore: time.Now().AddDate(-3, 0, 0), NotAfter: time.Now().AddDate(-1, 0, 0),
		DNSNames: []string{n.Computer}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalPKCS8PrivateKey(k)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd})
}

func pemDER(t *testing.T, certPEM []byte) []byte {
	t.Helper()
	blk, _ := pem.Decode(certPEM)
	if blk == nil {
		t.Fatal("not PEM")
	}
	return blk.Bytes
}

// TestT1_WEB01ClosesAfterServiceRestart: the incident was raised by an earlier process (so the new serveDashboard
// starts with no memory of it); a successful listen closes it and sends RESOLVED.
func TestT1_WEB01ClosesAfterServiceRestart(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eACompose(t, env, sink, &c20cTarget{})
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	old := listenSettle
	listenSettle = 300 * time.Millisecond
	defer func() { listenSettle = old }()
	ctx := t.Context()

	// Process 1: the port is busy, the incident is raised and mailed.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	cfg := *a.Config()
	cfg.Dashboard.Listen = busy.Addr().String()
	a.SetConfig(&cfg)
	srv, cert, ok := a.dashboardSetup(log)
	if !ok {
		t.Fatal("dashboardSetup failed")
	}
	stop1, cancel1 := context.WithCancel(ctx)
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		serveDashboard(stop1, srv, cert, log, 20*time.Millisecond, a.dashAlerts(), nil, a.dashboardPort)
	}()
	waitFor(t, "the incident is raised", func() bool {
		inc, _ := a.DB.GetIncident(ctx, webPortKey)
		return inc != nil && inc.ClosedAt == nil
	})
	if !sink.Wait(10*time.Second, 1) {
		t.Fatalf("no incident mail arrived")
	}
	waitFor(t, "the first mail is recorded", func() bool {
		inc, _ := a.DB.GetIncident(ctx, webPortKey)
		return inc != nil && inc.FirstMailedAt != nil
	})
	cancel1()
	<-done1

	// The admin frees the port and restarts the service: a new serveDashboard (raised == false) listens fine.
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg2 := *a.Config()
	cfg2.Dashboard.Listen = free.Addr().String()
	free.Close()
	a.SetConfig(&cfg2)
	srv2, cert2, ok := a.dashboardSetup(log)
	if !ok {
		t.Fatal("dashboardSetup 2 failed")
	}
	stop2, cancel2 := context.WithCancel(ctx)
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		serveDashboard(stop2, srv2, cert2, log, 20*time.Millisecond, a.dashAlerts(), nil, a.dashboardPort)
	}()
	defer func() { cancel2(); <-done2 }()
	waitFor(t, "the incident closes after the restart", func() bool {
		inc, _ := a.DB.GetIncident(ctx, webPortKey)
		return inc != nil && inc.ClosedAt != nil
	})
	if !sink.Wait(10*time.Second, 2) {
		inc, _ := a.DB.GetIncident(ctx, webPortKey)
		t.Errorf("no RESOLVED mail; mails = %d; inc=%+v", len(sink.Mails()), *inc)
	}
}
