package notify

import (
	"context"
	"errors"
	"io"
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

// ProbeHealthcheck sends one HEAD to a healthcheck URL and returns the HTTP status (doctor row 35). The caller passes
// the base URL without a /start or /fail suffix. It does not log. Errors carry no URL, since the URL is a token.
func ProbeHealthcheck(ctx context.Context, base string) (int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, HealthcheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, base, nil)
	if err != nil {
		return 0, errors.New(pingErrText(err))
	}
	resp, err := (&http.Client{Timeout: HealthcheckTimeout}).Do(req)
	if err != nil {
		return 0, errors.New(pingErrText(err))
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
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
