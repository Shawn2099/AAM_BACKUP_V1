// Package clockcheck tells whether the wall clock can be trusted (27 s3).
// It compares the local clock with the Date header of a Google HTTPS endpoint and falls
// back to the run history when no Google Date can be obtained.
package clockcheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"aam/internal/core/fy"
)

// Purpose says which fallback rules apply to a check (27 s3).
type Purpose int

const (
	ForBackup Purpose = iota // runner prepare: backward fallback only
	ForFY                    // FY actions: backward and forward fallback
)

// Kind is "OK" | "SKEWED" | "UNVERIFIED".
type Kind string

const (
	KindOK         Kind = "OK"
	KindSkewed     Kind = "SKEWED"
	KindUnverified Kind = "UNVERIFIED"
)

const (
	sourceGoogle  = "google"
	sourceOffline = "offline"

	// s8 constants (not config keys).
	defaultClockURL          = "https://storage.googleapis.com"
	clockCheckURLFallback    = "https://www.googleapis.com"
	clockCheckTimeout        = 10 * time.Second
	clockSkewLimit           = 10 * time.Minute
	clockBehindSlack         = 5 * time.Minute
	clockForwardOfflineLimit = 8 * 24 * time.Hour
)

type Result struct {
	Kind           Kind
	SkewS          int64  // local - reference, seconds (positive = server clock ahead)
	Source         string // "google" | "offline"
	Plausible      bool   // UNVERIFIED only
	ForwardSuspect bool   // offline only, ForFY only
	Reason         string
}

// AllowsFYActions is true unless the clock is SKEWED or the offline clock looks jumped forward.
func (r Result) AllowsFYActions() bool {
	return r.Kind != KindSkewed && !r.ForwardSuspect
}

// AllowsDeadlineAction is true when the clock is OK, or UNVERIFIED but plausible and not forward suspect.
func (r Result) AllowsDeadlineAction() bool {
	if r.Kind == KindOK {
		return true
	}
	return r.Kind == KindUnverified && r.Plausible && !r.ForwardSuspect
}

type Checker struct {
	Client      *http.Client
	URL         string
	URLFallback string
}

// New returns a Checker with the Google URLs and a default client (timeout ClockCheckTimeout).
func New() *Checker {
	return &Checker{
		Client:      defaultClient(),
		URL:         defaultClockURL,
		URLFallback: clockCheckURLFallback,
	}
}

// NewWithServer returns a Checker for one internet time server url, with no fallback, whose certificate is
// checked against roots at the time now gives (nil now = the real clock). The lab build uses it for its local
// time server (nettime_url, nettime_ca); the production checker is New.
func NewWithServer(url string, roots *x509.CertPool, now func() time.Time) *Checker {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12, Time: now}
	return &Checker{
		Client:      &http.Client{Timeout: clockCheckTimeout, CheckRedirect: noRedirect, Transport: tr},
		URL:         url,
		URLFallback: "",
	}
}

func defaultClient() *http.Client {
	return &http.Client{
		Timeout:       clockCheckTimeout,
		CheckRedirect: noRedirect,
	}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Check runs s6.1. now is the caller's wall clock; lastStarted is the newest run start (zero = no history).
func (c *Checker) Check(ctx context.Context, now time.Time, lastStarted time.Time, p Purpose) Result {
	t0 := time.Now()

	base := c.Client
	if base == nil {
		base = defaultClient()
	}
	// Shallow copy: the caller's client is never mutated.
	client := *base
	client.CheckRedirect = noRedirect

	serverDate, ok := fetchDate(ctx, &client, c.URL)
	if !ok {
		serverDate, ok = fetchDate(ctx, &client, c.URLFallback)
	}
	if ok {
		local := now.Add(time.Since(t0))
		skewS := int64(math.Round(local.Sub(serverDate).Seconds()))
		if skewS > int64(clockSkewLimit/time.Second) || skewS < -int64(clockSkewLimit/time.Second) {
			return Result{Kind: KindSkewed, SkewS: skewS, Source: sourceGoogle, Reason: "server clock differs from Google by more than the limit"}
		}
		return Result{Kind: KindOK, SkewS: skewS, Source: sourceGoogle, Reason: "server clock agrees with Google"}
	}
	return offline(now, lastStarted, p)
}

// fetchDate sends HEAD to url and returns its Date header. Any HTTP status counts; redirects are not followed.
func fetchDate(ctx context.Context, client *http.Client, url string) (time.Time, bool) {
	if url == "" {
		return time.Time{}, false
	}
	reqCtx, cancel := context.WithTimeout(ctx, clockCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, url, nil)
	if err != nil {
		return time.Time{}, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return time.Time{}, false
	}
	resp.Body.Close()
	d, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return time.Time{}, false
	}
	return d, true
}

// offline is the s6.1 step 6 fallback based on run history.
func offline(now, lastStarted time.Time, p Purpose) Result {
	if lastStarted.IsZero() {
		return Result{Kind: KindUnverified, Source: sourceOffline, Reason: "no internet time and no run history"}
	}
	if now.Before(lastStarted.Add(-clockBehindSlack)) {
		return Result{
			Kind:   KindSkewed,
			SkewS:  int64(math.Round(now.Sub(lastStarted).Seconds())),
			Source: sourceOffline,
			Reason: "clock is behind the newest run start",
		}
	}
	if p == ForFY && now.After(lastStarted.Add(clockForwardOfflineLimit)) {
		return Result{
			Kind:           KindUnverified,
			Source:         sourceOffline,
			ForwardSuspect: true,
			Reason:         "clock is far ahead of the newest run start",
		}
	}
	plausible := !now.After(lastStarted.Add(clockForwardOfflineLimit)) && sameOrNextFY(now, lastStarted)
	reason := "no internet time; clock consistent with run history"
	if !plausible {
		reason = "no internet time; clock not consistent with run history"
	}
	return Result{Kind: KindUnverified, Source: sourceOffline, Plausible: plausible, Reason: reason}
}

func sameOrNextFY(now, lastStarted time.Time) bool {
	f := fy.Of(lastStarted)
	nowFY := fy.Of(now)
	return nowFY == f || nowFY == f.Next()
}

// DetailJSON returns the runs.detail_json.clock shape (03 s3.6).
func (r Result) DetailJSON() map[string]any {
	m := map[string]any{
		"result": string(r.Kind),
		"skew_s": r.SkewS,
		"source": r.Source,
	}
	if r.Kind == KindUnverified {
		m["plausible"] = r.Plausible
	}
	if r.ForwardSuspect {
		m["forward_suspect"] = true
	}
	return m
}

// SettingJSON returns the settings.clock_last value (03 s3.7).
func (r Result) SettingJSON(at time.Time) string {
	b, err := json.Marshal(map[string]any{
		"result": string(r.Kind),
		"at":     at.Format(time.RFC3339),
		"skew_s": r.SkewS,
	})
	if err != nil {
		return "{}"
	}
	return string(b)
}
