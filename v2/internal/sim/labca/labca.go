//go:build sim

// Package labca makes the lane's lab certificate authority and the server certificates of the local
// internet-time server and the local mail server. The CA certificate is what the lab settings name as
// nettime_ca and mail_ca; the private keys stay in the lane folder (the controller restricts its ACL).
//
// Validity: by default every certificate is valid from 2020-01-01 to 2039-12-31, which covers every lab
// date a lane uses but not a "dead battery" date such as 2019-01-01, so a program whose clock is years
// out really fails the certificate check (HARNESS.md section 4).
package labca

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
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Default validity window.
var (
	DefaultNotBefore = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	DefaultNotAfter  = time.Date(2039, 12, 31, 0, 0, 0, 0, time.UTC)
)

// CA is a lab certificate authority.
type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
	DER  []byte
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	return n
}

// NewCA makes a CA named for the lane.
func NewCA(lane string) (*CA, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "AAM lab CA " + lane, Organization: []string{"aamsim"}},
		NotBefore:             DefaultNotBefore,
		NotAfter:              DefaultNotAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if err != nil {
		return nil, err
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: c, Key: k, DER: der}, nil
}

// Pool returns a pool trusting only this CA.
func (ca *CA) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(ca.Cert)
	return p
}

// Leaf makes a server certificate for 127.0.0.1 and localhost valid between nb and na (zero: defaults).
func (ca *CA) Leaf(cn string, nb, na time.Time) (tls.Certificate, error) {
	if nb.IsZero() {
		nb = DefaultNotBefore
	}
	if na.IsZero() {
		na = DefaultNotAfter
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	t := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: cn, Organization: []string{"aamsim"}},
		NotBefore:    nb,
		NotAfter:     na,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, t, ca.Cert, &k.PublicKey, ca.Key)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der, ca.DER}, PrivateKey: k, Leaf: leaf}, nil
}

// Files of a lane's PKI folder.
const (
	CAFile    = "lab_ca.pem"
	CAKeyFile = "lab_ca.key"
)

// Save writes the CA certificate and key into dir. The key file is written 0600; on Windows the caller
// also restricts the folder's ACL.
func (ca *CA) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(ca.Key)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, CAKeyFile), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, CAFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.DER}), 0o644)
}

// Load reads a CA written by Save.
func Load(dir string) (*CA, error) {
	cb, err := os.ReadFile(filepath.Join(dir, CAFile))
	if err != nil {
		return nil, err
	}
	kb, err := os.ReadFile(filepath.Join(dir, CAKeyFile))
	if err != nil {
		return nil, err
	}
	cp, _ := pem.Decode(cb)
	kp, _ := pem.Decode(kb)
	if cp == nil || kp == nil {
		return nil, errors.New("labca: bad PEM")
	}
	c, err := x509.ParseCertificate(cp.Bytes)
	if err != nil {
		return nil, err
	}
	k, err := x509.ParseECPrivateKey(kp.Bytes)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: c, Key: k, DER: cp.Bytes}, nil
}

// LoadOrCreate loads the lane's CA, or makes and saves one.
func LoadOrCreate(dir, lane string) (*CA, error) {
	if ca, err := Load(dir); err == nil {
		return ca, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("labca: %s: %w", dir, err)
	}
	ca, err := NewCA(lane)
	if err != nil {
		return nil, err
	}
	return ca, ca.Save(dir)
}

// PoolFromFile reads a CA PEM file into a pool (what the lab build does with nettime_ca and mail_ca).
func PoolFromFile(path string) (*x509.CertPool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p := x509.NewCertPool()
	if !p.AppendCertsFromPEM(b) {
		return nil, fmt.Errorf("labca: no certificate in %s", path)
	}
	return p, nil
}
