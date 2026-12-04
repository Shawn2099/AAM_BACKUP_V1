package mail

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// R3-9: the 300-byte cut must not split a multibyte character.
func TestR39SanitizeErrCutsAtRuneBoundary(t *testing.T) {
	msg := strings.Repeat("a", 299) + "മ" + "tail" // a 3-byte rune straddles byte 300
	got := sanitizeErr(errors.New(msg), "")
	if !utf8.ValidString(got) {
		t.Fatalf("invalid UTF-8: %q", got)
	}
	if len(got) > 300 {
		t.Fatalf("len %d > 300", len(got))
	}
}
