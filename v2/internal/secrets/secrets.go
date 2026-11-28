// Package secrets owns secrets.dpapi load/save via DPAPI, per-name get/set, and secret validators.
package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode"
)

const (
	NameSMTPPassword = "smtp_password"
	NameGCSKeyJSON   = "gcs_key_json"
	NameNASPassword  = "nas_password"

	GCSKeyMaxBytes      = 64 * 1024
	NASPasswordMaxRunes = 256
	SessionKeyBytes     = 32
)

var (
	ErrNotFound    = errors.New("secrets: secrets.dpapi not found")
	ErrUnreadable  = errors.New("secrets: secrets.dpapi cannot be read or decrypted")
	ErrUnknownName = errors.New("secrets: unknown secret name")
)

// Warning is a non-fatal validation notice returned by Set / NormalizeSMTPPassword.
type Warning struct {
	Msg string
}

// Secrets holds the decrypted contents of secrets.dpapi.
type Secrets struct {
	SMTPPassword string
	GCSKeyJSON   string
	NASPassword  string
	SessionKey   []byte
}

// Cipher encrypts and decrypts secrets.dpapi payloads.
type Cipher interface {
	Protect(plain []byte) ([]byte, error)
	Unprotect(blob []byte) ([]byte, error)
}

// Store manages secrets.dpapi with an injected Cipher and optional RestrictFile ACL hook.
type Store struct {
	path         string
	cipher       Cipher
	mu           sync.Mutex
	RestrictFile func(path string) error
}

type dpapiPayload struct {
	Version      int    `json:"version"`
	SMTPPassword string `json:"smtp_password"`
	GCSKeyJSON   string `json:"gcs_key_json"`
	NASPassword  string `json:"nas_password"`
	SessionKey   string `json:"session_key"`
}

// Open constructs a Store for path using cipher c. No I/O is performed.
func Open(path string, c Cipher) *Store {
	return &Store{path: path, cipher: c}
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// Snapshot reads and decrypts secrets.dpapi.
func (st *Store) Snapshot() (Secrets, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.snapshotLocked()
}

func (st *Store) snapshotLocked() (Secrets, error) {
	blob, err := os.ReadFile(st.path)
	if err != nil {
		if os.IsNotExist(err) {
			return Secrets{}, ErrNotFound
		}
		return Secrets{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	plain, err := st.cipher.Unprotect(blob)
	if err != nil {
		return Secrets{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	defer zeroBytes(plain)

	var p dpapiPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		return Secrets{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	if p.Version != 1 {
		return Secrets{}, fmt.Errorf("%w: unsupported version %d", ErrUnreadable, p.Version)
	}
	sk, err := base64.StdEncoding.DecodeString(p.SessionKey)
	if err != nil || len(sk) != SessionKeyBytes {
		return Secrets{}, fmt.Errorf("%w: invalid session_key", ErrUnreadable)
	}
	return Secrets{
		SMTPPassword: p.SMTPPassword,
		GCSKeyJSON:   p.GCSKeyJSON,
		NASPassword:  p.NASPassword,
		SessionKey:   sk,
	}, nil
}

func (st *Store) saveLocked(s Secrets) error {
	if len(s.SessionKey) != SessionKeyBytes {
		return fmt.Errorf("secrets: session_key must be %d bytes", SessionKeyBytes)
	}
	p := dpapiPayload{
		Version:      1,
		SMTPPassword: s.SMTPPassword,
		GCSKeyJSON:   s.GCSKeyJSON,
		NASPassword:  s.NASPassword,
		SessionKey:   base64.StdEncoding.EncodeToString(s.SessionKey),
	}
	plain, err := json.Marshal(p)
	if err != nil {
		return err
	}
	defer zeroBytes(plain)

	blob, err := st.cipher.Protect(plain)
	if err != nil {
		return err
	}

	tmp := st.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(blob); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if st.RestrictFile != nil {
		if err := st.RestrictFile(tmp); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, st.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if st.RestrictFile != nil {
		if err := st.RestrictFile(st.path); err != nil {
			return err
		}
	}
	return nil
}

// Create writes a new secrets.dpapi with empty passwords and a fresh 32-byte session key.
func (st *Store) Create() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, err := os.Stat(st.path); err == nil {
		return errors.New("secrets: secrets.dpapi already exists")
	} else if !os.IsNotExist(err) {
		return err
	}
	sk, err := NewSessionKey()
	if err != nil {
		return err
	}
	return st.saveLocked(Secrets{SessionKey: sk})
}

// Get returns a named secret ("smtp_password", "gcs_key_json", or "nas_password").
func (st *Store) Get(name string) (string, error) {
	s, err := st.Snapshot()
	if err != nil {
		return "", err
	}
	switch name {
	case NameSMTPPassword:
		return s.SMTPPassword, nil
	case NameGCSKeyJSON:
		return s.GCSKeyJSON, nil
	case NameNASPassword:
		return s.NASPassword, nil
	default:
		return "", ErrUnknownName
	}
}

// IsSet reports whether the named secret is non-empty without returning its value.
func (st *Store) IsSet(name string) (bool, error) {
	v, err := st.Get(name)
	if err != nil {
		return false, err
	}
	return v != "", nil
}

// SessionKey returns the 32-byte dashboard session key.
func (st *Store) SessionKey() ([]byte, error) {
	s, err := st.Snapshot()
	if err != nil {
		return nil, err
	}
	return s.SessionKey, nil
}

// RotateSessionKey generates a new 32-byte session key and saves secrets.dpapi.
func (st *Store) RotateSessionKey() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, err := st.snapshotLocked()
	if err != nil {
		return err
	}
	sk, err := NewSessionKey()
	if err != nil {
		return err
	}
	s.SessionKey = sk
	return st.saveLocked(s)
}

// Set validates/normalizes value and updates one named secret in secrets.dpapi.
func (st *Store) Set(name string, value []byte) ([]Warning, error) {
	defer zeroBytes(value)

	var warns []Warning
	var cleaned string
	switch name {
	case NameSMTPPassword:
		norm, w, err := NormalizeSMTPPassword(string(value))
		if err != nil {
			return nil, err
		}
		cleaned = norm
		warns = w
	case NameGCSKeyJSON:
		if _, err := ValidateGCSKey(value); err != nil {
			return nil, err
		}
		cleaned = strings.TrimSpace(string(value))
	case NameNASPassword:
		v := string(value)
		if err := ValidateNASPassword(v); err != nil {
			return nil, err
		}
		cleaned = v
	default:
		return nil, ErrUnknownName
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	s, err := st.snapshotLocked()
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, errors.New("run setup first: secrets.dpapi not found")
		}
		return nil, fmt.Errorf("AAM-SYS-14: %w", err)
	}
	switch name {
	case NameSMTPPassword:
		s.SMTPPassword = cleaned
	case NameGCSKeyJSON:
		s.GCSKeyJSON = cleaned
	case NameNASPassword:
		s.NASPassword = cleaned
	}
	if err := st.saveLocked(s); err != nil {
		return nil, err
	}
	return warns, nil
}

// NormalizeSMTPPassword strips all Unicode whitespace and warns if not 16 ASCII letters.
func NormalizeSMTPPassword(v string) (string, []Warning, error) {
	var b strings.Builder
	b.Grow(len(v))
	for _, r := range v {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "", nil, errors.New("the app password is empty")
	}
	is16Letters := len(out) == 16
	if is16Letters {
		for i := 0; i < 16; i++ {
			c := out[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
				is16Letters = false
				break
			}
		}
	}
	if !is16Letters {
		return out, []Warning{{Msg: "Gmail app passwords are 16 letters. Check that you pasted the app password, not your Google password."}}, nil
	}
	return out, nil, nil
}

// ValidateGCSKey validates a Google Cloud service-account JSON key and returns its client_email.
func ValidateGCSKey(data []byte) (string, error) {
	trimmed := strings.TrimSpace(string(data))
	if len(trimmed) == 0 {
		return "", errors.New("GCS key JSON is empty")
	}
	if len(trimmed) > GCSKeyMaxBytes {
		return "", fmt.Errorf("GCS key JSON exceeds %d bytes", GCSKeyMaxBytes)
	}
	var obj struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
	}
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return "", errors.New("GCS key is not valid JSON")
	}
	if obj.Type != "service_account" {
		return "", fmt.Errorf("this file is not a Google service-account key (type is %q)", obj.Type)
	}
	if obj.ClientEmail == "" || !strings.Contains(obj.ClientEmail, "@") {
		return "", errors.New("GCS key is missing a valid client_email")
	}
	if !strings.HasPrefix(obj.PrivateKey, "-----BEGIN PRIVATE KEY-----") {
		return "", errors.New("GCS key is missing a valid private_key")
	}
	return obj.ClientEmail, nil
}

// ValidateNASPassword checks that v is non-empty, has no NUL rune, and is at most 256 runes.
func ValidateNASPassword(v string) error {
	if v == "" {
		return errors.New("NAS password is empty")
	}
	count := 0
	for _, r := range v {
		if r == 0 {
			return errors.New("NAS password must not contain NUL")
		}
		count++
	}
	if count > NASPasswordMaxRunes {
		return fmt.Errorf("NAS password exceeds %d characters", NASPasswordMaxRunes)
	}
	return nil
}

// NewSessionKey generates a cryptographically random 32-byte session key.
func NewSessionKey() ([]byte, error) {
	b := make([]byte, SessionKeyBytes)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}
