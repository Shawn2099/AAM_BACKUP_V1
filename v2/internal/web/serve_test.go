package web

// ---------------------------------------------------------------------------
// M5-C15 tests: Server.Serve (17 s3.2 Serve, s5.3, s6.3 server settings, s10 "Listen fails";
// 26 s6.2 step 8 and s6.7 step 4 are the app side, see app/web_wiring_test.go).
//
// No s13 row lists Serve. WEB-230 (plain HTTP to the TLS port, httpServer settings) and the
// WEB-301..313 certificate rows are already covered and green; they are not repeated here. The
// tests below are named by the spec sentence they check and carry no row ID.
//
// Listeners are real loopback sockets on 127.0.0.1 with a free port. The certificate is made with
// ensureCertWith (the real generator, the ACL seam is a no-op) and the client trusts that exact
// certificate, so the TLS checks are real. The certificate is built from the wall clock, not
// srvNow, because srvNow (2027) is in the future for a real TLS client.
//
// ---------------------------------------------------------------------------

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/testsupport/tempenv"
)

// ---- helpers ----------------------------------------------------------------

// serveFreeAddr returns a loopback address whose port was free a moment ago.
func serveFreeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// serveServer builds a server whose dashboard.listen is listen, over the given route table.
func serveServer(t *testing.T, listen string, routes []route) *Server {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: srvNow})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	cfg := config.Default()
	cfg.Dashboard.Listen = listen
	logger, _ := tlsLogger()
	d := ServerDeps{
		Paths:   env.Paths,
		Store:   env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: env.Secrets,
		Runner:  &srvRunner{},
		Restart: func() error { return nil },
		Now:     func() time.Time { return srvNow },
		Log:     logger,
		Rand:    rand.Reader,
	}
	srv, err := newServer(d, routes)
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	return srv
}

// serveCert returns a freshly generated certificate for 127.0.0.1 through the real generator.
func serveCert(t *testing.T) tls.Certificate {
	t.Helper()
	names := CertNames{Computer: "SRV01", IPv4: tlsIPs("127.0.0.1")}
	logger, _ := tlsLogger()
	cert, err := ensureCertWith(tlsOKSeams(), tlsPaths(t), time.Now(), names, logger)
	if err != nil {
		t.Fatalf("ensureCertWith: %v", err)
	}
	return cert
}

// serveClient trusts exactly the certificate given. Its only name is the DNS name of that
// certificate, so verification runs for real and is not skipped.
func serveClient(t *testing.T, cert tls.Certificate) *http.Client {
	t.Helper()
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}
	if len(leaf.DNSNames) == 0 {
		t.Fatalf("leaf has no DNS name to verify against")
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs:    pool,
			ServerName: leaf.DNSNames[0],
			MinVersion: tls.VersionTLS12,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// serveStart runs Serve in a goroutine. The returned channel gets its result once.
func serveStart(srv *Server, ctx context.Context, cert tls.Certificate) <-chan error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ctx, cert) }()
	return errCh
}

// serveWaitListening waits until addr accepts a TCP connection. It fails at once if Serve has
// already returned, and after 5 s otherwise.
func serveWaitListening(t *testing.T, addr string, errCh <-chan error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("Serve returned before listening on %s: %v", addr, err)
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Serve did not listen on %s within 5 s", addr)
}

// serveWaitReturn waits for Serve to return within d and returns its error.
func serveWaitReturn(t *testing.T, errCh <-chan error, d time.Duration) error {
	t.Helper()
	select {
	case err := <-errCh:
		return err
	case <-time.After(d):
		t.Fatalf("Serve did not return within %v", d)
		return nil
	}
}

// ---- Serve tests -----------------------------------------------------------

// Serve binds dashboard.listen and serves the chain over TLS with the certificate it was given
// (17 s3.2, s6.3). The client sees the same certificate bytes.
func TestServe_ListensOnDashboardListenAndServesGivenCertificate(t *testing.T) {
	addr := serveFreeAddr(t)
	srv := serveServer(t, addr, srvProbeRoutes())
	cert := serveCert(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	errCh := serveStart(srv, ctx, cert)
	serveWaitListening(t, addr, errCh)

	resp, err := serveClient(t, cert).Get("https://" + addr + "/health")
	if err != nil {
		t.Fatalf("HTTPS GET /health: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), probeMarker) {
		t.Errorf("GET /health: status %d body %q, want 200 with the probe marker", resp.StatusCode, body)
	}
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		t.Fatalf("response carried no TLS state")
	}
	if got := resp.TLS.PeerCertificates[0].Raw; string(got) != string(cert.Certificate[0]) {
		t.Errorf("server presented a different certificate than the one given to Serve")
	}

	cancel()
	if err := serveWaitReturn(t, errCh, 10*time.Second); err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Serve after cancel returned %v, want nil or http.ErrServerClosed", err)
	}
}

// Serve returns when its context is done and gives the port back: a new listener on the same
// address must succeed afterwards (17 s3.2 "returns on ctx done").
func TestServe_ReturnsOnContextDoneAndReleasesPort(t *testing.T) {
	addr := serveFreeAddr(t)
	srv := serveServer(t, addr, srvProbeRoutes())
	cert := serveCert(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	errCh := serveStart(srv, ctx, cert)
	serveWaitListening(t, addr, errCh)

	cancel()
	err := serveWaitReturn(t, errCh, 10*time.Second)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("Serve after cancel returned %v, want nil or http.ErrServerClosed", err)
	}
	ln, lerr := net.Listen("tcp", addr)
	if lerr != nil {
		t.Fatalf("port %s still held after Serve returned: %v", addr, lerr)
	}
	_ = ln.Close()
}

// Graceful shutdown: a request that is already running when the context is done is answered in
// full, and Serve returns only after that answer (the app's stop sequence, 26 s6.7 step 4, relies
// on this).
func TestServe_InFlightRequestFinishesBeforeReturn(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	routes := srvProbeRoutes()
	srvSetHandler(routes, "GET /health", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "DONE")
	}))

	addr := serveFreeAddr(t)
	srv := serveServer(t, addr, routes)
	cert := serveCert(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	errCh := serveStart(srv, ctx, cert)
	serveWaitListening(t, addr, errCh)

	type answer struct {
		code int
		body string
		err  error
	}
	ans := make(chan answer, 1)
	client := serveClient(t, cert)
	go func() {
		resp, err := client.Get("https://" + addr + "/health")
		if err != nil {
			ans <- answer{err: err}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		ans <- answer{code: resp.StatusCode, body: string(b)}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatalf("the in-flight request never reached the handler")
	}

	cancel()
	select {
	case err := <-errCh:
		t.Fatalf("Serve returned while a request was in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)

	select {
	case a := <-ans:
		if a.err != nil {
			t.Fatalf("in-flight request failed: %v", a.err)
		}
		if a.code != http.StatusOK || a.body != "DONE" {
			t.Errorf("in-flight request: status %d body %q, want 200 DONE", a.code, a.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("in-flight request did not finish")
	}
	err := serveWaitReturn(t, errCh, 10*time.Second)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Serve after the in-flight request returned %v, want nil or http.ErrServerClosed", err)
	}
}

// Listen fails (17 s10): dashboard.listen is held by another socket. Serve returns the listen
// error at once instead of hanging or serving on another port. The caller (app) logs it and
// retries.
func TestServe_BusyPortReturnsListenError(t *testing.T) {
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold port: %v", err)
	}
	t.Cleanup(func() { _ = hold.Close() })
	addr := hold.Addr().String()

	srv := serveServer(t, addr, srvProbeRoutes())
	cert := serveCert(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	errCh := serveStart(srv, ctx, cert)

	got := serveWaitReturn(t, errCh, 5*time.Second)
	if got == nil {
		t.Fatalf("Serve on busy %s returned nil, want the listen error", addr)
	}
	var op *net.OpError
	if !errors.As(got, &op) || op.Op != "listen" {
		t.Errorf("Serve error = %v, want a *net.OpError from listen", got)
	}
}
