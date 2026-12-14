package winsys

import "testing"

// The source-parent grant is skipped when SYSTEM may already create folders (fresh install 2026-12-14).
func TestSystemMayCreateFolders(t *testing.T) {
	sys := sidSystemString
	cases := []struct {
		name string
		aces []ACE
		want bool
	}{
		{"drive root default: SYSTEM full, inherited to children too", []ACE{{Allow: true, Flags: 0x03, Mask: 0x1f01ff, SID: sys}}, true},
		{"the (AD) grant itself", []ACE{{Allow: true, Mask: rightAddSubdir, SID: sys}}, true},
		{"generic all", []ACE{{Allow: true, Mask: rightGenericAll, SID: sys}}, true},
		{"SYSTEM read only", []ACE{{Allow: true, Mask: 0x1200a9, SID: sys}}, false},
		{"inherit-only full control does not apply to the folder", []ACE{{Allow: true, Flags: aceInheritOnly | 0x03, Mask: 0x1f01ff, SID: sys}}, false},
		{"other SID full control", []ACE{{Allow: true, Mask: 0x1f01ff, SID: "S-1-5-32-545"}}, false},
		{"deny wins", []ACE{{Allow: true, Mask: 0x1f01ff, SID: sys}, {Allow: false, Mask: rightAddSubdir, SID: sys}}, false},
		{"deny on other rights only", []ACE{{Allow: true, Mask: 0x1f01ff, SID: sys}, {Allow: false, Mask: 0x00010000, SID: sys}}, true},
		{"empty DACL", nil, false},
	}
	for _, c := range cases {
		if got := SystemMayCreateFolders(c.aces); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
