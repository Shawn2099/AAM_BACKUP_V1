package web

// T1 (2.1 B13): the supplied certificate. Test certificates are built here with crypto/x509, not with the code
// under test.

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"os"
	"strings"
	"testing"
	"time"

	"aam/internal/paths"
)

func tlsRSA(t *testing.T, bits int) crypto.Signer {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	return k
}

func suppliedWrite(t *testing.T, e tlsE, certPEM, keyPEM []byte) {
	t.Helper()
	if err := os.MkdirAll(e.p.TLSDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cp, kp := SuppliedCertPaths(e.p)
	if certPEM != nil {
		if err := os.WriteFile(cp, certPEM, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if keyPEM != nil {
		if err := os.WriteFile(kp, keyPEM, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

type tlsE struct{ p paths.Paths }

// TestSuppliedCertTable: good, expired, wrong name, broken, missing and the other bad cases. In every bad case
// the built-in pair serves and the notice says why; a good pair is served and nothing is written or deleted.
func TestSuppliedCertTable(t *testing.T) {
	good := func(t *testing.T, k crypto.Signer) ([]byte, []byte) {
		return tlsPair(t, k, tlsNow.Add(-time.Hour), tlsNow.AddDate(1, 0, 0), []string{"SRV01"}, nil)
	}
	cases := []struct {
		name        string
		make        func(t *testing.T) (certPEM, keyPEM []byte) // nil: no files
		wantUsed    bool
		wantPresent bool
		wantReason  string
	}{
		{"none supplied", nil, false, false, ""},
		{"good ecdsa", func(t *testing.T) ([]byte, []byte) { return good(t, tlsP256(t)) }, true, true, ""},
		{"good rsa 2048", func(t *testing.T) ([]byte, []byte) { return good(t, tlsRSA(t, 2048)) }, true, true, ""},
		{"good by address only", func(t *testing.T) ([]byte, []byte) {
			return tlsPair(t, tlsP256(t), tlsNow.Add(-time.Hour), tlsNow.AddDate(1, 0, 0), []string{"other"}, tlsIPs("10.0.0.5"))
		}, true, true, ""},
		{"good by fqdn only", func(t *testing.T) ([]byte, []byte) {
			return tlsPair(t, tlsP256(t), tlsNow.Add(-time.Hour), tlsNow.AddDate(1, 0, 0), []string{"srv01.firm.local"}, nil)
		}, true, true, ""},
		{"expired", func(t *testing.T) ([]byte, []byte) {
			return tlsPair(t, tlsP256(t), tlsNow.AddDate(-2, 0, 0), tlsNow.Add(-time.Hour), []string{"SRV01"}, nil)
		}, false, true, "expired"},
		{"not yet valid", func(t *testing.T) ([]byte, []byte) {
			return tlsPair(t, tlsP256(t), tlsNow.Add(time.Hour), tlsNow.AddDate(1, 0, 0), []string{"SRV01"}, nil)
		}, false, true, "not valid until"},
		{"wrong name", func(t *testing.T) ([]byte, []byte) {
			return tlsPair(t, tlsP256(t), tlsNow.Add(-time.Hour), tlsNow.AddDate(1, 0, 0), []string{"other.example"}, tlsIPs("192.168.9.9"))
		}, false, true, "does not cover this server"},
		{"rsa too small", func(t *testing.T) ([]byte, []byte) { return good(t, tlsRSA(t, 1024)) }, false, true, "1024 bits"},
		{"key mismatch", func(t *testing.T) ([]byte, []byte) {
			c, _ := good(t, tlsP256(t))
			_, k := good(t, tlsP256(t))
			return c, k
		}, false, true, "does not match"},
		{"broken files", func(t *testing.T) ([]byte, []byte) { return []byte("not a pem"), []byte("nor this") }, false, true, "not a readable certificate"},
		{"key file missing", func(t *testing.T) ([]byte, []byte) { c, _ := good(t, tlsP256(t)); return c, nil }, false, true, "SuppliedKeyFileMissing"},
		{"cert file missing", func(t *testing.T) ([]byte, []byte) { _, k := good(t, tlsP256(t)); return nil, k }, false, true, "SuppliedCertFileMissing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := tlsPaths(t)
			var certPEM, keyPEM []byte
			if c.make != nil {
				certPEM, keyPEM = c.make(t)
				suppliedWrite(t, tlsE{p}, certPEM, keyPEM)
			}
			log, _ := tlsLogger()
			cert, notice, err := chooseCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), log)
			if err != nil {
				t.Fatalf("chooseCert: %v (the dashboard must always get a certificate)", err)
			}
			if len(cert.Certificate) == 0 {
				t.Fatalf("no certificate returned")
			}
			if err := tlsHandshake(cert); err != nil {
				t.Fatalf("the returned certificate cannot serve: %v", err)
			}
			if c.wantUsed {
				if notice != "" {
					t.Errorf("notice = %q, want none", notice)
				}
				if _, err := os.Stat(p.TLSCert()); err == nil {
					t.Errorf("the built-in pair was written although the supplied pair is good")
				}
			} else {
				if _, err := os.Stat(p.TLSCert()); err != nil {
					t.Errorf("built-in pair not in place: %v", err)
				}
				if c.wantPresent {
					want := c.wantReason
					switch want {
					case "SuppliedKeyFileMissing":
						want = SuppliedKeyFile + " is missing"
					case "SuppliedCertFileMissing":
						want = SuppliedCertFile + " is missing"
					}
					if !strings.HasPrefix(notice, "AAM Backup does not use the certificate that you gave: ") || !strings.Contains(notice, want) {
						t.Errorf("notice = %q, want it to say %q", notice, want)
					}
				} else if notice != "" {
					t.Errorf("notice = %q, want none when nothing is supplied", notice)
				}
			}
			// The supplied files are never changed by the program.
			cp, kp := SuppliedCertPaths(p)
			for path, want := range map[string][]byte{cp: certPEM, kp: keyPEM} {
				got, err := os.ReadFile(path)
				if want == nil {
					if err == nil {
						t.Errorf("%s was created by the program", path)
					}
					continue
				}
				if err != nil || string(got) != string(want) {
					t.Errorf("%s was changed or removed (err %v)", path, err)
				}
			}
		})
	}
}

// TestSuppliedCertServedIsTheSuppliedOne: a good supplied pair is the one the chooser returns.
func TestSuppliedCertServedIsTheSuppliedOne(t *testing.T) {
	p := tlsPaths(t)
	c, k := tlsPair(t, tlsRSA(t, 2048), tlsNow.Add(-time.Hour), tlsNow.AddDate(1, 0, 0), []string{"SRV01"}, nil)
	suppliedWrite(t, tlsE{p}, c, k)
	cert, notice, err := chooseCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), nil)
	if err != nil || notice != "" {
		t.Fatalf("err %v notice %q", err, notice)
	}
	if string(cert.Certificate[0]) != string(tlsDER(t, c)) {
		t.Errorf("the served certificate is not the supplied one")
	}
}

// TestCertNoticeBanner: the banner shows the reason, amber, and nothing when there is none.
func TestCertNoticeBanner(t *testing.T) {
	if got := BuildBanners(BannerInput{}, nil); len(got) != 0 {
		t.Errorf("no notice: banners %v", got)
	}
	got := BuildBanners(BannerInput{CertNotice: "AAM Backup does not use the certificate that you gave: it expired on 2026-01-01."}, nil)
	if len(got) != 1 || got[0].Colour != ColourAmber || !strings.Contains(got[0].Text, "expired on 2026-01-01") ||
		!strings.Contains(got[0].Text, "built-in certificate") {
		t.Errorf("banner = %+v", got)
	}
	SetCertNotice("x")
	if CertNotice() != "x" {
		t.Errorf("CertNotice round trip")
	}
	SetCertNotice("")
}

// TestStatusPageShowsSuppliedCertBanner: through GET /status, the real page, the banner appears when the supplied
// certificate is not used and is gone when it is.
func TestStatusPageShowsSuppliedCertBanner(t *testing.T) {
	t.Cleanup(func() { SetCertNotice("") })
	e := hdEnv(t, pgConfig(t, "fy", `\nas\b\Data`, 45), srvNow)
	get := func() string {
		rec := hdDo(t, e, hdViewer, "GET", "/status", nil, "")
		if rec.Code != 200 {
			t.Fatalf("GET /status = %d", rec.Code)
		}
		return rec.Body.String()
	}
	SetCertNotice("")
	if strings.Contains(get(), "supplied certificate") {
		t.Errorf("banner shown with no notice")
	}
	SetCertNotice("AAM Backup does not use the certificate that you gave: it expired on 2026-01-01.")
	if body := get(); !strings.Contains(body, "AAM Backup does not use the certificate that you gave: it expired on 2026-01-01.") {
		t.Errorf("status page has no certificate banner")
	}
}
