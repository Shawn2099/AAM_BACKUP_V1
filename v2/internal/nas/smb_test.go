package nas

import (
	"context"
	"errors"
	"net"
	"testing"

	"aam/internal/core/target"
	"aam/internal/testsupport/diskfree"
)

// mustNew builds a target from a UNC path and fails the test if New rejects it.
func mustNew(t *testing.T, path string) *SMB {
	t.Helper()
	s, err := New(Options{Path: path, SourceMode: "fy"})
	if err != nil {
		t.Fatalf("New(%q) error: %v", path, err)
	}
	if s == nil {
		t.Fatalf("New(%q) returned nil target", path)
	}
	return s
}

// TestNAS001_ParseUNC verifies host, share, Root and ShareRoot for accepted UNC shapes.
func TestNAS001_ParseUNC(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		host      string
		share     string
		root      string
		shareRoot string
	}{
		{"host with folder and trailing backslash", `\\nas01\b\Data\`, "nas01", "b", `\\nas01\b\Data`, `\\nas01\b`},
		{"ip host, share only", `\\10.0.0.5\b`, "10.0.0.5", "b", `\\10.0.0.5\b`, `\\10.0.0.5\b`},
		{"nested folders", `\\nas\b\a\b`, "nas", "b", `\\nas\b\a\b`, `\\nas\b`},
		{"case kept as configured", `\\NAS01\Backup\Data`, "NAS01", "Backup", `\\NAS01\Backup\Data`, `\\NAS01\Backup`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseUNC(tc.in)
			if err != nil {
				t.Fatalf("parseUNC(%q) error: %v", tc.in, err)
			}
			if got.Host != tc.host {
				t.Errorf("Host = %q, want %q", got.Host, tc.host)
			}
			if got.Share != tc.share {
				t.Errorf("Share = %q, want %q", got.Share, tc.share)
			}
			if got.Root != tc.root {
				t.Errorf("Root = %q, want %q", got.Root, tc.root)
			}
			if got.ShareRoot != tc.shareRoot {
				t.Errorf("ShareRoot = %q, want %q", got.ShareRoot, tc.shareRoot)
			}
		})
	}
}

// TestNAS002_ParseUNCRejects verifies that non-UNC or incomplete paths are rejected by
// both parseUNC and New (a programming error; config validates the path first).
func TestNAS002_ParseUNCRejects(t *testing.T) {
	bad := []struct {
		name string
		in   string
	}{
		{"drive letter path", `C:\x`},
		{"host without share", `\\host`},
		{"empty host", `\\\b`},
		{"host with empty share", `\\host\`},
		{"empty string", ``},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseUNC(tc.in); err == nil {
				t.Errorf("parseUNC(%q) returned nil error", tc.in)
			}
			s, err := New(Options{Path: tc.in})
			if err == nil {
				t.Errorf("New(%q) returned nil error", tc.in)
			}
			if err == nil && s == nil {
				t.Errorf("New(%q) returned nil target and nil error", tc.in)
			}
		})
	}
}

// TestNAS003_RootRemoteNameKindEnv verifies identity, Root, ShareRoot, Remote and Env.
// Remote is the same in fy and whole_drive mode: the mode is applied by the caller
// through Pass.FY, not by this package.
func TestNAS003_RootRemoteNameKindEnv(t *testing.T) {
	s := mustNew(t, `\\nas01\b\Data\`)

	if got := s.Name(); got != "nas" {
		t.Errorf("Name = %q, want nas", got)
	}
	if got := s.Kind(); got != "smb" {
		t.Errorf("Kind = %q, want smb", got)
	}
	if got := s.Root(); got != `\\nas01\b\Data` {
		t.Errorf("Root = %q, want %q", got, `\\nas01\b\Data`)
	}
	if got := s.Host(); got != "nas01" {
		t.Errorf("Host = %q, want nas01", got)
	}
	if got := s.ShareRoot(); got != `\\nas01\b` {
		t.Errorf("ShareRoot = %q, want %q", got, `\\nas01\b`)
	}
	if got := s.Remote(target.Pass{FY: "FY26-27"}); got != `\\nas01\b\Data\FY26-27` {
		t.Errorf("Remote(fy) = %q, want %q", got, `\\nas01\b\Data\FY26-27`)
	}
	if got := s.Remote(target.Pass{}); got != `\\nas01\b\Data` {
		t.Errorf("Remote(whole_drive) = %q, want Root", got)
	}
	if env := s.Env(); env != nil {
		t.Errorf("Env = %v, want nil (WNet session, spec 03 s13.3)", env)
	}

	wd, err := New(Options{Path: `\\nas01\b`, SourceMode: "whole_drive"})
	if err != nil {
		t.Fatalf("New whole_drive error: %v", err)
	}
	if got := wd.Remote(target.Pass{}); got != `\\nas01\b\` {
		t.Errorf("whole_drive Remote = %q, want %q (bare share root gets a trailing backslash, rclone 1.76.0 hang)", got, `\\nas01\b\`)
	}
}

// TestNAS028_DestIsLocal covers the loopback, local-address, local-hostname and DNS rules.
// The hostname of this machine is AAM-PC; only lookups for the names listed in the
// table are answered, so a lookup for any other name fails the case.
func TestNAS028_DestIsLocal(t *testing.T) {
	lookupErr := errors.New("dns: no such host")
	lookups := map[string][]net.IP{
		"nas01":    {net.ParseIP("10.0.0.50")},
		"nas-loop": {net.ParseIP("127.0.0.5")},
		"nas-me":   {net.ParseIP("10.0.0.7")},
	}
	deps := Deps{
		DiskFree: diskfree.Fake,
		LocalAddrs: func() ([]net.IP, string, error) {
			return []net.IP{net.ParseIP("10.0.0.7"), net.ParseIP("192.168.1.20")}, "AAM-PC", nil
		},
		LookupIP: func(_ context.Context, host string) ([]net.IP, error) {
			if ips, ok := lookups[host]; ok {
				return ips, nil
			}
			return nil, lookupErr
		},
	}
	s, err := New(Options{Path: `\\nas01\b\Data`, Deps: deps})
	if err != nil {
		t.Fatalf("New error: %v", err)
	}

	cases := []struct {
		name      string
		root      string
		wantLocal bool
		wantErr   bool
	}{
		{"hostname other case", `\\aam-pc\b\Data`, true, false},
		{"hostname with domain suffix", `\\AAM-PC.corp.local\b`, true, false},
		{"localhost", `\\localhost\b`, true, false},
		{"loopback literal", `\\127.0.0.5\b`, true, false},
		{"ipv6 loopback literal", `\\::1\b`, true, false},
		{"local address literal", `\\10.0.0.7\b`, true, false},
		{"second local address literal", `\\192.168.1.20\b`, true, false},
		{"other address literal", `\\192.168.1.50\b`, false, false},
		{"name resolves to other address", `\\nas01\b`, false, false},
		{"name resolves to loopback", `\\nas-loop\b`, true, false},
		{"name resolves to local address", `\\nas-me\b`, true, false},
		{"lookup error", `\\nas-down\b`, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.DestIsLocal(context.Background(), tc.root)
			if (err != nil) != tc.wantErr {
				t.Fatalf("DestIsLocal(%q) error = %v, wantErr %v", tc.root, err, tc.wantErr)
			}
			if got != tc.wantLocal {
				t.Errorf("DestIsLocal(%q) = %v, want %v", tc.root, got, tc.wantLocal)
			}
		})
	}

	// root "" means the configured Root(): nas01 resolves to another machine.
	got, err := s.DestIsLocal(context.Background(), "")
	if err != nil || got {
		t.Errorf("DestIsLocal(\"\") = %v, %v; want false, nil", got, err)
	}
}
