package clockcheck_test

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/schedule"
)

// TestCLK_NewWithServer: the lab's internet time checker asks only the given server, trusts only the given
// roots, and verifies the certificate at the program's clock.
func TestCLK_NewWithServer(t *testing.T) {
	labDate := time.Date(2027, 3, 31, 18, 0, 0, 0, time.UTC)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", labDate.Format(http.TimeFormat))
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())

	c := clockcheck.NewWithServer(srv.URL, roots, func() time.Time { return labDate })
	if c.URLFallback != "" {
		t.Fatalf("URLFallback = %q, want none (a lab never asks Google)", c.URLFallback)
	}
	r := c.Check(context.Background(), labDate, time.Time{}, clockcheck.ForFY)
	if r.Kind != clockcheck.KindOK || r.Source != "google" {
		t.Fatalf("lab server, lab roots: %+v, want OK from the server", r)
	}

	other := clockcheck.NewWithServer(srv.URL, x509.NewCertPool(), nil)
	if r := other.Check(context.Background(), labDate, time.Time{}, clockcheck.ForFY); r.Kind != clockcheck.KindUnverified {
		t.Fatalf("untrusted server: %+v, want UNVERIFIED (offline fallback)", r)
	}
	if m := other.Measure(context.Background(), labDate); m.State != schedule.InternetUnreachable {
		t.Fatalf("untrusted server: Measure %+v, want unreachable (an untrusted certificate says nothing about the clock)", m)
	}
}

// TestCLK_CertDateErrorIsWrongClock: a clock years out fails the HTTPS check on the certificate's dates. That is
// evidence of a wrong clock (P121, ARCHITECTURE s11 [d6]), not "cannot check": Measure reports InternetCertDate
// and Check reports SKEWED. Both directions: the clock after the certificate's end and before its start.
func TestCLK_CertDateErrorIsWrongClock(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cert := srv.Certificate()
	for name, at := range map[string]time.Time{
		"after NotAfter":   cert.NotAfter.Add(24 * time.Hour),
		"before NotBefore": cert.NotBefore.Add(-24 * time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			c := clockcheck.NewWithServer(srv.URL, roots, func() time.Time { return at })
			m := c.Measure(context.Background(), at)
			if m.State != schedule.InternetCertDate || m.Err == "" {
				t.Fatalf("Measure = %+v, want InternetCertDate with the error", m)
			}
			r := c.Check(context.Background(), at, time.Time{}, clockcheck.ForFY)
			if r.Kind != clockcheck.KindSkewed || r.Reason != clockcheck.CertDateReason || r.AllowsFYActions() {
				t.Fatalf("Check = %+v, want SKEWED for the certificate date", r)
			}
		})
	}
	// Control: the same server at a clock inside the certificate's dates measures normally.
	now := time.Now()
	c := clockcheck.NewWithServer(srv.URL, roots, func() time.Time { return now })
	if m := c.Measure(context.Background(), now); m.State != schedule.InternetMeasured {
		t.Fatalf("control: %+v, want measured", m)
	}
}
