package password

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckUserName(t *testing.T) {
	cases := []struct {
		in, want string
		err      error
	}{
		{"Admin", "Admin", nil},
		{"  Shawn O'Brien  ", "Shawn O'Brien", nil},
		{"a.b-c_d 9", "a.b-c_d 9", nil},
		{"അനിൽ കുമാർ", "അനിൽ കുമാർ", nil},
		{"x", "x", nil},
		{strings.Repeat("a", 40), strings.Repeat("a", 40), nil},
		{strings.Repeat("അ", 40), strings.Repeat("അ", 40), nil},
		{strings.Repeat("a", 41), "", ErrNameLength},
		{"", "", ErrNameLength},
		{"   ", "", ErrNameLength},
		{"a\tb", "", ErrNameChars},
		{"Admin\n", "", ErrNameChars},
		{"a\x00b", "", ErrNameChars},
		{"a@b", "", ErrNameChars},
		{`DOM\user`, "", ErrNameChars},
		{"<b>", "", ErrNameChars},
		{"́a", "", ErrNameChars}, // a mark with no letter before it
		{"a​b", "", ErrNameChars},
		{"a\xffb", "", ErrNameChars},
	}
	for _, c := range cases {
		got, err := CheckUserName(c.in)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("CheckUserName(%q) = %q, %v; want %q, %v", c.in, got, err, c.want, c.err)
		}
	}
}

func TestNameKeyAndCheckNotName(t *testing.T) {
	if got := NameKey("  Anil KUMAR "); got != "anil kumar" {
		t.Errorf("NameKey = %q", got)
	}
	for _, pw := range []string{"Anil Kumar", "anil kumar", " ANIL KUMAR "} {
		if err := CheckNotName(pw, "Anil Kumar"); !errors.Is(err, ErrPasswordIsName) {
			t.Errorf("CheckNotName(%q) = %v, want ErrPasswordIsName", pw, err)
		}
	}
	if err := CheckNotName("Anil Kumar 2026", "Anil Kumar"); err != nil {
		t.Errorf("a different password: %v", err)
	}
}

// DummyHash must cost the same as a real hash and match nothing.
func TestDummyHash(t *testing.T) {
	h, err := parsePHC(DummyHash)
	if err != nil {
		t.Fatalf("parsePHC: %v", err)
	}
	if h.M != argonMemory || h.T != argonTime || h.P != argonThreads || len(h.Salt) != argonSaltLen || len(h.Key) != argonKeyLen {
		t.Fatalf("DummyHash parameters m=%d t=%d p=%d salt=%d key=%d differ from Hash", h.M, h.T, h.P, len(h.Salt), len(h.Key))
	}
	for _, pw := range []string{"", "AAM dummy key, no password hash!", "password123"} {
		if ok, err := Verify(DummyHash, pw); ok || err != nil {
			t.Errorf("Verify(DummyHash, %q) = %v, %v", pw, ok, err)
		}
	}
}
