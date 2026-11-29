package web

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"aam/internal/paths"
)

// ---------------------------------------------------------------------------
// M5-C04 tests: self-signed TLS certificate create / load / regenerate
// (17 s2, s5.3, s6.2; s13.4 WEB-301..WEB-313). INT-WEB-001 is chunk C17, not here.
//
// Pure rules (NeedsNewCert, BuildCertTemplate) take `now` injected. Component
// rules run on the real filesystem in t.TempDir(). The only seam is the key-ACL
// call (winsys.SetKeyACL in production) passed as tlsSeams.SetKeyACL.
// Test certificates are built here with crypto/x509 directly, not with the code
// under test, so a broken generator cannot hide a broken checker.
//
// The STUB block below is compile-only so this file builds before web/tls.go
// exists. Every stub body is wrong on purpose, so the tests fail on assertions.
// When tls.go lands: move the declarations there and delete the STUB block.
// ---------------------------------------------------------------------------

// ---- shared fixtures and helpers -------------------------------------------

// tlsNow is the injected clock: whole seconds, so x509 times compare exactly.
var tlsNow = time.Unix(1800000000, 0)

func tlsNames() CertNames {
	return CertNames{Computer: "SRV01", FQDN: "srv01.firm.local", IPv4: tlsIPs("10.0.0.5")}
}

// tlsOKSeams is the ACL seam that succeeds (no icacls is run in tests).
func tlsOKSeams() tlsSeams {
	return tlsSeams{SetKeyACL: func(string) error { return nil }}
}

func tlsLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

func tlsIPs(s ...string) []net.IP {
	out := make([]net.IP, 0, len(s))
	for _, v := range s {
		out = append(out, net.ParseIP(v))
	}
	return out
}

func tlsIPStrings(ips []net.IP) []string {
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, ip.String())
	}
	return out
}

func tlsPaths(t *testing.T) paths.Paths {
	t.Helper()
	return paths.New(t.TempDir(), t.TempDir())
}

func tlsP256(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate P-256 key: %v", err)
	}
	return k
}

// tlsPair self-signs a leaf with priv and returns (certPEM, keyPEM); the key is PKCS#8.
func tlsPair(t *testing.T, priv crypto.Signer, notBefore, notAfter time.Time, dns []string, ips []net.IP) ([]byte, []byte) {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "SRV01"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		DNSNames:              dns,
		IPAddresses:           ips,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, priv.Public(), priv)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal PKCS#8 key: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}

// tlsValidPair is a P-256 pair valid from tlsNow-1h to tlsNow+10y, SANs SRV01 and 10.0.0.5.
// Each call makes a new key.
func tlsValidPair(t *testing.T) ([]byte, []byte) {
	t.Helper()
	return tlsPair(t, tlsP256(t), tlsNow.Add(-time.Hour), tlsNow.AddDate(10, 0, 0),
		[]string{"SRV01"}, tlsIPs("10.0.0.5"))
}

func tlsWriteFiles(t *testing.T, p paths.Paths, certPEM, keyPEM []byte) {
	t.Helper()
	if err := os.MkdirAll(p.TLSDir(), 0o755); err != nil {
		t.Fatalf("mkdir tls dir: %v", err)
	}
	if err := os.WriteFile(p.TLSCert(), certPEM, 0o644); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(p.TLSKey(), keyPEM, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
}

func tlsReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// tlsDER returns the DER bytes of the first CERTIFICATE block.
func tlsDER(t *testing.T, certPEM []byte) []byte {
	t.Helper()
	blk, _ := pem.Decode(certPEM)
	if blk == nil || blk.Type != "CERTIFICATE" {
		t.Fatal("certificate file does not hold a CERTIFICATE PEM block")
	}
	return blk.Bytes
}

// tlsHandshake runs a real TLS 1.2+ handshake over net.Pipe with cert as the server certificate.
func tlsHandshake(cert tls.Certificate) error {
	sc, cc := net.Pipe()
	defer sc.Close()
	defer cc.Close()
	deadline := time.Now().Add(10 * time.Second)
	_ = sc.SetDeadline(deadline)
	_ = cc.SetDeadline(deadline)
	serverErr := make(chan error, 1)
	go func() {
		s := tls.Server(sc, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		err := s.Handshake()
		if err != nil {
			sc.Close()
		}
		serverErr <- err
	}()
	c := tls.Client(cc, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) // test-only, no trust check
	clientErr := c.Handshake()
	if err := <-serverErr; err != nil {
		return err
	}
	return clientErr
}

// ---------------------------------------------------------------------------
// WEB-301..308: pure rules (unit)
// ---------------------------------------------------------------------------

// WEB-301: template fields for names {SRV01, srv01.firm.local, [10.0.0.5, 192.168.1.9]}.
func TestWEB301_TemplateFields(t *testing.T) {
	n := CertNames{Computer: "SRV01", FQDN: "srv01.firm.local", IPv4: tlsIPs("10.0.0.5", "192.168.1.9")}
	tmpl := BuildCertTemplate(tlsNow, n, big.NewInt(7))
	if tmpl == nil {
		t.Fatal("BuildCertTemplate returned nil")
	}
	if tmpl.Subject.CommonName != "SRV01" {
		t.Errorf("CN = %q, want SRV01", tmpl.Subject.CommonName)
	}
	if want := []string{"SRV01", "srv01.firm.local"}; !slices.Equal(tmpl.DNSNames, want) {
		t.Errorf("DNS = %v, want %v", tmpl.DNSNames, want)
	}
	if want := []string{"10.0.0.5", "192.168.1.9"}; !slices.Equal(tlsIPStrings(tmpl.IPAddresses), want) {
		t.Errorf("IPs = %v, want %v", tlsIPStrings(tmpl.IPAddresses), want)
	}
	if !tmpl.NotBefore.Equal(tlsNow.Add(-time.Hour)) {
		t.Errorf("NotBefore = %v, want now-1h %v", tmpl.NotBefore, tlsNow.Add(-time.Hour))
	}
	if !tmpl.NotAfter.Equal(tmpl.NotBefore.AddDate(10, 0, 0)) {
		t.Errorf("NotAfter = %v, want NotBefore + 10 years", tmpl.NotAfter)
	}
	if tmpl.SerialNumber == nil || tmpl.SerialNumber.Cmp(big.NewInt(7)) != 0 {
		t.Errorf("serial = %v, want the serial passed in (7)", tmpl.SerialNumber)
	}
	if want := []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}; !slices.Equal(tmpl.ExtKeyUsage, want) {
		t.Errorf("ExtKeyUsage = %v, want [ServerAuth]", tmpl.ExtKeyUsage)
	}
	if tmpl.KeyUsage != x509.KeyUsageDigitalSignature {
		t.Errorf("KeyUsage = %v, want DigitalSignature only", tmpl.KeyUsage)
	}
	if !tmpl.BasicConstraintsValid || tmpl.IsCA {
		t.Errorf("BasicConstraintsValid=%v IsCA=%v, want true/false", tmpl.BasicConstraintsValid, tmpl.IsCA)
	}
}

// WEB-302: FQDN empty or equal to the computer name (case-insensitive) adds no DNS name.
func TestWEB302_FQDNEmptyOrEqual(t *testing.T) {
	cases := []struct {
		name string
		fqdn string
	}{
		{"empty", ""},
		{"equal", "SRV01"},
		{"equal lower case", "srv01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpl := BuildCertTemplate(tlsNow, CertNames{Computer: "SRV01", FQDN: tc.fqdn}, big.NewInt(1))
			if tmpl == nil {
				t.Fatal("BuildCertTemplate returned nil")
			}
			if want := []string{"SRV01"}; !slices.Equal(tmpl.DNSNames, want) {
				t.Errorf("DNS = %v, want %v", tmpl.DNSNames, want)
			}
		})
	}
}

// WEB-303: duplicate IPs are removed; first-seen order is kept.
func TestWEB303_DuplicateIPs(t *testing.T) {
	cases := []struct {
		name string
		ips  []string
		want []string
	}{
		{"duplicate pair", []string{"10.0.0.5", "10.0.0.5"}, []string{"10.0.0.5"}},
		{"duplicate after another IP", []string{"10.0.0.5", "192.168.1.9", "10.0.0.5"}, []string{"10.0.0.5", "192.168.1.9"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpl := BuildCertTemplate(tlsNow, CertNames{Computer: "SRV01", IPv4: tlsIPs(tc.ips...)}, big.NewInt(1))
			if tmpl == nil {
				t.Fatal("BuildCertTemplate returned nil")
			}
			if got := tlsIPStrings(tmpl.IPAddresses); !slices.Equal(got, tc.want) {
				t.Errorf("IPs = %v, want %v", got, tc.want)
			}
		})
	}
}

// WEB-304: a generated pair, checked at now, needs no regeneration.
// The pair comes from EnsureCert first start (so a generator that writes unusable files fails here),
// and an independent pair is checked too.
func TestWEB304_NeedsNewCertValid(t *testing.T) {
	p := tlsPaths(t)
	lg, _ := tlsLogger()
	if _, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg); err != nil {
		t.Fatalf("EnsureCert first start: %v", err)
	}
	certPEM := tlsReadFile(t, p.TLSCert())
	keyPEM := tlsReadFile(t, p.TLSKey())
	if need, reason := NeedsNewCert(certPEM, keyPEM, tlsNow); need {
		t.Errorf("generated pair: NeedsNewCert = true (%q), want false", reason)
	}
	c, k := tlsValidPair(t)
	if need, reason := NeedsNewCert(c, k, tlsNow); need {
		t.Errorf("independent valid pair: NeedsNewCert = true (%q), want false", reason)
	}
}

// WEB-305: expiry boundary. now = NotAfter-1s is valid; now = NotAfter is expired ("expired").
func TestWEB305_ExpiredBoundary(t *testing.T) {
	c, k := tlsPair(t, tlsP256(t), tlsNow.Add(-time.Hour), tlsNow, []string{"SRV01"}, tlsIPs("10.0.0.5"))
	if need, reason := NeedsNewCert(c, k, tlsNow.Add(-time.Second)); need || reason != "" {
		t.Errorf("1 s before NotAfter: need=%v reason=%q, want false and empty reason", need, reason)
	}
	if need, reason := NeedsNewCert(c, k, tlsNow); !need || !strings.Contains(strings.ToLower(reason), "expired") {
		t.Errorf("at NotAfter: need=%v reason=%q, want true with reason mentioning \"expired\"", need, reason)
	}
}

// WEB-306: a valid pair with other names is not regenerated. Checked at the pure level and
// through the component path (files on disk are kept byte for byte).
func TestWEB306_NoRegenerationOnNameChange(t *testing.T) {
	c, k := tlsPair(t, tlsP256(t), tlsNow.Add(-time.Hour), tlsNow.AddDate(10, 0, 0),
		[]string{"OLDNAME"}, tlsIPs("10.9.9.9"))
	if need, reason := NeedsNewCert(c, k, tlsNow); need {
		t.Errorf("pair with other SANs: NeedsNewCert = true (%q), want false", reason)
	}

	p := tlsPaths(t)
	tlsWriteFiles(t, p, c, k)
	lg, _ := tlsLogger()
	cert, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
	if err != nil {
		t.Fatalf("EnsureCert with changed names: %v", err)
	}
	if !bytes.Equal(tlsReadFile(t, p.TLSCert()), c) || !bytes.Equal(tlsReadFile(t, p.TLSKey()), k) {
		t.Error("files rewritten although only SAN/IP names changed")
	}
	if len(cert.Certificate) == 0 || !bytes.Equal(cert.Certificate[0], tlsDER(t, c)) {
		t.Error("returned certificate is not the existing one")
	}
}

// WEB-307: NotBefore is not checked. now = NotBefore-2h is not a regeneration trigger.
func TestWEB307_NotBeforeIgnored(t *testing.T) {
	notBefore := tlsNow.Add(-time.Hour)
	c, k := tlsPair(t, tlsP256(t), notBefore, notBefore.AddDate(10, 0, 0),
		[]string{"SRV01"}, tlsIPs("10.0.0.5"))
	now := notBefore.Add(-2 * time.Hour)
	if need, reason := NeedsNewCert(c, k, now); need || reason != "" {
		t.Errorf("now = NotBefore-2h: need=%v reason=%q, want false and empty reason", need, reason)
	}

	p := tlsPaths(t)
	tlsWriteFiles(t, p, c, k)
	lg, _ := tlsLogger()
	if _, err := ensureCertWith(tlsOKSeams(), p, now, tlsNames(), lg); err != nil {
		t.Fatalf("EnsureCert before NotBefore: %v", err)
	}
	if !bytes.Equal(tlsReadFile(t, p.TLSCert()), c) || !bytes.Equal(tlsReadFile(t, p.TLSKey()), k) {
		t.Error("files rewritten before NotBefore")
	}
}

// WEB-308: unusable pairs make NeedsNewCert return true with a reason.
func TestWEB308_UnusableInputs(t *testing.T) {
	validC, validK := tlsValidPair(t)
	_, otherK := tlsValidPair(t) // a valid pair with a different key
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	rsaC, rsaK := tlsPair(t, rsaKey, tlsNow.Add(-time.Hour), tlsNow.AddDate(10, 0, 0),
		[]string{"SRV01"}, tlsIPs("10.0.0.5"))
	p384Key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("generate P-384 key: %v", err)
	}
	p384C, p384K := tlsPair(t, p384Key, tlsNow.Add(-time.Hour), tlsNow.AddDate(10, 0, 0),
		[]string{"SRV01"}, tlsIPs("10.0.0.5"))

	cases := []struct {
		name    string
		certPEM []byte
		keyPEM  []byte
	}{
		{"garbage certificate", []byte("not a certificate"), validK},
		{"garbage key", validC, []byte("not a key")},
		{"swapped files", validK, validC},
		{"mismatched key", validC, otherK},
		{"RSA key", rsaC, rsaK},
		{"P-384 key", p384C, p384K},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			need, reason := NeedsNewCert(tc.certPEM, tc.keyPEM, tlsNow)
			if !need || reason == "" {
				t.Errorf("NeedsNewCert = (%v, %q), want (true, non-empty reason)", need, reason)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// WEB-309..313: component (real filesystem in t.TempDir, ACL seam faked)
// ---------------------------------------------------------------------------

// WEB-309: first start with no tls folder. Files written, key is PKCS#8 PRIVATE KEY (P-256),
// usable certificate returned, log tls_cert reason=missing, no leftover .tmp files (atomic write).
func TestWEB309_EnsureCertFirstStart(t *testing.T) {
	p := tlsPaths(t)
	lg, buf := tlsLogger()
	cert, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
	if err != nil {
		t.Fatalf("EnsureCert first start: %v", err)
	}
	certPEM := tlsReadFile(t, p.TLSCert())
	keyPEM := tlsReadFile(t, p.TLSKey())

	keyBlk, _ := pem.Decode(keyPEM)
	if keyBlk == nil || keyBlk.Type != "PRIVATE KEY" {
		t.Fatal("key file does not hold a PRIVATE KEY PEM block")
	}
	priv, err := x509.ParsePKCS8PrivateKey(keyBlk.Bytes)
	if err != nil {
		t.Fatalf("key is not PKCS#8: %v", err)
	}
	if ek, ok := priv.(*ecdsa.PrivateKey); !ok || ek.Curve != elliptic.P256() {
		t.Errorf("key type = %T, want ECDSA P-256", priv)
	}

	if len(cert.Certificate) == 0 {
		t.Fatal("returned certificate has no DER chain")
	}
	if !bytes.Equal(cert.Certificate[0], tlsDER(t, certPEM)) {
		t.Error("returned certificate differs from server.crt on disk")
	}
	if _, ok := cert.PrivateKey.(*ecdsa.PrivateKey); !ok {
		t.Errorf("returned PrivateKey = %T, want *ecdsa.PrivateKey", cert.PrivateKey)
	}
	if err := tlsHandshake(cert); err != nil {
		t.Errorf("returned certificate is not usable for a TLS handshake: %v", err)
	}

	logs := buf.String()
	if !strings.Contains(logs, "msg=tls_cert") || !strings.Contains(logs, "reason=missing") {
		t.Errorf("log lacks tls_cert reason=missing; log:\n%s", logs)
	}
	if strings.Contains(logs, "PRIVATE KEY") {
		t.Error("log carries key material")
	}

	entries, err := os.ReadDir(p.TLSDir())
	if err != nil {
		t.Fatalf("read tls dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover temp file %s after atomic write", e.Name())
		}
	}
}

// WEB-310: second call loads the existing pair. Same bytes, mtimes unchanged.
func TestWEB310_EnsureCertReuse(t *testing.T) {
	p := tlsPaths(t)
	lg, _ := tlsLogger()
	first, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	certBefore := tlsReadFile(t, p.TLSCert())
	keyBefore := tlsReadFile(t, p.TLSKey())
	certInfo, err := os.Stat(p.TLSCert())
	if err != nil {
		t.Fatal(err)
	}
	keyInfo, err := os.Stat(p.TLSKey())
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(50 * time.Millisecond) // make a rewrite visible in mtime
	second, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if !bytes.Equal(tlsReadFile(t, p.TLSCert()), certBefore) || !bytes.Equal(tlsReadFile(t, p.TLSKey()), keyBefore) {
		t.Error("second call rewrote the files")
	}
	if certAfter, _ := os.Stat(p.TLSCert()); certAfter == nil || !certAfter.ModTime().Equal(certInfo.ModTime()) {
		t.Error("server.crt mtime changed on reuse")
	}
	if keyAfter, _ := os.Stat(p.TLSKey()); keyAfter == nil || !keyAfter.ModTime().Equal(keyInfo.ModTime()) {
		t.Error("server.key mtime changed on reuse")
	}
	if len(second.Certificate) == 0 || len(first.Certificate) == 0 ||
		!bytes.Equal(second.Certificate[0], first.Certificate[0]) {
		t.Error("second call returned a different certificate")
	}
}

// WEB-311: key file replaced by a directory is unreadable, so the pair is regenerated.
func TestWEB311_UnreadableKeyRegenerated(t *testing.T) {
	p := tlsPaths(t)
	c, k := tlsValidPair(t)
	tlsWriteFiles(t, p, c, k)
	if err := os.Remove(p.TLSKey()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p.TLSKey(), 0o755); err != nil {
		t.Fatal(err)
	}

	lg, buf := tlsLogger()
	cert, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
	if err != nil {
		t.Fatalf("regenerate after unreadable key: %v", err)
	}
	fi, err := os.Stat(p.TLSKey())
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("server.key is not a regular file after regeneration (err %v)", err)
	}
	keyBlk, _ := pem.Decode(tlsReadFile(t, p.TLSKey()))
	if keyBlk == nil || keyBlk.Type != "PRIVATE KEY" {
		t.Error("regenerated key file does not hold a PRIVATE KEY PEM block")
	}
	newCert := tlsReadFile(t, p.TLSCert())
	if bytes.Equal(newCert, c) {
		t.Error("certificate was not regenerated")
	}
	if len(cert.Certificate) == 0 || !bytes.Equal(cert.Certificate[0], tlsDER(t, newCert)) {
		t.Error("returned certificate is not the regenerated one on disk")
	}
	if !strings.Contains(buf.String(), "reason=unreadable") {
		t.Errorf("log lacks reason=unreadable; log:\n%s", buf.String())
	}
}

// WEB-312: ACL failure is not fatal. Certificate returned, key ACL applied to server.key,
// WARN tls_cert logged.
func TestWEB312_ACLFailureWarns(t *testing.T) {
	p := tlsPaths(t)
	var aclCalls []string
	seams := tlsSeams{SetKeyACL: func(path string) error {
		aclCalls = append(aclCalls, path)
		return errors.New("icacls exit 1: access denied")
	}}
	lg, buf := tlsLogger()
	cert, err := ensureCertWith(seams, p, tlsNow, tlsNames(), lg)
	if err != nil {
		t.Fatalf("ACL failure must not fail the call: %v", err)
	}
	if len(cert.Certificate) == 0 {
		t.Fatal("no certificate returned after ACL failure")
	}
	if len(aclCalls) != 1 || aclCalls[0] != p.TLSKey() {
		t.Errorf("SetKeyACL calls = %v, want [%s]", aclCalls, p.TLSKey())
	}
	_ = tlsReadFile(t, p.TLSCert())
	_ = tlsReadFile(t, p.TLSKey())
	logs := buf.String()
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "msg=tls_cert") {
		t.Errorf("log lacks WARN tls_cert; log:\n%s", logs)
	}
}

// WEB-313: write failure returns an error and a zero certificate. The control case shows the
// same call succeeds on a writable root, so the failures come from the blocked paths.
// Real filesystem blocks are used instead of a fake: Windows ignores the read-only attribute
// on folders, so a read-only tls dir would not fail the write.
func TestWEB313_WriteFailure(t *testing.T) {
	lg, _ := tlsLogger()

	t.Run("control writable root", func(t *testing.T) {
		p := tlsPaths(t)
		if _, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg); err != nil {
			t.Fatalf("writable root: %v", err)
		}
	})

	t.Run("tls path is a regular file", func(t *testing.T) {
		p := tlsPaths(t)
		if err := os.WriteFile(p.TLSDir(), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}
		cert, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
		if err == nil {
			t.Error("want error when the tls folder cannot be created")
		}
		if len(cert.Certificate) != 0 {
			t.Error("want zero certificate on error")
		}
	})

	t.Run("temp key path is a directory", func(t *testing.T) {
		p := tlsPaths(t)
		if err := os.MkdirAll(p.TLSDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(p.TLSKey()+".tmp", 0o755); err != nil {
			t.Fatal(err)
		}
		cert, err := ensureCertWith(tlsOKSeams(), p, tlsNow, tlsNames(), lg)
		if err == nil {
			t.Error("want error when the temp key file cannot be written")
		}
		if len(cert.Certificate) != 0 {
			t.Error("want zero certificate on error")
		}
	})
}
