// Package password holds the dashboard password primitives (17 s6.1): Argon2id
// PHC hashing and verification, the session-cookie fingerprint and the new
// password checks. It is L0: pure, no I/O, no clock.
package password

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// PasswordMinLength is the minimum password length in runes (03 s9, PROPOSED-ADD).
const PasswordMinLength = 10

// PasswordMaxLength is the maximum password length in bytes (03 s9, PROPOSED-ADD).
const PasswordMaxLength = 1024

// Argon2id parameters used by Hash (03 s9 Argon2: m = 64 MiB, t = 3, p = 2, salt 16 B, key 32 B).
const (
	argonMemory  = 65536 // KiB
	argonTime    = 3
	argonThreads = 2
	argonKeyLen  = 32
	argonSaltLen = 16
)

// Bounds enforced by parsePHC (17 s6.1 Verify step 3 and 4). They stop a tampered
// string from forcing an oversized Argon2 computation.
const (
	minMemory  = 8
	maxMemory  = 1048576
	minTime    = 1
	maxTime    = 16
	minThreads = 1
	maxThreads = 16
	minSaltLen = 8
	maxSaltLen = 64
	minKeyLen  = 16
	maxKeyLen  = 64
)

var (
	// ErrMalformed means the PHC string does not have the expected structure or values.
	ErrMalformed = errors.New("password: malformed hash")
	// ErrUnsupported means the PHC string uses another algorithm or version.
	ErrUnsupported = errors.New("password: unsupported hash")
	// ErrTooShort means the new password has fewer than PasswordMinLength runes.
	ErrTooShort = errors.New("password: too short")
	// ErrTooLong means the new password is longer than PasswordMaxLength bytes.
	ErrTooLong = errors.New("password: too long")
	// ErrControlChar means the new password contains a control character.
	ErrControlChar = errors.New("password: control character")
)

// phcHash is the parsed form of a PHC string (17 s6.1 Verify steps 1-4).
type phcHash struct {
	M, T, P uint32
	Salt    []byte
	Key     []byte
}

// rawB64 is the PHC base64 variant: standard alphabet, no padding.
var rawB64 = base64.RawStdEncoding

// Hash returns the PHC string of pw. The 16-byte salt is read from rnd; the only
// error is a failure of rnd.
func Hash(pw string, rnd io.Reader) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := io.ReadFull(rnd, salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		rawB64.EncodeToString(salt), rawB64.EncodeToString(key)), nil
}

// Verify reports whether pw matches the PHC string phc. It recomputes the key with
// the parameters written in phc, not the package defaults. (false, nil) means a
// wrong password; a malformed or unsupported string returns an error and never
// reaches the Argon2 computation.
func Verify(phc, pw string) (bool, error) {
	h, err := parsePHC(phc)
	if err != nil {
		return false, err
	}
	calc := argon2.IDKey([]byte(pw), h.Salt, h.T, h.M, uint8(h.P), uint32(len(h.Key)))
	return subtle.ConstantTimeCompare(calc, h.Key) == 1, nil
}

// Fingerprint returns the first 8 bytes of SHA-256(adminHash + "\n" + viewerHash)
// as 16 lowercase hex characters (03 s10.9).
func Fingerprint(adminHash, viewerHash string) string {
	sum := sha256.Sum256([]byte(adminHash + "\n" + viewerHash))
	return hex.EncodeToString(sum[:8])
}

// CheckNew validates a new password: at least PasswordMinLength runes, at most
// PasswordMaxLength bytes, and no control character. Spaces are kept, not trimmed.
func CheckNew(pw string) error {
	if utf8.RuneCountInString(pw) < PasswordMinLength {
		return ErrTooShort
	}
	if len(pw) > PasswordMaxLength {
		return ErrTooLong
	}
	for _, r := range pw {
		if unicode.IsControl(r) {
			return ErrControlChar
		}
	}
	return nil
}

// parsePHC splits and checks a PHC string. Every structural, parameter and length
// check happens here, before any Argon2 work.
func parsePHC(s string) (phcHash, error) {
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[0] != "" {
		return phcHash{}, ErrMalformed
	}
	if parts[1] != "argon2id" {
		return phcHash{}, ErrUnsupported
	}
	if parts[2] != "v=19" {
		return phcHash{}, ErrUnsupported
	}

	m, t, p, err := parseParams(parts[3])
	if err != nil {
		return phcHash{}, err
	}
	if m < minMemory || m > maxMemory || t < minTime || t > maxTime || p < minThreads || p > maxThreads {
		return phcHash{}, ErrMalformed
	}

	salt, err := decodeRaw(parts[4], minSaltLen, maxSaltLen)
	if err != nil {
		return phcHash{}, err
	}
	key, err := decodeRaw(parts[5], minKeyLen, maxKeyLen)
	if err != nil {
		return phcHash{}, err
	}
	return phcHash{M: m, T: t, P: p, Salt: salt, Key: key}, nil
}

// parseParams parses "m=<int>,t=<int>,p=<int>" in that order.
func parseParams(s string) (m, t, p uint32, err error) {
	fields := strings.Split(s, ",")
	if len(fields) != 3 {
		return 0, 0, 0, ErrMalformed
	}
	if m, err = parseParam(fields[0], "m"); err != nil {
		return 0, 0, 0, err
	}
	if t, err = parseParam(fields[1], "t"); err != nil {
		return 0, 0, 0, err
	}
	if p, err = parseParam(fields[2], "p"); err != nil {
		return 0, 0, 0, err
	}
	return m, t, p, nil
}

func parseParam(field, name string) (uint32, error) {
	v, ok := strings.CutPrefix(field, name+"=")
	if !ok {
		return 0, ErrMalformed
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return 0, ErrMalformed
	}
	return uint32(n), nil
}

// decodeRaw decodes an unpadded standard base64 field and checks its decoded
// length. Input that does not re-encode to the same text (padding, stray newlines,
// non-zero trailing bits) is malformed.
func decodeRaw(s string, minLen, maxLen int) ([]byte, error) {
	b, err := rawB64.DecodeString(s)
	if err != nil || rawB64.EncodeToString(b) != s {
		return nil, ErrMalformed
	}
	if len(b) < minLen || len(b) > maxLen {
		return nil, ErrMalformed
	}
	return b, nil
}
