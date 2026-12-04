//go:build windows

package winsys_test

import (
	"strings"
	"testing"

	"aam/internal/winsys"
)

// #55: OwnerSID reads the real owner of a folder through the Windows API.
func TestS1_OwnerSIDReadsRealFolder(t *testing.T) {
	sid, err := winsys.OwnerSID(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sid, "S-1-") {
		t.Fatalf("owner = %q, want a SID string", sid)
	}
	if _, err := winsys.OwnerSID(t.TempDir() + `\missing`); err == nil {
		t.Error("missing path: no error")
	}
}
