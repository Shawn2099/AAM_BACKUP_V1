package winsys

import (
	"bytes"
	"errors"
	"testing"
)

func TestWIN011_012_DPAPI(t *testing.T) {
	plain := []byte("super-secret-payload")
	blob, err := Protect(plain)
	if err != nil {
		t.Fatalf("WIN-011 Protect: %v", err)
	}
	if bytes.Equal(blob, plain) {
		t.Fatalf("WIN-011 Protect returned plaintext")
	}
	got, err := Unprotect(blob)
	if err != nil {
		t.Fatalf("WIN-011 Unprotect: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("WIN-011 Unprotect mismatch")
	}

	// Empty round trip
	eb, err := Protect([]byte{})
	if err != nil {
		t.Fatalf("WIN-011 Protect empty: %v", err)
	}
	eg, err := Unprotect(eb)
	if err != nil || len(eg) != 0 {
		t.Fatalf("WIN-011 Unprotect empty: (%v, %v)", eg, err)
	}

	// WIN-012: Unprotect corrupt -> ErrDPAPI
	if _, err := Unprotect([]byte("not-a-dpapi-blob-at-all")); !errors.Is(err, ErrDPAPI) {
		t.Fatalf("WIN-012 got %v, want ErrDPAPI", err)
	}
}
