package doctor

import (
	"errors"
	"testing"
)

// #50: icacls rights are read right by right. The lines are real icacls output shapes (Windows 11 and Server),
// with the machine and domain names replaced.
func TestS1_ParseACLRights(t *testing.T) {
	cases := []struct {
		line                          string
		write, modify, full, inherits bool
		system, admin                 bool
	}{
		{`C:\ProgramData NT AUTHORITY\SYSTEM:(OI)(CI)(F)`, true, true, true, false, true, false},
		{`               BUILTIN\Administrators:(OI)(CI)(F)`, true, true, true, false, false, true},
		{`               BUILTIN\Users:(OI)(CI)(RX)`, false, false, false, false, false, false},
		{`               BUILTIN\Users:(CI)(WD,AD,WEA,WA)`, true, false, false, false, false, false},
		{`                NT AUTHORITY\INTERACTIVE:(OI)(CI)(IO)(M,DC)`, true, true, false, false, false, false},
		{`                NT AUTHORITY\SERVICE:(RX,WD,AD)`, true, false, false, false, false, false},
		{`C:\Windows\Temp BUILTIN\Users:(CI)(S,WD,AD,X)`, true, false, false, false, false, false},
		{`CORP\SystemOps:(M)`, true, true, false, false, false, false},
		{`CORP\Domain Administrators:(OI)(CI)(F)`, true, true, true, false, false, false},
		{`CORP\backup:(I)(OI)(CI)(RX,WDAC)`, true, false, false, true, false, false},
		{`CORP\owner-changer:(WO)`, true, false, false, false, false, false},
		{`CORP\deleter:(DE)`, true, false, false, false, false, false},
		{`CORP\generic:(GW)`, true, false, false, false, false, false},
		{`CORP\all:(GA)`, true, true, true, false, false, false},
		{`CORP\reader:(R)`, false, false, false, false, false, false},
		{`CORP\reader2:(RX,RA,REA,RC,S)`, false, false, false, false, false, false},
		{`Everyone:(DENY)(W)`, false, false, false, false, false, false},
		{`*S-1-5-18:(OI)(CI)(F)`, true, true, true, false, true, false},
		{`*S-1-5-32-544:(F)`, true, true, true, false, false, true},
	}
	for _, tc := range cases {
		gs := parseACL(tc.line)
		if len(gs) != 1 {
			t.Fatalf("%q: %d grants", tc.line, len(gs))
		}
		g := gs[0]
		if g.write != tc.write || g.modify != tc.modify || g.full != tc.full || g.inherited != tc.inherits {
			t.Errorf("%q: write=%v modify=%v full=%v inherited=%v, want %v %v %v %v", tc.line,
				g.write, g.modify, g.full, g.inherited, tc.write, tc.modify, tc.full, tc.inherits)
		}
		if isSystemGrant(g) != tc.system || isAdminGrant(g) != tc.admin {
			t.Errorf("%q: system=%v admin=%v, want %v %v", tc.line, isSystemGrant(g), isAdminGrant(g), tc.system, tc.admin)
		}
	}
}

// #50: root_acl and tls_cert through the real rows. A granular write mask and a principal whose name only
// contains "system" are extra write principals.
func TestS1_RootACLAndKeyRows(t *testing.T) {
	for _, extra := range []string{
		`         BUILTIN\Users:(CI)(WD,AD,WEA,WA)` + "\n",
		`         CORP\SystemOps:(M)` + "\n",
		`         CORP\SystemOps:(OI)(CI)(F)` + "\n",
	} {
		f := newFixture(t)
		f.win.acl[f.env.Paths.Root] = goodACLText + extra
		wantRow(t, f.run(true), "root_acl", Fail)

		f = newFixture(t)
		f.win.acl[f.env.Paths.TLSKey()] = goodACLText + extra
		wantRow(t, f.run(true), "tls_cert", Fail)
	}
	// The healthy listing written by aam install stays PASS on both rows.
	f := newFixture(t)
	wantRow(t, f.run(true), "root_acl", Pass)
	wantRow(t, f.run(true), "tls_cert", Pass)
}

// #55: the owner of Root is reported when it is not SYSTEM or Administrators.
func TestS1_RootOwnerRow(t *testing.T) {
	cases := []struct {
		name  string
		owner string
		err   error
		want  State
		in    string
	}{
		{"administrators", "S-1-5-32-544", nil, Pass, ""},
		{"system", "S-1-5-18", nil, Pass, ""},
		{"a user account", "S-1-5-21-1111-2222-3333-1001", nil, Warn, "/setowner"},
		{"owner not readable", "", errors.New("access denied"), Warn, "could not read the owner"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.win.owner = map[string]string{f.env.Paths.Root: tc.owner}
			f.win.ownerErr = tc.err
			c := wantRow(t, f.run(true), "root_acl", tc.want)
			if tc.in != "" {
				wantContains(t, c, tc.in)
			}
		})
	}
	// A broken ACL stays FAIL whatever the owner.
	f := newFixture(t)
	f.win.acl[f.env.Paths.Root] = usersModifyACL
	f.win.owner = map[string]string{f.env.Paths.Root: "S-1-5-21-1-2-3-1001"}
	wantRow(t, f.run(true), "root_acl", Fail)
}
