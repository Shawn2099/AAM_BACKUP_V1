//go:build windows

package winsys

import (
	"os"
	"testing"
)

func TestSysinfoSmokeWindows(t *testing.T) {
	free, err := DiskFreeBytes(os.TempDir())
	if err != nil || free <= 0 {
		t.Fatalf("DiskFreeBytes(temp) = %d, %v; want > 0", free, err)
	}
	reg, err := EventSourceRegistered("AamNoSuchSource_smoke_test")
	if err != nil || reg {
		t.Fatalf("EventSourceRegistered(bogus) = %v, %v; want false, nil", reg, err)
	}
	if v := OSVersion(); v == "" {
		t.Fatal("OSVersion() is empty")
	}
	if _, err := AccountRights(`.\AamNoSuchAccount_smoke_test`); err == nil {
		t.Fatal("AccountRights of a missing account returned no error")
	}
}
