//go:build sim

package labca

import (
	"crypto/x509"
	"path/filepath"
	"testing"
	"time"
)

func TestCAAndLeafValidity(t *testing.T) {
	dir := t.TempDir()
	ca, err := LoadOrCreate(filepath.Join(dir, "pki"), "L00")
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrCreate(filepath.Join(dir, "pki"), "L00")
	if err != nil || again.Cert.SerialNumber.Cmp(ca.Cert.SerialNumber) != 0 {
		t.Fatal("the saved CA was not reused")
	}
	pool, err := PoolFromFile(filepath.Join(dir, "pki", CAFile))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := ca.Leaf("nettime", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	verify := func(at time.Time) error {
		_, err := leaf.Leaf.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: at, DNSName: "127.0.0.1"})
		return err
	}
	if err := verify(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("lab date 2026: %v", err)
	}
	if err := verify(time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("a 2019 clock must fail the certificate check")
	}
	// A certificate not valid for the lab date (the "bad certificate" mode).
	bad, _ := ca.Leaf("nettime", time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2002, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := bad.Leaf.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}); err == nil {
		t.Fatal("expired leaf verified")
	}
	// A certificate from another CA is not trusted.
	other, _ := NewCA("other")
	ol, _ := other.Leaf("x", time.Time{}, time.Time{})
	if _, err := ol.Leaf.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}); err == nil {
		t.Fatal("foreign CA trusted")
	}
}
