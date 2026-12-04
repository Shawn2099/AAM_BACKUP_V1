package web

import (
	"testing"
	"time"
)

// A stored JSON null must read as an empty set, so a later logout can add to it (2.0.3 review L5).
func TestRevokedNullIsEmptySet(t *testing.T) {
	set, ok := parseRevoked("null")
	if !ok || set == nil {
		t.Fatalf("parseRevoked(null) = %v, %v; want empty non-nil set, true", set, ok)
	}
	set["x"] = time.Now().Add(time.Hour).Unix() // must not panic
}
