// Package clockcheck measures the wall clock against internet time (27 s3, P166 (4)).
// It compares the local clock with the Date header of a Google HTTPS endpoint (Measure) and falls
// back to the run history when no Google Date can be obtained (Check, used by the doctor). The
// clock verdict itself (pause, mail, resync) is schedule.DecideClock, applied by core/clockwatch.
package clockcheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"time"

	"aam/internal/core/fy"
	"aam/internal/core/schedule"
)

// Purpose says which fallback rules apply to a check (27 s3).
type Purpose int

const (
	ForBackup Purpose = iota // runner prepare: backward fallback only
	ForFY                    // FY actions: backward and forward fallback
)

// Kind is "OK" | "SKEWED" | "UNVERIFIED" | "OFF".
type Kind string

const (
	KindOK         Kind = "OK"         // internet time confirms the clock
	KindSkewed     Kind = "SKEWED"     // the clock is judged wrong and backups are paused
	KindUnverified Kind = "UNVERIFIED" // no internet time; the clock is trusted (P166 (1), (7))
	// KindOff: the clock is more than ClockTolerance but at most PauseOffset off internet time (P188). Backups
	// run with no mail; it is not a confirmed clock (no purge). Year steps run when the offset cannot change
	// the IST date (Result.DateSafe, #39).
	KindOff Kind = "OFF"
)

// SkewLimit is the agreement allowed between the clock and internet time (P166 (4): 5 minutes). It replaces
// the earlier 10-minute limit.
const SkewLimit = schedule.ClockTolerance

const (
	sourceGoogle  = "google"
	sourceOffline = "offline"

	// s8 constants (not config keys).
	defaultClockURL          = "https://storage.googleapis.com"
	clockCheckURLFallback    = "https://www.googleapis.com"
	clockCheckTimeout        = 10 * time.Second
	clockBehindSlack         = 5 * time.Minute
	clockForwardOfflineLimit = 8 * 24 * time.Hour
)

type Result struct {
	Kind           Kind
	SkewS          int64  // local - reference, seconds (positive = server clock ahead)
	Source         string // "google" | "offline"
	Plausible      bool   // UNVERIFIED only
	ForwardSuspect bool   // offline only, ForFY only
	// HistoryBehind: offline, the clock is behind the newest run start (the older rule that made the clock
	// SKEWED). The pause now follows the clock verdict (P166); year steps stay refused (P68).
	HistoryBehind bool
	Reason        string
	// Verdict is the clock verdict reason (schedule.ClockReason) when the result comes from core/clockwatch.
	Verdict string
	// DateSafe (OFF only): the measured offset cannot put now on the wrong IST calendar day, that is the IST
	// date of the clock equals the IST date of internet time (OffsetKeepsDate). Year steps depend only on the
	// date, so an OFF clock that is DateSafe may take them (#39).
	DateSafe bool
}

// AllowsFYActions is true unless the clock is SKEWED, OFF on a different IST date than internet time, or the
// offline clock looks jumped forward or is behind the run history.
func (r Result) AllowsFYActions() bool {
	if r.Kind == KindOff && !r.DateSafe {
		return false
	}
	return r.Kind != KindSkewed && !r.ForwardSuspect && !r.HistoryBehind
}

// AllowsDeadlineAction is true when the clock is OK, OFF on the same IST date as internet time, or UNVERIFIED
// but plausible and not forward suspect.
func (r Result) AllowsDeadlineAction() bool {
	switch r.Kind {
	case KindOK:
		return true
	case KindOff:
		return r.DateSafe && !r.ForwardSuspect && !r.HistoryBehind
	}
	return r.Kind == KindUnverified && r.Plausible && !r.ForwardSuspect
}

// OffsetKeepsDate reports whether a clock reading now that is offset ahead of internet time (offset = clock minus
// internet time) shows the same IST calendar date as internet time, now - offset (#39).
func OffsetKeepsDate(now time.Time, offset time.Duration) bool {
	return fy.DateOf(now) == fy.DateOf(now.Add(-offset))
}

type Checker struct {
	Client      *http.Client
	URL         string
	URLFallback string
}

// New returns a Checker with the Google URLs and a default client (timeout ClockCheckTimeout), direct.
func New() *Checker { return NewWithProxy("") }

// NewWithProxy is New through the proxy of config network.proxy (an http://host:port URL, already validated; empty
// means direct, whatever the machine's proxy variables say; 2.1 B12).
func NewWithProxy(proxy string) *Checker {
	return &Checker{
		Client:      defaultClient(proxy),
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

func defaultClient(proxy string) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	if u, err := url.Parse(proxy); err == nil && proxy != "" {
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{
		Timeout:       clockCheckTimeout,
		CheckRedirect: noRedirect,
		Transport:     tr,
	}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Measurement is one internet time measurement.
type Measurement struct {
	State  schedule.InternetState
	Offset time.Duration // clock minus internet time; only for InternetMeasured
	Err    string        // why no time was measured ("" when measured)
}

// SkewS is Offset in whole seconds.
func (m Measurement) SkewS() int64 { return int64(math.Round(m.Offset.Seconds())) }

// Measure asks the primary source, then the fallback, for internet time. now is the caller's wall clock at the
// start; the time the request took is added. A certificate-date error (the server's certificate is expired or
// not yet valid at the machine's date) is InternetCertDate: evidence of a clock far off (P121), not "cannot
// check". It is reported when no source gave a time and at least one failed on the certificate date.
func (c *Checker) Measure(ctx context.Context, now time.Time) Measurement {
	t0 := time.Now()

	base := c.Client
	if base == nil {
		base = defaultClient("")
	}
	// Shallow copy: the caller's client is never mutated.
	client := *base
	client.CheckRedirect = noRedirect

	serverDate, st, why := fetchDate(ctx, &client, c.URL)
	if st != schedule.InternetMeasured {
		d2, st2, why2 := fetchDate(ctx, &client, c.URLFallback)
		switch {
		case st2 == schedule.InternetMeasured:
			serverDate, st, why = d2, st2, ""
		case st != schedule.InternetCertDate && st2 == schedule.InternetCertDate:
			st, why = st2, why2
		case why == "":
			st, why = st2, why2
		}
	}
	if st != schedule.InternetMeasured {
		return Measurement{State: st, Err: why}
	}
	local := now.Add(time.Since(t0))
	return Measurement{State: schedule.InternetMeasured, Offset: local.Sub(serverDate)}
}

// Check runs s6.1. now is the caller's wall clock; lastStarted is the newest run start (zero = no history).
// The doctor uses it; the service's verdict is core/clockwatch.
func (c *Checker) Check(ctx context.Context, now time.Time, lastStarted time.Time, p Purpose) Result {
	m := c.Measure(ctx, now)
	switch m.State {
	case schedule.InternetMeasured:
		skewS := m.SkewS()
		if skewS > int64(SkewLimit/time.Second) || skewS < -int64(SkewLimit/time.Second) {
			return Result{Kind: KindSkewed, SkewS: skewS, Source: sourceGoogle, Reason: "server clock differs from Google by more than the limit"}
		}
		return Result{Kind: KindOK, SkewS: skewS, Source: sourceGoogle, Reason: "server clock agrees with Google"}
	case schedule.InternetCertDate:
		return Result{Kind: KindSkewed, Source: sourceGoogle, Reason: CertDateReason}
	}
	return Offline(now, lastStarted, p)
}

// CertDateReason is the Result.Reason of a certificate-date error.
const CertDateReason = "the internet time server's certificate is not valid at the server's date: the clock is far off"

// fetchDate sends HEAD to url and returns its Date header. Any HTTP status counts; redirects are not followed.
// The state is InternetMeasured, InternetCertDate (TLS certificate expired or not yet valid at this clock),
// InternetUnreachable (no answer) or InternetError (an answer without a usable Date); why says what failed.
func fetchDate(ctx context.Context, client *http.Client, url string) (time.Time, schedule.InternetState, string) {
	if url == "" {
		return time.Time{}, schedule.InternetUnreachable, ""
	}
	reqCtx, cancel := context.WithTimeout(ctx, clockCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, url, nil)
	if err != nil {
		return time.Time{}, schedule.InternetError, err.Error()
	}
	resp, err := client.Do(req)
	if err != nil {
		if IsCertDateError(err) {
			return time.Time{}, schedule.InternetCertDate, err.Error()
		}
		return time.Time{}, schedule.InternetUnreachable, err.Error()
	}
	resp.Body.Close()
	d, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return time.Time{}, schedule.InternetError, "no usable Date header"
	}
	return d, schedule.InternetMeasured, ""
}

// IsCertDateError reports whether err is a TLS certificate that is expired or not yet valid at the time the
// check used (x509 reason Expired covers both).
func IsCertDateError(err error) bool {
	var inv x509.CertificateInvalidError
	return errors.As(err, &inv) && inv.Reason == x509.Expired
}

// Offline is the s6.1 step 6 fallback based on run history.
func Offline(now, lastStarted time.Time, p Purpose) Result {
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
	if r.Kind == KindOff {
		m["date_safe"] = r.DateSafe
	}
	if r.ForwardSuspect {
		m["forward_suspect"] = true
	}
	if r.HistoryBehind {
		m["history_behind"] = true
	}
	if r.Verdict != "" {
		m["verdict"] = r.Verdict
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
