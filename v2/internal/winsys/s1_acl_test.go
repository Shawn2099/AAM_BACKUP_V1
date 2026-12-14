package winsys_test

import (
	"strings"
	"testing"

	"aam/internal/winsys"
)

// #55: the owner of Root is set to the Administrators group by SID, recursively, continuing on errors.
func TestS1_ACLRootOwnerArgv(t *testing.T) {
	got := strings.Join(winsys.ACLRootOwnerArgv(`C:\ProgramData\AAM`), " ")
	if want := `C:\ProgramData\AAM /setowner *S-1-5-32-544 /T /C`; got != want {
		t.Fatalf("argv = %q, want %q", got, want)
	}
}
