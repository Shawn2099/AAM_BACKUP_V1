package notify

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"aam/internal/applog"
)

// HealthcheckTimeout is the HTTP GET timeout for healthcheck pings (03 s9).
const HealthcheckTimeout = 10 * time.Second

// PingKind selects the healthcheck endpoint suffix.
type PingKind int

const (
	PingStart PingKind = iota
	PingSuccess
	PingFail
)

// Ping sends a best-effort healthcheck GET if notifications.healthcheck_url is configured.
// Failures are logged with host only (never the path) and never returned.
func (n *Notifier) Ping(ctx context.Context, kind PingKind) {
	cfg := n.cfg()
	if cfg == nil {
		return
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.Notifications.HealthcheckURL), "/")
	if base == "" {
		return
	}
	targetURL := base
	switch kind {
	case PingStart:
		targetURL = base + "/start"
	case PingFail:
		targetURL = base + "/fail"
	case PingSuccess:
		targetURL = base
	}

	host := ""
	if u, err := url.Parse(base); err == nil {
		host = u.Host
	}

	client := n.d.HTTP
	if client == nil {
		client = &http.Client{Timeout: HealthcheckTimeout}
	}
	reqCtx, cancel := context.WithTimeout(ctx, HealthcheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		if n.d.Log != nil {
			n.d.Log.Warn("healthcheck request build failed", applog.KeyEvent, applog.EvHealthcheck, "host", host, "err", pingErrText(err))
		}
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		if n.d.Log != nil {
			n.d.Log.Warn("healthcheck failed", applog.KeyEvent, applog.EvHealthcheck, "host", host, "err", pingErrText(err))
		}
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if n.d.Log != nil {
			n.d.Log.Warn("healthcheck non-2xx", applog.KeyEvent, applog.EvHealthcheck, "host", host, "status", resp.StatusCode)
		}
	}
}

// NewHealthcheckClient is the HTTP client of the healthcheck pings: through the proxy of config network.proxy
// (an http://host:port URL, already validated), or direct when it is empty, whatever the machine's proxy variables
// say (2.1 B12).
func NewHealthcheckClient(proxy string) *http.Client {
	return &http.Client{Timeout: HealthcheckTimeout, Transport: proxyTransport(proxy)}
}

func proxyTransport(proxy string) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	if u, err := url.Parse(proxy); err == nil && proxy != "" {
		tr.Proxy = http.ProxyURL(u)
	}
	return tr
}

// ProbeHealthcheck is HealthcheckProbe with no proxy.
func ProbeHealthcheck(ctx context.Context, base string) (int, error) { return HealthcheckProbe("")(ctx, base) }

// HealthcheckProbe returns the doctor's healthcheck probe (row 35), through proxy when it is not empty. It resolves
// the host and completes a TLS handshake to its port and sends no HTTP request: a request to the ping URL, even a
// HEAD, counts as a success ping on healthchecks-style services and resets the outside monitor (#49). It returns
// (0, nil) when the handshake worked, since no HTTP status is read. Errors carry no URL, which is a token.
func HealthcheckProbe(proxy string) func(ctx context.Context, base string) (int, error) {
	return HealthcheckProbeTrusting(proxy, nil)
}

// HealthcheckProbeTrusting is HealthcheckProbe checking the host's certificate against roots (nil = the system's).
// Tests use it with the certificate of their own TLS server.
func HealthcheckProbeTrusting(proxy string, roots *x509.CertPool) func(ctx context.Context, base string) (int, error) {
	return func(ctx context.Context, base string) (int, error) {
		u, err := url.Parse(base)
		if err != nil || u.Hostname() == "" {
			return 0, errors.New("healthcheck URL is not valid")
		}
		port := u.Port()
		if port == "" {
			port = "443"
			if u.Scheme == "http" {
				port = "80"
			}
		}
		addr := net.JoinHostPort(u.Hostname(), port)
		ctx, cancel := context.WithTimeout(ctx, HealthcheckTimeout)
		defer cancel()
		conn, err := dialVia(ctx, proxy, addr)
		if err != nil {
			return 0, err
		}
		defer conn.Close()
		if u.Scheme == "http" {
			return 0, nil // plain HTTP URL: reaching the port is all there is to check
		}
		tc := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12, RootCAs: roots})
		if err := tc.HandshakeContext(ctx); err != nil {
			return 0, errors.New("tls: " + err.Error())
		}
		return 0, nil
	}
}

// dialVia connects to addr directly, or through the HTTP proxy with CONNECT.
func dialVia(ctx context.Context, proxy, addr string) (net.Conn, error) {
	var d net.Dialer
	if proxy == "" {
		return d.DialContext(ctx, "tcp", addr)
	}
	pu, err := url.Parse(proxy)
	if err != nil {
		return nil, errors.New("proxy is not valid")
	}
	conn, err := d.DialContext(ctx, "tcp", pu.Host)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", addr, addr); err != nil {
		conn.Close()
		return nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("proxy answered HTTP %d", resp.StatusCode)
	}
	return conn, nil
}

// pingErrText returns the error text without the request URL. *url.Error embeds the full URL,
// and the healthcheck URL is a secret capability token (review N1).
func pingErrText(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Op + ": " + ue.Err.Error()
	}
	return err.Error()
}
