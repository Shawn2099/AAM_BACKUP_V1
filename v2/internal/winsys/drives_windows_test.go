//go:build windows

package winsys

import (
	"testing"

	"golang.org/x/sys/windows"
)

// The folder browser lists fixed drives only (B4): not removable, network, CD or RAM drives.
func TestBrowsableKindFixedOnly(t *testing.T) {
	cases := []struct {
		name string
		typ  uint32
		want bool
	}{
		{"fixed", windows.DRIVE_FIXED, true},
		{"removable", windows.DRIVE_REMOVABLE, false},
		{"network", windows.DRIVE_REMOTE, false},
		{"cdrom", windows.DRIVE_CDROM, false},
		{"ram disk", windows.DRIVE_RAMDISK, false},
		{"unknown", windows.DRIVE_UNKNOWN, false},
		{"no root dir", windows.DRIVE_NO_ROOT_DIR, false},
	}
	for _, c := range cases {
		kind, ok := browsableKind(c.typ)
		if ok != c.want {
			t.Errorf("%s: listed = %v, want %v", c.name, ok, c.want)
		}
		if ok && kind != "fixed" {
			t.Errorf("%s: kind = %q, want fixed", c.name, kind)
		}
	}
}

// Every drive that Drives returns is fixed.
func TestDrivesAreAllFixed(t *testing.T) {
	ds, err := Drives()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.Kind != "fixed" {
			t.Errorf("drive %s has kind %q, want fixed", d.Root, d.Kind)
		}
	}
}
