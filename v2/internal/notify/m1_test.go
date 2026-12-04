package notify_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/notify"
	"aam/internal/testsupport/tempenv"
)

// connectProxy is a test HTTP proxy: it counts CONNECTs and plain proxied requests, and tunnels CONNECT.
func connectProxy(t *testing.T, connects, plain *atomic.Int64) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			plain.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		connects.Add(1)
		up, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		cc, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			up.Close()
			return
		}
		_, _ = cc.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
		go func() { _, _ = io.Copy(up, cc); up.Close() }()
		go func() { _, _ = io.Copy(cc, up); cc.Close() }()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// B12: the ping goes through the configured proxy, and direct when none is set, whatever the machine variables say.
func TestM1_HealthcheckPingProxy(t *testing.T) {
	var direct atomic.Int64
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1) }))
	defer origin.Close()
	var connects, plain atomic.Int64
	proxy := connectProxy(t, &connects, &plain)
	env := tempenv.New(t, tempenv.Options{})

	ping := func(proxyURL string) {
		cfg := config.Default()
		cfg.Notifications.HealthcheckURL = origin.URL + "/hc"
		n := notify.New(notify.Deps{DB: env.DB, Config: func() *config.Config { return &cfg }, HTTP: notify.NewHealthcheckClient(proxyURL), Now: env.Clock.Now, Log: applog.Discard()})
		n.Ping(context.Background(), notify.PingSuccess)
	}
	t.Setenv("HTTP_PROXY", proxy.URL) // a machine proxy variable must not matter
	ping("")
	if direct.Load() != 1 || plain.Load() != 0 {
		t.Fatalf("no proxy configured: direct=%d via proxy=%d, want 1 and 0", direct.Load(), plain.Load())
	}
	ping(proxy.URL)
	if plain.Load() != 1 || direct.Load() != 1 {
		t.Fatalf("proxy configured: direct=%d via proxy=%d, want 1 and 1", direct.Load(), plain.Load())
	}
}

// #49: the doctor's probe completes a TLS handshake and sends no HTTP request, direct or through a proxy.
func TestM1_HealthcheckProbeSendsNoRequest(t *testing.T) {
	var requests atomic.Int64
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer origin.Close()
	roots := origin.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	var connects, plain atomic.Int64
	proxy := connectProxy(t, &connects, &plain)

	// the test certificate is for 127.0.0.1 and example.com, so address the server by IP
	if code, err := notify.HealthcheckProbeTrusting("", roots)(context.Background(), origin.URL+"/token"); err != nil || code != 0 {
		t.Fatalf("direct probe = %d, %v", code, err)
	}
	if code, err := notify.HealthcheckProbeTrusting(proxy.URL, roots)(context.Background(), origin.URL+"/token"); err != nil || code != 0 {
		t.Fatalf("proxied probe = %d, %v", code, err)
	}
	if requests.Load() != 0 {
		t.Fatalf("the probe sent %d HTTP requests to the ping URL, want 0", requests.Load())
	}
	if connects.Load() != 1 || plain.Load() != 0 {
		t.Fatalf("proxy saw %d CONNECT and %d plain requests, want 1 and 0", connects.Load(), plain.Load())
	}
	// a host that does not speak TLS fails the probe
	plainSrv := httptest.NewServer(http.NotFoundHandler())
	defer plainSrv.Close()
	if _, err := notify.HealthcheckProbe("")(context.Background(), "https://"+strings.TrimPrefix(plainSrv.URL, "http://")+"/t"); err == nil {
		t.Fatal("a non-TLS host passed the probe")
	}
}
