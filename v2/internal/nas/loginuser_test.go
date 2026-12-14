package nas

import "testing"

// F-7 (scale test F1): WNetAddConnection2 with a bare local user name failed with 1312; HOST\user worked. The
// login name is qualified with the NAS host of nas.path; a name that already has a host or domain part is kept.
// An IP host is not a login domain: with an IP in nas.path a bare name is sent unchanged.
func TestF7_LoginUser(t *testing.T) {
	for _, tc := range []struct{ path, user, want string }{
		{`\\nas-server\aam_nas`, "aambackup", `nas-server\aambackup`},
		{`\\nas-server\aam_nas\Data`, "aambackup", `nas-server\aambackup`},
		{`\\10.10.151.53\aam_nas`, "aambackup", "aambackup"},
		{`\\10.10.151.53\aam_nas\Data`, "aambackup", "aambackup"},
		{`\\10.10.151.53\aam_nas`, `DESKTOP-N7II2M6\aambackup`, `DESKTOP-N7II2M6\aambackup`},
		{`\\nas-server\aam_nas`, `CORP\aambackup`, `CORP\aambackup`},
		{`\\nas-server\aam_nas`, "", ""},
		{`not-unc`, "aambackup", "aambackup"},
	} {
		if got := LoginUser(tc.path, tc.user); got != tc.want {
			t.Errorf("LoginUser(%q, %q) = %q, want %q", tc.path, tc.user, got, tc.want)
		}
	}
}

// The connect itself passes the qualified name to WNet.
func TestF7_ConnectUsesQualifiedName(t *testing.T) {
	s, err := New(Options{Path: `\\nas-server\aam_nas\Data`, Username: "aambackup"})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.LoginUser(); got != `nas-server\aambackup` {
		t.Fatalf("LoginUser() = %q", got)
	}
}
