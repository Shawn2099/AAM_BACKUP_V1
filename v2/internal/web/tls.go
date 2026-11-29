package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"strings"
	"time"

	"aam/internal/paths"
	"aam/internal/winsys"
)

// certBackdate is how far NotBefore sits before the generation time (17 s6.2 step 3b).
const certBackdate = time.Hour

// CertNames carries the subject names for a new certificate (17 s2, s6.2).
type CertNames struct {
	Computer string
	FQDN     string
	IPv4     []net.IP
}

// tlsSeams are the injected side effects of certificate creation (17 s6.2 step 3e).
type tlsSeams struct {
	SetKeyACL func(path string) error
}

// EnsureCert is the production entry point: it binds winsys.SetKeyACL.
func EnsureCert(p paths.Paths, now time.Time, names CertNames, log *slog.Logger) (tls.Certificate, error) {
	return ensureCertWith(tlsSeams{SetKeyACL: winsys.SetKeyACL}, p, now, names, log)
}

// ensureCertWith loads the certificate pair under p.TLSDir when it is usable, and otherwise
// generates, writes and returns a new one (17 s6.2). It is EnsureCert with the seams injected.
func ensureCertWith(s tlsSeams, p paths.Paths, now time.Time, names CertNames, log *slog.Logger) (tls.Certificate, error) {
	if log == nil {
		log = slog.Default()
	}

	certPEM, keyPEM, reason := readCertFiles(p)
	if reason == "" {
		var need bool
		need, reason = NeedsNewCert(certPEM, keyPEM, now)
		if !need {
			cert, err := tls.X509KeyPair(certPEM, keyPEM)
			if err == nil {
				return cert, nil
			}
			reason = "unusable"
		}
	}

	serial, err := newCertSerial()
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("tls: serial: %w", err)
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("tls: generate key: %w", err)
	}
	tmpl := BuildCertTemplate(now, names, serial)
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, priv.Public(), priv)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("tls: create certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("tls: marshal key: %w", err)
	}
	certOut := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyOut := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	if err := writeCertFiles(p, certOut, keyOut); err != nil {
		return tls.Certificate{}, err
	}
	cert, err := tls.X509KeyPair(certOut, keyOut)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("tls: load generated pair: %w", err)
	}

	if err := s.SetKeyACL(p.TLSKey()); err != nil {
		// The Root ACL still protects the key; doctor reports a missing key ACL (17 s6.2 step 3e).
		log.Warn("tls_cert", "reason", "key_acl_failed", "err", err.Error())
	}

	dns, ips := certSANs(names)
	log.Info("tls_cert",
		"reason", reason,
		"not_after", tmpl.NotAfter.UTC().Format(time.RFC3339),
		"dns", strings.Join(dns, ","),
		"ips", strings.Join(ips, ","),
	)
	return cert, nil
}

// NeedsNewCert is the pure load check (17 s6.2 step 2). It returns (false, "") when the pair is
// usable at now, and (true, reason) otherwise. SAN and NotBefore are not checked.
func NeedsNewCert(certPEM, keyPEM []byte, now time.Time) (bool, string) {
	certBlk := firstPEMBlock(certPEM, "CERTIFICATE")
	if certBlk == nil {
		return true, "unreadable"
	}
	cert, err := x509.ParseCertificate(certBlk.Bytes)
	if err != nil {
		return true, "unreadable"
	}
	keyBlk := firstPEMBlock(keyPEM, "PRIVATE KEY")
	if keyBlk == nil {
		return true, "unreadable"
	}
	key, err := x509.ParsePKCS8PrivateKey(keyBlk.Bytes)
	if err != nil {
		return true, "unreadable"
	}
	ek, ok := key.(*ecdsa.PrivateKey)
	if !ok || ek.Curve != elliptic.P256() {
		return true, "wrong_key_type"
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(&ek.PublicKey) {
		return true, "mismatched"
	}
	if !now.Before(cert.NotAfter) {
		return true, "expired"
	}
	return false, ""
}

// BuildCertTemplate is the pure template builder (17 s6.2 step 3b).
func BuildCertTemplate(now time.Time, n CertNames, serial *big.Int) *x509.Certificate {
	notBefore := now.Add(-certBackdate)
	dns, _ := certSANs(n)
	return &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: n.Computer},
		NotBefore:             notBefore,
		NotAfter:              notBefore.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              dns,
		IPAddresses:           ipv4List(n.IPv4),
	}
}

// ipv4List returns the IPv4 addresses in first-seen order without duplicates; non-IPv4 and nil
// entries are dropped.
func ipv4List(in []net.IP) []net.IP {
	out := make([]net.IP, 0, len(in))
	for _, ip := range in {
		v4 := ip.To4()
		if v4 == nil {
			continue
		}
		dup := false
		for _, have := range out {
			if have.Equal(v4) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, v4)
		}
	}
	return out
}

// certSANs returns the DNS names (computer name, then a distinct FQDN) and the IPv4 strings
// used in the template and the INFO log.
func certSANs(n CertNames) ([]string, []string) {
	dns := []string{n.Computer}
	if n.FQDN != "" && !strings.EqualFold(n.FQDN, n.Computer) {
		dns = append(dns, n.FQDN)
	}
	ips := make([]string, 0)
	for _, ip := range ipv4List(n.IPv4) {
		ips = append(ips, ip.String())
	}
	return dns, ips
}

// readCertFiles reads server.crt and server.key. On failure it returns the reason for the log:
// "missing" when a file does not exist, otherwise "unreadable".
func readCertFiles(p paths.Paths) ([]byte, []byte, string) {
	certPEM, err := os.ReadFile(p.TLSCert())
	if err != nil {
		return nil, nil, readReason(err)
	}
	keyPEM, err := os.ReadFile(p.TLSKey())
	if err != nil {
		return nil, nil, readReason(err)
	}
	return certPEM, keyPEM, ""
}

func readReason(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return "missing"
	}
	return "unreadable"
}

// writeCertFiles writes both files through *.tmp files with fsync, then renames the key before
// the certificate (17 s6.2 step 3d). Temp files are removed on failure.
func writeCertFiles(p paths.Paths, certOut, keyOut []byte) (err error) {
	if err := os.MkdirAll(p.TLSDir(), 0o755); err != nil {
		return fmt.Errorf("tls: create folder: %w", err)
	}
	keyTmp := p.TLSKey() + ".tmp"
	certTmp := p.TLSCert() + ".tmp"
	defer func() {
		if err != nil {
			removeTmpFile(keyTmp)
			removeTmpFile(certTmp)
		}
	}()
	if err = writeSynced(keyTmp, keyOut, 0o600); err != nil {
		return fmt.Errorf("tls: write key: %w", err)
	}
	if err = writeSynced(certTmp, certOut, 0o644); err != nil {
		return fmt.Errorf("tls: write certificate: %w", err)
	}
	if err = replaceFile(keyTmp, p.TLSKey()); err != nil {
		return fmt.Errorf("tls: replace key: %w", err)
	}
	if err = replaceFile(certTmp, p.TLSCert()); err != nil {
		return fmt.Errorf("tls: replace certificate: %w", err)
	}
	return nil
}

// writeSynced creates path (truncating), writes data, and fsyncs it.
func writeSynced(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// replaceFile renames tmp over dst. A directory squatting on dst is removed first, since a
// rename cannot replace a directory.
func replaceFile(tmp, dst string) error {
	if fi, err := os.Lstat(dst); err == nil && fi.IsDir() {
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// removeTmpFile deletes a leftover temp file, but only if it is a regular file.
func removeTmpFile(path string) {
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() {
		_ = os.Remove(path)
	}
}

// newCertSerial returns a random positive serial of up to 128 bits.
func newCertSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, err
	}
	if n.Sign() == 0 {
		n.SetInt64(1)
	}
	return n, nil
}

// firstPEMBlock returns the first PEM block of the given type, or nil.
func firstPEMBlock(data []byte, typ string) *pem.Block {
	for {
		var blk *pem.Block
		blk, data = pem.Decode(data)
		if blk == nil {
			return nil
		}
		if blk.Type == typ {
			return blk
		}
	}
}
