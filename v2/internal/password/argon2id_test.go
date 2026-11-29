package password

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Tests (17 s13.1, WEB-001..WEB-013).
// ---------------------------------------------------------------------------

const (
	goldenPW   = "correct horse"
	goldenSalt = "0123456789abcdef" // 16 bytes, used as the fixed rnd for Hash

	// goldenHash: m=65536 KiB, t=3, p=2, 32-byte key, computed once with
	// golang.org/x/crypto/argon2 IDKey over goldenPW and goldenSalt.
	goldenHash = "$argon2id$v=19$m=65536,t=3,p=2$MDEyMzQ1Njc4OWFiY2RlZg$GQhwAP3gzV19gKYapUwd8d28/BpMT7TKfuaXMvix6HI"

	// goldenHashLow: m=4096 KiB, t=1, p=1, same salt and password, computed the same way.
	goldenHashLow = "$argon2id$v=19$m=4096,t=1,p=1$MDEyMzQ1Njc4OWFiY2RlZg$XhSTRQf6DK3HlI+WU+PA+EpH0e/sQKZozEMfH8nyHPk"
)

// goldenParts is goldenHash split on "$": ["", "argon2id", "v=19", params, salt, key].
var goldenParts = strings.Split(goldenHash, "$")

// withPart returns goldenHash with element i of its "$" split replaced by v.
func withPart(i int, v string) string {
	parts := append([]string(nil), goldenParts...)
	parts[i] = v
	return strings.Join(parts, "$")
}

// phcWith builds a PHC string from a params field and raw base64 salt and key.
func phcWith(params, salt, key string) string {
	return "$argon2id$v=19$" + params + "$" + salt + "$" + key
}

// b64 returns the raw standard base64 (no padding) of n filler bytes.
func b64(n int) string {
	return base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, n))
}

// errReader fails every read with err.
type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

// WEB-001: Hash output matches the exact PHC shape; the salt is the 16 zero bytes read from rnd.
func TestWEB001_HashFormat(t *testing.T) {
	got, err := Hash(goldenPW, bytes.NewReader(make([]byte, 16)))
	if err != nil {
		t.Fatalf("Hash: unexpected error %v", err)
	}
	re := regexp.MustCompile(`^\$argon2id\$v=19\$m=65536,t=3,p=2\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`)
	if !re.MatchString(got) {
		t.Errorf("Hash = %q, want PHC shape $argon2id$v=19$m=65536,t=3,p=2$<22 chars>$<43 chars>", got)
	}
	if !strings.Contains(got, "$AAAAAAAAAAAAAAAAAAAAAA$") {
		t.Errorf("Hash = %q, want salt of 16 zero bytes (22 'A' chars) read from rnd", got)
	}
}

// WEB-002: Hash with a fixed salt and password equals the golden PHC string.
func TestWEB002_KnownVector(t *testing.T) {
	got, err := Hash(goldenPW, strings.NewReader(goldenSalt))
	if err != nil {
		t.Fatalf("Hash: unexpected error %v", err)
	}
	if got != goldenHash {
		t.Errorf("Hash = %q, want %q", got, goldenHash)
	}
}

// WEB-003: Verify accepts the right password and rejects a wrong one, both with nil error.
func TestWEB003_VerifyOKAndWrong(t *testing.T) {
	phc, err := Hash(goldenPW, rand.Reader)
	if err != nil {
		t.Fatalf("Hash: unexpected error %v", err)
	}
	ok, err := Verify(phc, goldenPW)
	if err != nil || !ok {
		t.Errorf("Verify(right pw) = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = Verify(phc, "wrong horse")
	if err != nil || ok {
		t.Errorf("Verify(wrong pw) = (%v, %v), want (false, nil)", ok, err)
	}
}

// WEB-004: Verify recomputes with the parameters written in the string, not the package defaults.
func TestWEB004_VerifyUsesStringParams(t *testing.T) {
	ok, err := Verify(goldenHashLow, goldenPW)
	if err != nil || !ok {
		t.Errorf("Verify(m=4096,t=1,p=1 hash, right pw) = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = Verify(goldenHashLow, "wrong horse")
	if err != nil || ok {
		t.Errorf("Verify(m=4096,t=1,p=1 hash, wrong pw) = (%v, %v), want (false, nil)", ok, err)
	}
}

// WEB-005: structurally broken PHC strings give ErrMalformed from parse and from Verify.
func TestWEB005_MalformedParts(t *testing.T) {
	cases := []struct {
		name string
		phc  string
	}{
		{"five parts", strings.Join(goldenParts[:5], "$")},
		{"seven parts", goldenHash + "$extra"},
		{"missing leading dollar", goldenHash[1:]},
		{"bad base64 in salt", withPart(4, "MDEyMzQ1Njc4OWFi!jRlZg")},
		{"padding in key", withPart(5, goldenParts[5]+"=")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parsePHC(tc.phc); !errors.Is(err, ErrMalformed) {
				t.Errorf("parsePHC err = %v, want ErrMalformed", err)
			}
			ok, err := Verify(tc.phc, goldenPW)
			if !errors.Is(err, ErrMalformed) {
				t.Errorf("Verify err = %v, want ErrMalformed", err)
			}
			if ok {
				t.Errorf("Verify ok = true for a malformed hash, want false")
			}
		})
	}
}

// WEB-006: a different algorithm or version gives ErrUnsupported (not ErrMalformed).
func TestWEB006_Unsupported(t *testing.T) {
	cases := []struct {
		name string
		phc  string
	}{
		{"argon2i", withPart(1, "argon2i")},
		{"version 16", withPart(2, "v=16")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parsePHC(tc.phc); !errors.Is(err, ErrUnsupported) {
				t.Errorf("parsePHC err = %v, want ErrUnsupported", err)
			}
			if _, err := Verify(tc.phc, goldenPW); !errors.Is(err, ErrUnsupported) {
				t.Errorf("Verify err = %v, want ErrUnsupported", err)
			}
		})
	}
}

// WEB-007: parameters outside the bounds are ErrMalformed; the boundary values parse.
func TestWEB007_ParamBounds(t *testing.T) {
	bad := []struct {
		name   string
		params string
	}{
		{"m=7", "m=7,t=3,p=2"},
		{"m=1048577", "m=1048577,t=3,p=2"},
		{"t=0", "m=65536,t=0,p=2"},
		{"t=17", "m=65536,t=17,p=2"},
		{"p=0", "m=65536,t=3,p=0"},
		{"p=17", "m=65536,t=3,p=17"},
	}
	for _, tc := range bad {
		t.Run("reject "+tc.name, func(t *testing.T) {
			phc := phcWith(tc.params, goldenParts[4], goldenParts[5])
			if _, err := parsePHC(phc); !errors.Is(err, ErrMalformed) {
				t.Errorf("parsePHC err = %v, want ErrMalformed", err)
			}
			// Rejected before any Argon2 computation, so Verify is cheap here.
			ok, err := Verify(phc, goldenPW)
			if !errors.Is(err, ErrMalformed) || ok {
				t.Errorf("Verify = (%v, %v), want (false, ErrMalformed)", ok, err)
			}
		})
	}

	// Boundary values are parsed only: Verify is NOT called, because m=1048576 KiB
	// (1 GiB) with t=16 would be far too heavy for a unit test.
	good := []struct {
		name    string
		params  string
		m, t, p uint32
	}{
		{"m=8", "m=8,t=3,p=2", 8, 3, 2},
		{"m=1048576", "m=1048576,t=3,p=2", 1048576, 3, 2},
		{"t=16", "m=65536,t=16,p=2", 65536, 16, 2},
		{"p=16", "m=65536,t=3,p=16", 65536, 3, 16},
	}
	for _, tc := range good {
		t.Run("accept "+tc.name, func(t *testing.T) {
			got, err := parsePHC(phcWith(tc.params, goldenParts[4], goldenParts[5]))
			if err != nil {
				t.Fatalf("parsePHC err = %v, want nil", err)
			}
			if got.M != tc.m || got.T != tc.t || got.P != tc.p {
				t.Errorf("parsed m=%d t=%d p=%d, want m=%d t=%d p=%d", got.M, got.T, got.P, tc.m, tc.t, tc.p)
			}
		})
	}
}

// WEB-008: salt 8..64 bytes and key 16..64 bytes are accepted; one byte outside is ErrMalformed.
func TestWEB008_SaltKeyLengths(t *testing.T) {
	const params = "m=65536,t=3,p=2"
	accept := []struct {
		name            string
		saltLen, keyLen int
	}{
		{"salt 8", 8, 32},
		{"salt 64", 64, 32},
		{"key 16", 16, 16},
		{"key 64", 16, 64},
	}
	for _, tc := range accept {
		t.Run("accept "+tc.name, func(t *testing.T) {
			got, err := parsePHC(phcWith(params, b64(tc.saltLen), b64(tc.keyLen)))
			if err != nil {
				t.Fatalf("parsePHC err = %v, want nil", err)
			}
			if len(got.Salt) != tc.saltLen || len(got.Key) != tc.keyLen {
				t.Errorf("parsed salt %d B, key %d B; want %d B, %d B", len(got.Salt), len(got.Key), tc.saltLen, tc.keyLen)
			}
		})
	}

	reject := []struct {
		name            string
		saltLen, keyLen int
	}{
		{"salt 7", 7, 32},
		{"salt 65", 65, 32},
		{"key 15", 16, 15},
		{"key 65", 16, 65},
	}
	for _, tc := range reject {
		t.Run("reject "+tc.name, func(t *testing.T) {
			phc := phcWith(params, b64(tc.saltLen), b64(tc.keyLen))
			if _, err := parsePHC(phc); !errors.Is(err, ErrMalformed) {
				t.Errorf("parsePHC err = %v, want ErrMalformed", err)
			}
			// Rejected before any Argon2 computation, so Verify is cheap here.
			if _, err := Verify(phc, goldenPW); !errors.Is(err, ErrMalformed) {
				t.Errorf("Verify err = %v, want ErrMalformed", err)
			}
		})
	}
}

// WEB-009: when the random source fails, Hash returns that error and an empty string.
func TestWEB009_RandFailure(t *testing.T) {
	errBoom := errors.New("rand boom")
	rnd := io.MultiReader(bytes.NewReader(make([]byte, 5)), errReader{errBoom})
	got, err := Hash(goldenPW, rnd)
	if !errors.Is(err, errBoom) {
		t.Errorf("Hash err = %v, want the rnd error", err)
	}
	if got != "" {
		t.Errorf("Hash = %q, want empty string on rnd failure", got)
	}
}

// WEB-010: Fingerprint is the first 8 bytes of SHA-256(a + "\n" + b) as 16 lowercase hex chars.
// Expected values are the SHA-256 prefixes of "a\n", "a\nb" and "a\nb\n".
func TestWEB010_Fingerprint(t *testing.T) {
	hexRe := regexp.MustCompile(`^[0-9a-f]{16}$`)
	fpA := Fingerprint("a", "")
	fpAB := Fingerprint("a", "b")
	fpNL := Fingerprint("a\nb", "")

	for name, fp := range map[string]string{"(a,\"\")": fpA, "(a,b)": fpAB, "(\"a\\nb\",\"\")": fpNL} {
		if !hexRe.MatchString(fp) {
			t.Errorf("Fingerprint%s = %q, want 16 lowercase hex chars", name, fp)
		}
	}
	if fpA != "87428fc522803d31" {
		t.Errorf("Fingerprint(a,\"\") = %q, want 87428fc522803d31", fpA)
	}
	if fpAB != "7e18f737311b2dc3" {
		t.Errorf("Fingerprint(a,b) = %q, want 7e18f737311b2dc3", fpAB)
	}
	if fpNL != "911169ddaaf146af" {
		t.Errorf("Fingerprint(\"a\\nb\",\"\") = %q, want 911169ddaaf146af", fpNL)
	}
	if fpA == fpAB {
		t.Errorf("Fingerprint(a,\"\") and Fingerprint(a,b) are equal (%q)", fpA)
	}
	if fpNL == fpAB {
		t.Errorf("Fingerprint(\"a\\nb\",\"\") and Fingerprint(a,b) are equal (%q)", fpNL)
	}
}

// WEB-011: CheckNew bounds: min-1 short, min ok, max ok, max+1 long, tab is a control char.
func TestWEB011_CheckNewBounds(t *testing.T) {
	cases := []struct {
		name string
		pw   string
		want error
	}{
		{"min-1 runes", strings.Repeat("a", PasswordMinLength-1), ErrTooShort},
		{"min runes", strings.Repeat("a", PasswordMinLength), nil},
		{"max bytes", strings.Repeat("a", PasswordMaxLength), nil},
		{"max+1 bytes", strings.Repeat("a", PasswordMaxLength+1), ErrTooLong},
		{"tab inside", "abcd\tefghijk", ErrControlChar},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckNew(tc.pw)
			if tc.want == nil {
				if err != nil {
					t.Errorf("CheckNew err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Errorf("CheckNew err = %v, want %v", err, tc.want)
			}
		})
	}
}

// WEB-012: CheckNew counts runes, not bytes; spaces count and are not trimmed (17 s6.1).
func TestWEB012_CheckNewCountsRunes(t *testing.T) {
	// 10 runes of 2 bytes each (20 bytes): accepted.
	if err := CheckNew(strings.Repeat("ä", PasswordMinLength)); err != nil {
		t.Errorf("CheckNew(%d multi-byte runes) err = %v, want nil", PasswordMinLength, err)
	}
	// 9 runes of 2 bytes each (18 bytes, more than Min bytes but fewer runes): too short.
	if err := CheckNew(strings.Repeat("ä", PasswordMinLength-1)); !errors.Is(err, ErrTooShort) {
		t.Errorf("CheckNew(%d multi-byte runes) err = %v, want ErrTooShort", PasswordMinLength-1, err)
	}
	// One leading space plus 9 letters is 10 runes: not trimmed, so accepted.
	if err := CheckNew(" " + strings.Repeat("a", PasswordMinLength-1)); err != nil {
		t.Errorf("CheckNew(leading space + 9 letters) err = %v, want nil (spaces are not trimmed)", err)
	}
}

// WEB-013 (constant-time compare used) is review-only per 17 s13.1: there is no test
// function. It is a mutation target: replacing subtle.ConstantTimeCompare in Verify
// with bytes.Equal must be caught by review, not by a unit test.
