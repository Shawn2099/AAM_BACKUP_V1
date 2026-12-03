package clockcheck_test

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aam/internal/clockcheck"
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
}
